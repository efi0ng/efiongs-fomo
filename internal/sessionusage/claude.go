package sessionusage

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/jsonread"
	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// Claude Code: `projects/<folder>/` under `.claude` holds the messages, a file for each session (a streamed message
// repeats its id) and, under its name, its subagents'.

// ClaudeRoot is Claude Code's folder under a home folder.
func ClaudeRoot(home string) string { return filepath.Join(home, ".claude") }

// ClaudeTranscripts are every transcript under a home folder: each session's and its subagents'.
func ClaudeTranscripts(home string) []string {
	root := ClaudeRoot(home)
	return append(jsonread.Glob(root, "projects", "*", "*.jsonl"), jsonread.Glob(root, "projects", "*", "*", "subagents", "*.jsonl")...)
}

// ClaudeUsages are the priced messages of all the transcripts together, each message id once. readable is false when a
// transcript cannot be read or a usage line is damaged: a partial sum would pass for the whole.
func ClaudeUsages(transcripts []string) (usages []prices.Message, readable bool) {
	var messages claudeMessages
	for _, path := range transcripts {
		if err := jsonread.EachJSONLine(path, []byte(`"usage"`), true, messages.addEntry); err != nil {
			return nil, false
		}
	}
	return messages.usages(messages.ids), true
}

type claudeMessage struct {
	model  string
	at     *float64
	tokens [prices.Kinds]int64
}

// claudeMessages are the messages of some transcripts by id, in the order first seen, each with the largest count of each kind it reached.
type claudeMessages struct {
	ids  []string
	byID map[string]*claudeMessage
}

func (c *claudeMessages) add(id string, model string, at *float64, tokens [prices.Kinds]int64) {
	if c.byID == nil {
		c.byID = map[string]*claudeMessage{}
	}
	kept, ok := c.byID[id]
	if !ok {
		kept = &claudeMessage{model: model, at: at}
		c.byID[id] = kept
		c.ids = append(c.ids, id)
	}
	for kind, n := range tokens {
		kept.tokens[kind] = max(kept.tokens[kind], n)
	}
}

// usages are the priced messages: those with a model that is not Claude's placeholder `<synthetic>`.
func (c *claudeMessages) usages(ids []string) []prices.Message {
	out := []prices.Message{}
	for _, id := range ids {
		if kept := c.byID[id]; kept.model != "" && kept.model != "<synthetic>" {
			out = append(out, prices.Message{Model: kept.model, At: kept.at, Tokens: kept.tokens})
		}
	}
	return out
}

// claudeEntryMessage is the entry's message when it is an assistant message with usage and an id (the ones counted).
func claudeEntryMessage(entry map[string]any) (message map[string]any, id string) {
	message = jsonread.AsMap(entry["message"])
	id = jsonread.AsString(message["id"])
	if entry["type"] == "assistant" && jsonread.AsMap(message["usage"]) != nil && id != "" {
		return message, id
	}
	return nil, ""
}

func claudeCounts(raw map[string]any) ([prices.Kinds]int64, error) {
	var out [prices.Kinds]int64
	created := jsonread.AsMap(raw["cache_creation"])
	hour, err := jsonread.Count(created["ephemeral_1h_input_tokens"])
	if err != nil {
		return out, err
	}
	five := int64(0)
	if v, present := created["ephemeral_5m_input_tokens"]; present && v != nil {
		if five, err = jsonread.Count(v); err != nil {
			return out, err
		}
	} else {
		total, err := jsonread.Count(raw["cache_creation_input_tokens"])
		if err != nil {
			return out, err
		}
		five = max(0, total-hour)
	}
	for kind, key := range map[int]string{prices.KindInput: "input_tokens", prices.KindOutput: "output_tokens", prices.KindCacheRead: "cache_read_input_tokens"} {
		if out[kind], err = jsonread.Count(raw[key]); err != nil {
			return out, err
		}
	}
	out[prices.KindCacheWrite5m], out[prices.KindCacheWrite1h] = five, hour
	return out, nil
}

// addEntry counts the entry's message when it is one that is counted.
func (c *claudeMessages) addEntry(entry map[string]any) error {
	message, id := claudeEntryMessage(entry)
	if message == nil {
		return nil
	}
	tokens, err := claudeCounts(jsonread.AsMap(message["usage"]))
	if err != nil {
		return err
	}
	c.add(id, jsonread.AsString(message["model"]), jsonread.AtSeconds(entry["timestamp"]), tokens)
	return nil
}

// claudeGroups are the transcript groups, `project folder/session id` to paths (the top-level file first); a
// session's subagents' files sit under its name.
func claudeGroups(home string) (map[string][]string, []string) {
	root := ClaudeRoot(home)
	groups := map[string][]string{}
	var keys []string
	note := func(key string, path string, top bool) {
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		if top {
			groups[key] = append([]string{path}, groups[key]...)
		} else {
			groups[key] = append(groups[key], path)
		}
	}
	for _, path := range jsonread.Glob(root, "projects", "*", "*.jsonl") {
		note(filepath.Base(filepath.Dir(path))+"/"+strings.TrimSuffix(filepath.Base(path), ".jsonl"), path, true)
	}
	for _, path := range jsonread.Glob(root, "projects", "*", "*", "subagents", "*.jsonl") {
		session := filepath.Dir(filepath.Dir(path))
		note(filepath.Base(filepath.Dir(session))+"/"+filepath.Base(session), path, false)
	}
	sort.Strings(keys)
	return groups, keys
}

// claudeRead is one transcript group read.
type claudeRead struct {
	id          string
	folder      *string
	first, last *float64
	orderFirst  *float64 // the earliest message with usage: breaks a tie between a copy and its original
	messages    *claudeMessages
}

// readClaudeSession reads a session's transcripts: its folder, first and last time, the earliest message with usage,
// and its messages by id; messages is nil when a file cannot be read.
func readClaudeSession(id string, paths []string) claudeRead {
	read := claudeRead{id: id, messages: &claudeMessages{}}
	var times, order []*float64
	for _, path := range paths {
		err := jsonread.EachJSONLine(path, nil, true, func(entry map[string]any) error {
			if cwd, ok := entry["cwd"].(string); read.folder == nil || *read.folder == "" {
				if ok {
					read.folder = &cwd
				} else {
					read.folder = nil
				}
			}
			message := jsonread.AsMap(entry["message"])
			if kind := entry["type"]; kind == "user" || kind == "assistant" { // not queue operations or other metadata lines
				times = append(times, jsonread.AtSeconds(entry["timestamp"]))
			}
			if jsonread.AsMap(message["usage"]) != nil {
				order = append(order, jsonread.AtSeconds(entry["timestamp"]))
			}
			return read.messages.addEntry(entry)
		})
		if err != nil {
			read.messages = nil
			break
		}
	}
	read.first, read.last = jsonread.Span(times)
	read.orderFirst, _ = jsonread.Span(order)
	return read
}

// claimClaudeMessages makes each message id count once over every project folder: in the session that owns it
// already (owners, message id to session id, the reporter's cache of earlier reads), else in the session whose first
// message is the earliest, then by session id (a copy starts with its original's first message; the key never grows,
// so resuming the original moves nothing). It returns each session's counted ids, in found's order.
func claimClaudeMessages(found []claudeRead, owners map[string]string) map[int][]string {
	sort.SliceStable(found, func(i, j int) bool {
		a, b := found[i], found[j]
		for _, pair := range [][2]*float64{{a.first, b.first}, {a.orderFirst, b.orderFirst}} {
			if (pair[0] == nil) != (pair[1] == nil) {
				return pair[1] == nil
			}
			if pair[0] != nil && *pair[0] != *pair[1] {
				return *pair[0] < *pair[1]
			}
		}
		return a.id < b.id
	})
	holders := map[string]string{}
	for message, owner := range owners {
		holders[message] = owner
	}
	claimed := map[int][]string{}
	for i, item := range found {
		if item.messages == nil {
			continue
		}
		own := []string{}
		for _, id := range item.messages.ids {
			holder, held := holders[id]
			if !held {
				holders[id], holder = item.id, item.id
			}
			if holder == item.id {
				own = append(own, id)
			}
		}
		sort.Strings(own)
		claimed[i] = own
	}
	return claimed
}

// ClaudeSessions reads the transcript groups changed after since (a group is one session, its subagents' files
// included); no unchanged file is opened. known is `{owner session id: [message ids]}`.
func ClaudeSessions(home string, since float64, known map[string][]string) ([]Session, []string, error) {
	groups, keys := claudeGroups(home)
	var found []claudeRead
	present := map[string]bool{}
	for _, key := range keys {
		id := key[strings.Index(key, "/")+1:]
		present[id] = true
		changed := false
		for _, path := range groups[key] {
			at, err := jsonread.Mtime(path)
			if err != nil {
				return nil, nil, err
			}
			changed = changed || at > since
		}
		if changed {
			found = append(found, readClaudeSession(id, groups[key]))
		}
	}
	owners := map[string]string{}
	owned := make([]string, 0, len(known))
	for owner := range known {
		owned = append(owned, owner)
	}
	sort.Strings(owned)
	for _, owner := range owned {
		for _, id := range known[owner] {
			owners[id] = owner
		}
	}
	claimed := claimClaudeMessages(found, owners)
	reads := make([]Session, 0, len(found))
	for i, item := range found {
		read := Session{ID: item.id, Folder: item.folder, First: item.first, Last: item.last}
		if item.messages != nil {
			read.Usages, read.Readable, read.Claimed = item.messages.usages(claimed[i]), true, claimed[i]
		}
		reads = append(reads, read)
	}
	ids := make([]string, 0, len(present))
	for id := range present {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return reads, ids, nil
}

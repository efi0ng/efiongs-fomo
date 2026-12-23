package sessionusage

import (
	"bytes"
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

// claudeUsageLines are the lines that count: a message's usage, and the line a session ends with, which holds its
// total.
var claudeUsageLines = [][]byte{[]byte(`"usage"`), []byte(`"cost-state"`)}

// ClaudeUsages are what every session under a home folder spent: its messages, each message id once over all of them,
// and what the session's total holds beyond (see claudeRead.beyond). readable is false when a transcript cannot be
// read or a usage line is damaged: a partial sum would pass for the whole. A damaged line of another kind does not
// make it so.
func ClaudeUsages(home string) (usages []prices.Message, readable bool) {
	groups, keys := claudeGroups(home)
	found := make([]claudeRead, 0, len(keys))
	for _, key := range keys {
		found = append(found, readClaudeSession(key, groups[key], claudeUsageLines)) // the whole key: one session id may sit in two folders
	}
	shareLargestCounts(found)
	claimed := claimClaudeMessages(found, nil)
	usages = []prices.Message{}
	for i, item := range found {
		if item.messages == nil {
			return nil, false
		}
		usages = append(usages, item.usages(claimed[i])...)
	}
	return usages, true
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

// claudeCacheWrites splits the cache writes into the five-minute and the one-hour kind: the five-minute count when
// given, else what is left of the total.
func claudeCacheWrites(total, five, hour any) (fiveMinutes, oneHour int64, err error) {
	if oneHour, err = jsonread.Count(hour); err != nil {
		return 0, 0, err
	}
	if five != nil {
		fiveMinutes, err = jsonread.Count(five)
		return fiveMinutes, oneHour, err
	}
	all, err := jsonread.Count(total)
	return max(0, all-oneHour), oneHour, err
}

func claudeCounts(raw map[string]any) ([prices.Kinds]int64, error) {
	var out [prices.Kinds]int64
	created := jsonread.AsMap(raw["cache_creation"])
	five, hour, err := claudeCacheWrites(raw["cache_creation_input_tokens"], created["ephemeral_5m_input_tokens"], created["ephemeral_1h_input_tokens"])
	if err != nil {
		return out, err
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

func isSubagent(path string) bool { return filepath.Base(filepath.Dir(path)) == "subagents" }

// claudeRead is one transcript group read.
type claudeRead struct {
	id          string
	folder      *string
	first, last *float64
	orderFirst  *float64 // the earliest message with usage: breaks a tie between a copy and its original
	messages    *claudeMessages
	total       claudeTotal // the last `cost-state` line the top transcript holds that could be read
}

// claudeTotal is a session's total as its last `cost-state` line holds it: cumulative by model, subagents included.
// before are the messages written before that line (the subagents' all), at the time of the last of them.
type claudeTotal struct {
	byModel map[string][prices.Kinds]int64
	before  *claudeMessages
	at      *float64
	until   *float64 // the first message of the top transcript after the line: a subagent message from then on is later than the total
}

// laterThan says whether a subagent's entry was written after the session was resumed past the total's line.
func (t claudeTotal) laterThan(entry map[string]any) bool {
	at := jsonread.AtSeconds(entry["timestamp"])
	return t.until != nil && at != nil && *at >= *t.until
}

// claudeTotalOf reads a `cost-state` line by its name and the fields of its `modelUsage`; anything else is ignored. A
// line that cannot be read gives none.
func claudeTotalOf(entry map[string]any) map[string][prices.Kinds]int64 {
	used := jsonread.AsMap(entry["modelUsage"])
	if used == nil {
		return nil
	}
	byModel := map[string][prices.Kinds]int64{}
	for model, raw := range used {
		fields := jsonread.AsMap(raw)
		if fields == nil {
			return nil
		}
		five, hour, err := claudeCacheWrites(fields["cacheCreationInputTokens"], fields["cacheCreationEphemeral5mInputTokens"], fields["cacheCreationEphemeral1hInputTokens"])
		if err != nil {
			return nil
		}
		tokens := [prices.Kinds]int64{prices.KindCacheWrite5m: five, prices.KindCacheWrite1h: hour}
		for kind, key := range map[int]string{prices.KindInput: "inputTokens", prices.KindOutput: "outputTokens", prices.KindCacheRead: "cacheReadInputTokens"} {
			if tokens[kind], err = jsonread.Count(fields[key]); err != nil {
				return nil
			}
		}
		byModel[model] = tokens
	}
	return byModel
}

// beyond are what the total holds beyond the messages before it, for each model and kind, never below zero: the calls
// no transcript line records. Each is at the session's last message before the line.
func (r claudeRead) beyond() []prices.Message {
	if r.total.byModel == nil {
		return nil
	}
	have := map[string][prices.Kinds]int64{}
	for _, id := range r.total.before.ids {
		kept := r.total.before.byID[id]
		sum := have[kept.model]
		for kind, n := range kept.tokens {
			sum[kind] += n
		}
		have[kept.model] = sum
	}
	models := make([]string, 0, len(r.total.byModel))
	for model := range r.total.byModel {
		models = append(models, model)
	}
	sort.Strings(models)
	var out []prices.Message
	for _, model := range models {
		extra := prices.Message{Model: model, At: r.total.at, Summed: true}
		for kind, n := range r.total.byModel[model] {
			extra.Tokens[kind] = max(0, n-have[model][kind])
		}
		if model != "" && model != "<synthetic>" && extra.Tokens != [prices.Kinds]int64{} {
			out = append(out, extra)
		}
	}
	return out
}

// usages are what the session spent: its counted messages, and the excess of its total unless it holds messages
// another session counts (a copy): its total carries the other's, so it adds nothing beyond its messages.
func (r claudeRead) usages(claimed []string) []prices.Message {
	out := r.messages.usages(claimed)
	if len(claimed) == len(r.messages.ids) {
		out = append(out, r.beyond()...)
	}
	return out
}

// readClaudeSession reads a session's transcripts, only the lines holding a needle unless needles is nil: its folder,
// first and last time, the earliest message with usage, its messages by id and its total; messages is nil when a file
// cannot be read. The total is the last `cost-state` line of the top transcript, read by its name (never by the
// version that wrote it); one that cannot be read leaves the messages alone.
func readClaudeSession(id string, paths []string, needles [][]byte) claudeRead {
	read := claudeRead{id: id, messages: &claudeMessages{}}
	var times, order []*float64
	var lastAt *float64 // the last message with usage in the top transcript so far
	for _, path := range paths {
		top := !isSubagent(path)
		err := jsonread.EachJSONLineSkipping(path, needles, damagedTotalOnly, func(entry map[string]any) error {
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
			if top && entry["type"] == "cost-state" {
				read.total = claudeTotal{byModel: claudeTotalOf(entry), at: lastAt}
				if read.total.byModel != nil {
					read.total.before = read.messages.clone()
				}
				return nil
			}
			if counted, _ := claudeEntryMessage(entry); counted != nil && top {
				lastAt = jsonread.AtSeconds(entry["timestamp"])
				if read.total.before != nil && read.total.until == nil {
					read.total.until = lastAt
				}
			}
			err := read.messages.addEntry(entry)
			if err == nil && !top && read.total.before != nil && !read.total.laterThan(entry) {
				err = read.total.before.addEntry(entry) // a subagent's messages are before its session's total, but those of a resumed run
			}
			return err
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

// damagedTotalOnly is whether a damaged line is a `cost-state` line alone: the total is optional, so the messages
// stand without it; a damaged line that may hold a message's usage still makes the session unreadable.
func damagedTotalOnly(line []byte) bool {
	return bytes.Contains(line, claudeUsageLines[1]) && !bytes.Contains(line, claudeUsageLines[0])
}

// clone is a copy that later messages do not change.
func (c *claudeMessages) clone() *claudeMessages {
	out := &claudeMessages{ids: append([]string(nil), c.ids...), byID: make(map[string]*claudeMessage, len(c.byID))}
	for id, kept := range c.byID {
		copied := *kept
		out.byID[id] = &copied
	}
	return out
}

// shareLargestCounts gives each message the largest count of each kind any of the sessions reached for its id, so
// the session that claims it first, perhaps an earlier partial copy, does not hide a streamed message's later counts.
func shareLargestCounts(found []claudeRead) {
	largest := map[string][prices.Kinds]int64{}
	for _, item := range found {
		if item.messages == nil {
			continue
		}
		for id, kept := range item.messages.byID {
			have := largest[id]
			for kind, n := range kept.tokens {
				have[kind] = max(have[kind], n)
			}
			largest[id] = have
		}
	}
	for _, item := range found {
		if item.messages == nil {
			continue
		}
		for id, kept := range item.messages.byID {
			kept.tokens = largest[id]
		}
	}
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
	paths, order := map[string][]string{}, []string{}
	for _, key := range keys { // a session id in two project folders is one session (a copy), its top transcripts first
		id := key[strings.Index(key, "/")+1:]
		if _, ok := paths[id]; !ok {
			order = append(order, id)
		}
		paths[id] = append(paths[id], groups[key]...)
	}
	for _, id := range order {
		present[id] = true
		list := paths[id]
		sort.SliceStable(list, func(i, j int) bool { return !isSubagent(list[i]) && isSubagent(list[j]) })
		changed := false
		for _, path := range list {
			at, err := jsonread.Mtime(path)
			if err != nil {
				return nil, nil, err
			}
			changed = changed || at > since
		}
		if changed {
			found = append(found, readClaudeSession(id, list, nil))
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
			read.Usages, read.Readable, read.Claimed = item.usages(claimed[i]), true, claimed[i]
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

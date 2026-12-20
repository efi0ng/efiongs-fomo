package pmcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// What the Needs you list marks (a copy of the few words of its reply that are read: the list's own package is not
// imported, so a change there does not need a change here).
const (
	kindPR       = "pr"
	answerFailed = "failed"
	pcPrefix     = "pc."
)

type nyAnswer struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

type nyQuestion struct {
	AgentKey string    `json:"agent_key"`
	Title    string    `json:"title"`
	Kind     string    `json:"kind"`
	Where    string    `json:"where"`
	Answer   *nyAnswer `json:"answer"`
}

type nySource struct {
	Source     string       `json:"source"`
	LastSeen   time.Time    `json:"last_seen"`
	OutOfReach bool         `json:"out_of_reach"`
	Questions  []nyQuestion `json:"questions"`
	Lost       []nyLost     `json:"lost"`
}

type nyLost struct {
	AgentKey string `json:"agent_key"`
	Reason   string `json:"reason"`
}

type nyList struct {
	Offline bool       `json:"offline"`
	Error   string     `json:"error"`
	Sources []nySource `json:"sources"`
}

// needsYou is the Needs you list, when pm.toml names its settings file: one line for each question, not its why, its
// options or its ids. An offline list is FAILED above the last questions it kept, never taken for today's.
func (c *checker) needsYou(ctx context.Context) []Part {
	const heading = "needs you"
	if c.set.NeedsYou == "" {
		return nil
	}
	r := c.Run.Run(ctx, Call{Argv: []string{launcher(c.set.LoginFrom), "needs-you", "list", "--config", c.set.NeedsYou},
		Dir: c.set.LoginFrom, Timeout: needsYouLimit})
	if why := r.reason("needs-you list"); why != "" {
		return []Part{fail(heading, why)}
	}
	var list nyList
	if err := json.Unmarshal([]byte(r.Stdout), &list); err != nil {
		return []Part{fail(heading, "needs-you list: the list is not JSON")}
	}
	if list.Sources == nil { // the list always has sources, an empty one included; null or none is not its reply
		return []Part{fail(heading, "needs-you list: the reply has no sources")}
	}
	var lines []string
	if list.Offline {
		reason := list.Error
		if reason == "" {
			reason = "needs-you list: the service is offline"
		}
		lines = append(lines, failed(reason))
	}
	repos := map[string]bool{}
	for _, p := range c.readable() {
		if p.Repo != "" {
			repos[p.Repo] = true
		}
	}
	for _, src := range list.Sources {
		lines = append(lines, c.sourceLines(src, repos)...)
	}
	return []Part{{Heading: heading, Lines: lines}}
}

func (c *checker) sourceLines(src nySource, products map[string]bool) []string {
	var lines []string
	for _, q := range src.Questions {
		if q.Kind == kindPR && products[repoOfPullURL(q.Where)] {
			continue // its own line is under the pull requests
		}
		line := q.AgentKey + " " + q.Title
		if q.Kind == kindPR {
			line += " " + q.Where
		}
		switch {
		case q.Answer == nil:
		case q.Answer.State == answerFailed:
			line += " answer failed: " + q.Answer.Reason
		default:
			line += " answered"
		}
		lines = append(lines, line)
	}
	for _, l := range src.Lost {
		lines = append(lines, fmt.Sprintf("%s answer lost: %s", l.AgentKey, l.Reason))
	}
	if src.OutOfReach && (strings.HasPrefix(src.Source, pcPrefix) || len(src.Questions) > 0 || len(src.Lost) > 0) {
		lines = append(lines, fmt.Sprintf("%s last seen %d min ago", src.Source, int(c.Now().Sub(src.LastSeen).Minutes())))
	}
	return lines
}

// repoOfPullURL is owner/name of a pull request's address, https://host/owner/name/pull/<n>; "" for any other.
func repoOfPullURL(url string) string {
	parts := strings.Split(strings.TrimSuffix(url, "/"), "/")
	if len(parts) < 5 || parts[len(parts)-2] != "pull" {
		return ""
	}
	return parts[len(parts)-4] + "/" + parts[len(parts)-3]
}

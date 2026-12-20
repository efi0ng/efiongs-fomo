package pmcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

const (
	notInHerdr   = "not in a Herdr terminal"
	terminalVar  = "HC_TERMINAL_ID"
	steerLabel   = "pm=steer"
	notFoundKind = "not_found"
)

type terminal struct {
	Address string `json:"address"`
	Status  string `json:"status"`
	Turn    *int   `json:"turn"`
	Where   string `json:"where"`
}

type machine struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type terminalList struct {
	Terminals []terminal `json:"terminals"`
	Machines  []machine  `json:"machines"`
}

// herdrReply is `hc ls --json`, or why it could not be read.
func (c *checker) herdrList(ctx context.Context, extra ...string) (terminalList, string) {
	argv := append([]string{"hc", "ls", "--json"}, extra...)
	r := c.Run.Run(ctx, Call{Argv: argv, Timeout: hcLimit})
	if why := hcReason(r, "hc ls"); why != "" {
		return terminalList{}, why
	}
	var list terminalList
	if err := json.Unmarshal([]byte(r.Stdout), &list); err != nil {
		return terminalList{}, "hc ls: the list is not JSON"
	}
	return list, ""
}

func (c *checker) envValue(name string) string {
	for i := len(c.Env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(c.Env[i], "="); ok && k == name {
			return v
		}
	}
	return ""
}

// spaceOf is the text before the first / of a terminal's where, trimmed, and the rest after it.
func spaceOf(where string) (space, tab string, ok bool) {
	space, tab, ok = strings.Cut(where, "/")
	return strings.TrimSpace(space), strings.TrimSpace(tab), ok
}

// sessions is the terminals of the caller's own Herdr space, each with its label, the ones labelled pm=steer
// elsewhere, and the machines Herdr cannot reach. When the caller's own space cannot be found, that is said on its
// own line and the rest still prints.
func (c *checker) sessions(ctx context.Context) []Part {
	const heading = "sessions"
	self := c.envValue(terminalVar)
	if self == "" {
		return []Part{{Heading: heading, Lines: []string{notInHerdr}}}
	}
	all, why := c.herdrList(ctx)
	if why != "" {
		return []Part{fail(heading, why)}
	}
	var out []string
	var own []terminal
	listed := map[string]bool{}
	space, why := callerSpace(all, self)
	if why != "" {
		out = append(out, failed(why))
	}
	for _, t := range all.Terminals {
		if s, _, ok := spaceOf(t.Where); why == "" && ok && s == space {
			own = append(own, t)
			listed[t.Address] = true
		}
	}
	out = append(out, c.labelled(ctx, own, func(t terminal) string { _, tab, _ := spaceOf(t.Where); return tab })...)
	steered, why := c.herdrList(ctx, "--label", steerLabel)
	if why != "" {
		out = append(out, failed(why))
	}
	var others []terminal
	for _, t := range steered.Terminals {
		if !listed[t.Address] {
			listed[t.Address] = true
			others = append(others, t)
		}
	}
	out = append(out, c.labelled(ctx, others, func(t terminal) string { return t.Where })...)
	for _, m := range all.Machines {
		if m.State != "connected" {
			out = append(out, fmt.Sprintf("%s: %s", m.Name, m.State))
		}
	}
	return []Part{{Heading: heading, Lines: out}}
}

// callerSpace is the space of the caller's own terminal, or why it cannot be told.
func callerSpace(all terminalList, self string) (string, string) {
	for _, t := range all.Terminals {
		if t.Address == self {
			space, _, ok := spaceOf(t.Where)
			if !ok {
				return "", "hc ls: the where of " + self + " has no space"
			}
			return space, ""
		}
	}
	return "", "hc ls: " + terminalVar + " " + self + " is not in the list"
}

// labelled is a line for each terminal, its label read with `hc get`; one that closed since the list is left out.
func (c *checker) labelled(ctx context.Context, terminals []terminal, tab func(terminal) string) []string {
	lines := make([]string, len(terminals))
	var wg sync.WaitGroup
	for i, t := range terminals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if label, gone := c.label(ctx, t.Address); !gone {
				lines[i] = t.line(tab(t), label)
			}
		}()
	}
	wg.Wait()
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// line is `<address> <status> t<turn> <tab> pm=<label>`; what Herdr does not give is left out.
func (t terminal) line(tab, label string) string {
	words := []string{t.Address}
	if t.Status != "" {
		words = append(words, t.Status)
	}
	if t.Turn != nil {
		words = append(words, fmt.Sprintf("t%d", *t.Turn))
	}
	words = append(words, tab)
	if label != "" {
		words = append(words, "pm="+label)
	}
	return strings.Join(words, " ")
}

// label is the terminal's pm label as `hc get` gives it, or `FAILED: <reason>` when it could not be read. gone is a
// terminal that closed between the two calls: it is left out.
func (c *checker) label(ctx context.Context, address string) (label string, gone bool) {
	r := c.Run.Run(ctx, Call{Argv: []string{"hc", "get", address, "--json"}, Timeout: hcLimit})
	var reply struct {
		Labels map[string]string `json:"labels"`
		Error  struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parsed := json.Unmarshal([]byte(r.Stdout), &reply) == nil
	if r.Err == nil && r.Code != 0 {
		// hc writes its errors to stdout or to stderr
		var e struct{ Error struct{ Kind string } }
		for _, text := range []string{r.Stdout, r.Stderr} {
			if json.Unmarshal([]byte(strings.TrimSpace(text)), &e) == nil && e.Error.Kind == notFoundKind {
				return "", true
			}
		}
	}
	if why := hcReason(r, "hc get"); why != "" {
		return failed(why), false
	}
	if !parsed {
		return failed("hc get: the reply is not JSON"), false
	}
	return reply.Labels["pm"], false
}

// hcReason is why an hc call failed: hc's own errors are JSON with a message, on stdout or stderr, and that
// message is the reason; otherwise the last line of its error.
func hcReason(r Result, prog string) string {
	why := r.reason(prog)
	if why == "" || r.Err != nil {
		return why
	}
	for _, text := range []string{r.Stdout, r.Stderr} {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(text)), &e) == nil && e.Error.Message != "" {
			return prog + ": " + e.Error.Message
		}
	}
	return why
}

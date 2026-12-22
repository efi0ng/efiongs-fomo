// Package agentcheck says which chosen models a harness does not take. It only warns: a session that starts on the
// harness's default model is better than none, so nothing here stops work.
package agentcheck

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Entry is one model the project chose: Agent is empty for the orchestrator's (the harness's default model).
type Entry struct {
	Harness, Agent, Model string
}

// ListTimeout bounds a harness's model listing.
const ListTimeout = 20 * time.Second

// Lister returns the models a harness lists, as provider/model (PI's also as the bare model). An empty list with a nil
// error means the harness lists none: it is logged in to no provider, or it cannot list them.
type Lister func(harness string) ([]string, error)

var (
	claudeAliases = map[string]bool{"default": true, "best": true, "sonnet": true, "opus": true, "haiku": true, "opusplan": true, "inherit": true}
	claudeFullRe  = regexp.MustCompile(`^claude-[a-z0-9][a-z0-9.-]*(\[1m\])?$`)
)

// Check returns one warning for each entry the harness does not take, one for each harness whose listing failed or
// was empty, and one for each harness and provider it lists no model of. A harness lists only the providers it is
// logged in to, so a model of an unlisted provider is not checked rather than called wrong.
func Check(entries []Entry, list Lister) []string {
	var warnings []string
	listed := map[string][]string{}
	failed := map[string]bool{}
	unlisted := map[string]bool{}
	for _, e := range entries {
		var known bool
		if e.Harness == "claude" {
			known = claudeAliases[e.Model] || claudeFullRe.MatchString(e.Model)
		} else {
			models, seen := listed[e.Harness]
			if !seen && !failed[e.Harness] {
				var err error
				models, err = list(e.Harness)
				switch {
				case err != nil:
					failed[e.Harness] = true
					warnings = append(warnings, fmt.Sprintf("warning: %s: could not list its models (%v); the chosen models are not checked", e.Harness, err))
				case len(models) == 0:
					failed[e.Harness] = true
					warnings = append(warnings, fmt.Sprintf("warning: %s: the chosen models are not checked: %s lists no models (not logged in to any provider)", e.Harness, e.Harness))
				}
				listed[e.Harness] = models
			}
			if failed[e.Harness] {
				continue
			}
			if provider, _, ok := strings.Cut(e.Model, "/"); ok && !hasProvider(models, provider) {
				if key := e.Harness + "\x00" + provider; !unlisted[key] {
					unlisted[key] = true
					warnings = append(warnings, fmt.Sprintf("warning: %s: models of provider %q are not checked: %s lists none for that provider (not logged in to it)", e.Harness, provider, e.Harness))
				}
				continue
			}
			known = Listed(models, e.Model)
		}
		if !known {
			warnings = append(warnings, fmt.Sprintf("warning: %s: %s: model %q is not one %s takes; %s's default model will be used", e.Harness, who(e), e.Model, e.Harness, e.Harness))
		}
	}
	return warnings
}

// hasProvider reports whether models holds a provider/model of provider.
func hasProvider(models []string, provider string) bool {
	for _, m := range models {
		if strings.HasPrefix(m, provider+"/") {
			return true
		}
	}
	return false
}

func who(e Entry) string {
	if e.Agent == "" {
		return "session default"
	}
	return "agent " + e.Agent
}

// Listed reports whether model is among models, as written or without a ":level" suffix.
func Listed(models []string, model string) bool {
	for _, m := range models {
		if m == model {
			return true
		}
	}
	if base, _, ok := strings.Cut(model, ":"); ok {
		return Listed(models, base)
	}
	return false
}

// Exec is the Lister that runs the harness's own listing command, at most timeout each. Claude Code has none.
// OpenCode 2 without --standalone starts its managed service on one machine-wide port, which fails where another OpenCode runs.
func Exec(timeout time.Duration) Lister {
	return func(harness string) ([]string, error) {
		switch harness {
		case "opencode":
			out, err := run(timeout, "opencode", "models", "--standalone")
			return parseLines(out), err
		case "pi":
			out, err := run(timeout, "pi", "--list-models")
			return parseTable(out), err
		}
		return nil, nil
	}
}

func run(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := command.Context(ctx, name, args...)
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("no answer in %s", timeout)
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// parseLines reads one provider/model per line.
func parseLines(out []byte) []string {
	var models []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 1 && strings.Contains(f[0], "/") {
			models = append(models, f[0])
		}
	}
	return models
}

// parseTable reads PI's table (provider, model, ...) and lists each model as provider/model and as model.
func parseTable(out []byte) []string {
	var models []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Scan() // the header
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) >= 2 {
			models = append(models, f[0]+"/"+f[1], f[1])
		}
	}
	return models
}

// Memo returns a Lister that asks list once per harness and answers again from what it got, error included.
func Memo(list Lister) Lister {
	type answer struct {
		models []string
		err    error
	}
	got := map[string]answer{}
	return func(harness string) ([]string, error) {
		a, ok := got[harness]
		if !ok {
			a.models, a.err = list(harness)
			got[harness] = a
		}
		return a.models, a.err
	}
}

// PIModel is the name PI takes for model, given PI's listing: openai/<id> becomes openai-codex/<id> where PI lists
// models of openai-codex and none of openai (PI signed in with a ChatGPT login only, which it names openai-codex).
// Any other model, or listing, leaves model as written.
func PIModel(models []string, model string) string {
	id, ok := strings.CutPrefix(model, "openai/")
	if !ok || hasProvider(models, "openai") || !hasProvider(models, "openai-codex") {
		return model
	}
	return "openai-codex/" + id
}

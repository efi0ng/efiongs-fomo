// Package logins is the model logins a pod is given, chosen before a pod is rented: the ChatGPT login the Monitor holds
// (asked over the broker, proved against OpenAI for a PI or OpenCode session, the route chosen as `review` chooses it),
// Claude's token (read from a local file the machine file names, never asked over the broker) and the paid key (only for a
// PI or OpenCode pod, only when the Monitor's switch is on and the subscription is unavailable). A reason it returns
// holds no token.
package logins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/secretfiles"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// Logins is what a pod is given of the model logins. Every text but Notes is a secret.
type Logins struct {
	Set bool // the machine file names model logins; false: nothing here is used
	// Route is how the session pays: modellogin.Subscription or modellogin.Paid for a PI or OpenCode pod, "" for a Claude pod.
	Route   string
	ChatGPT string // the ChatGPT token: the session's own on the subscription route, else the other harness's, unchecked ("" when none)
	PaidKey string // the paid key, on the paid route only
	Claude  string // Claude's token ("" when none)
	Notes   []string
}

// Secrets are every secret text, for scrubbing a message.
func (l Logins) Secrets() []string {
	var out []string
	for _, s := range []string{l.ChatGPT, l.PaidKey, l.Claude} {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Feeds is whether the pod is fed renewals of the ChatGPT login: a paid-key pod is not.
func (l Logins) Feeds() bool { return l.Set && l.Route != modellogin.Paid }

// Resolve chooses the model logins for a session of harness. With no [model_login] it gives none. An error is a refusal
// before anything is rented: OpenAI's code and message, or what is missing, never a token.
func Resolve(ctx context.Context, c config.Config, harness string, src *modellogin.Source) (Logins, error) {
	m := c.ModelLogin
	if m == nil {
		return Logins{}, nil
	}
	if src == nil {
		return Logins{}, errors.New("model_login is set and no source of the model login was given")
	}
	l := Logins{Set: true}
	claude, note := claudeToken(c, *m)
	l.Claude = claude
	if harness == "claude" { // a Claude pod without its token or a file to put it in would be rented to no use
		if claude == "" {
			return Logins{}, errors.New("a claude session needs Claude's token, and " + strings.TrimSuffix(note, ": the pod has no Claude login"))
		}
	}
	if note != "" {
		l.Notes = append(l.Notes, note)
	}
	if harness == "claude" { // a Claude session asks OpenAI nothing: the Monitor's token goes on unchecked, for the other harness
		answer, err := src.Ask(ctx)
		switch {
		case err != nil:
			l.Notes = append(l.Notes, scrub.Text(fmt.Sprintf("the Monitor did not answer (%v): the pod has no ChatGPT login until its renewal", err), l.Secrets()...))
		case scrub.Clean(answer.Token) == "":
			l.Notes = append(l.Notes, "the Monitor holds no ChatGPT login: the pod has none until its renewal")
		default:
			l.ChatGPT = scrub.Clean(answer.Token)
		}
		return l, nil
	}
	route, why := src.Choose(ctx, paidKey(c), c.PaidKeyName)
	if why != "" {
		return Logins{}, errors.New(scrub.Text(why, l.Claude))
	}
	secret := scrub.Clean(route.Secret)
	l.Route = route.Kind
	if route.Kind == modellogin.Paid {
		l.PaidKey = secret
		if c.Session == nil || c.Session.ModelFile == "" {
			return Logins{}, errors.New("the paid key is the route and the project's file has no [session] model_file to put it in")
		}
	} else {
		l.ChatGPT = secret
	}
	return l, nil
}

// paidKey is the paid key in the machine file's file, "" when it names none or holds none.
func paidKey(c config.Config) string {
	if c.PaidKeyFile == "" || c.PaidKeyName == "" {
		return ""
	}
	data, err := os.ReadFile(config.Path(c.PaidKeyFile))
	if err != nil {
		return ""
	}
	v, _ := secretfiles.Lookup(string(data), c.PaidKeyName)
	return scrub.Clean(v)
}

// claudeToken is Claude's token from the local JSON file, "" with one note (names only) when there is none to give.
func claudeToken(c config.Config, m config.ModelLogin) (token, note string) {
	if m.ClaudeTokenFile == "" {
		return "", "no Claude token file is named in [model_login]: the pod has no Claude login"
	}
	path, err := c.LocalPath(m.ClaudeTokenFile)
	if err != nil {
		return "", "the Claude token file cannot be found: the pod has no Claude login"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Sprintf("the Claude token file %s cannot be read: the pod has no Claude login", m.ClaudeTokenFile)
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return "", fmt.Sprintf("the Claude token file %s is not a JSON object: the pod has no Claude login", m.ClaudeTokenFile)
	}
	text, _ := fields[m.Field()].(string)
	if text = strings.TrimSpace(text); text == "" {
		return "", fmt.Sprintf("the Claude token file %s has no %q: the pod has no Claude login", m.ClaudeTokenFile, m.Field())
	}
	return text, ""
}

// ClaudeTokenNote says why Claude's token is missing, "" when it is there: the machine file's [model_login] names a file that holds it.
func ClaudeTokenNote(c config.Config) string {
	if c.ModelLogin == nil {
		return "the machine file has no [model_login]"
	}
	if _, note := claudeToken(c, *c.ModelLogin); note != "" {
		return strings.TrimSuffix(note, ": the pod has no Claude login")
	}
	return ""
}

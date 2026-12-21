package words

import (
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The model logins (owner 2026-12-11): the ChatGPT and Claude logins the monitor keeps for the pods. A login that
// works shows nothing; one that is not signed in or is refused is red, because pods cannot start on it; one that ends within three
// days, or whose last sign-in did not finish, is amber. Nothing here opens the browser: only the Sign in button does.
const (
	signInKind = "signin" // signin:chatgpt, signin:claude: run inside the monitor, not as a command
	// EndsSoon is how close to its end a login shows amber.
	EndsSoon = 72 * time.Hour
)

// LoginState is one login as the logins' vault reads it; the vault decides nothing about words.
type LoginState struct {
	ID         string    // chatgpt or claude
	Name       string    // ChatGPT or Claude
	SignedIn   bool      // a login is stored
	Unreadable bool      // the file is there and cannot be read: the state is not known
	Refused    bool      // the provider refused the stored login: only a new sign-in mends it
	Waiting    bool      // a sign-in is running and waits for the browser
	Failure    string    // the words of the last sign-in that did not finish, else ""
	Ends       time.Time // when the stored login ends; zero when not known
	Saved      time.Time // when the stored login was saved (the Claude token's); zero when not known
}

// SignInID is the id of a login's Sign in button.
func SignInID(login string) string { return signInKind + ":" + login }

// SignInLogin is the login a Sign in button's id names.
func SignInLogin(id string) (string, bool) {
	kind, login, _ := strings.Cut(id, ":")
	return login, kind == signInKind && login != ""
}

func endsIn(d time.Duration) string {
	switch {
	case d <= 0:
		return "has ended."
	case d < 24*time.Hour:
		return "ends in " + countWords(int((d+time.Hour-1)/time.Hour), "hour.", "hours.")
	}
	return "ends in " + countWords(int((d+24*time.Hour-1)/(24*time.Hour)), "day.", "days.")
}

// loginWarning is the warning of one login, nil when it works and is not about to end.
func loginWarning(s LoginState, at time.Time) *Warning {
	signIn := button(SignInID(s.ID), "Sign in", toneGo, nil)
	lost := "Pods can't start on your " + s.Name + " login."
	failure := func(text string) string {
		if s.Failure == "" {
			return text
		}
		return text + " " + s.Failure
	}
	broken := !s.SignedIn || s.Refused
	switch {
	case s.Waiting:
		level := Amber
		if broken {
			level = Red
		}
		return &Warning{Level: level, Title: "Signing in to " + s.Name + ".", Detail: "Waiting for your browser.", Actions: []Action{}}
	case s.Unreadable:
		return &Warning{Level: Amber, Title: s.Name + "'s login: can't tell.", Detail: "The login file can't be read.", Actions: []Action{}}
	case !s.SignedIn:
		return &Warning{Level: Red, Title: s.Name + " is not signed in.", Detail: failure(lost), Actions: []Action{signIn}}
	case s.Refused:
		return &Warning{Level: Red, Title: s.Name + " refused the login.", Detail: failure(lost + " Sign in again."), Actions: []Action{signIn}}
	case s.Failure != "":
		return &Warning{Level: Amber, Title: s.Name + " sign-in did not finish.", Detail: s.Failure, Actions: []Action{signIn}}
	case !s.Ends.IsZero() && s.Ends.Sub(at) <= EndsSoon:
		return &Warning{Level: Amber, Title: fmt.Sprintf("%s's login %s", s.Name, endsIn(s.Ends.Sub(at))),
			Detail: "Pods can't start on it after that. Sign in again to renew it.", Actions: []Action{signIn}}
	}
	return nil
}

// LoginWarnings are the warnings for the logins, reds first, for the top of the window.
func LoginWarnings(states []LoginState, at time.Time) []Warning {
	var red, amber []Warning
	for _, s := range states {
		if w := loginWarning(s, at); w != nil && w.Level == Red {
			red = append(red, *w)
		} else if w != nil {
			amber = append(amber, *w)
		}
	}
	return append(red, amber...)
}

// WithPodRefusals marks the Claude login refused when a Claude pod's session stopped for want of its token (the pod says login) and the token
// was not saved after that pod started: a newer token has not been given to that pod's session, but it is the sign-in's work to ask for. A pod
// whose start is not known counts. ChatGPT is never marked here: a pod's token also lapses while the monitor is closed, so only the vault's own
// reading of the login asks for a sign-in.
func WithPodRefusals(states []LoginState, results []sources.Result, setup Setup, now time.Time) []LoginState {
	out := append([]LoginState(nil), states...)
	var starts []time.Time // the start of each Claude pod that stopped for its login; zero when not known
	for _, p := range podsOf(InputsOf(results, setup), nil) {
		if p.Session == nil || p.Session.Stopped != "login" || p.Session.Harness != "claude" {
			continue
		}
		start := time.Time{}
		switch {
		case p.Machine != nil && p.Machine.AgeS != nil:
			start = now.Add(-time.Duration(*p.Machine.AgeS * float64(time.Second)))
		case p.Machine == nil && p.Detail != nil:
			start = now.Add(-time.Duration(p.Detail.AgeS) * time.Second)
		}
		starts = append(starts, start)
	}
	for i := range out {
		for _, start := range starts {
			if out[i].ID == "claude" && out[i].SignedIn && (start.IsZero() || !out[i].Saved.After(start)) {
				out[i].Refused = true
			}
		}
	}
	return out
}

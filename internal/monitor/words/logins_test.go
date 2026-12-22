package words

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// A login that is not signed in or is refused warns red and says what is lost; one ending within three days warns amber; a login
// that works shows nothing, however far from its end; a sign-in that runs shows "Waiting for your browser" and offers no second press.
func TestLoginsWarnRedWhenLostAmberWhenEndingAndNothingWhenTheyWork(t *testing.T) {
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	state := func(change func(*LoginState)) LoginState {
		s := LoginState{ID: "chatgpt", Name: "ChatGPT", SignedIn: true, Ends: at.Add(20 * 24 * time.Hour)}
		change(&s)
		return s
	}
	cases := []struct {
		name         string
		state        LoginState
		level, title string
		detail       string
		button       bool
	}{
		{"works", state(func(*LoginState) {}), "", "", "", false},
		{"four days left", state(func(s *LoginState) { s.Ends = at.Add(4 * 24 * time.Hour) }), "", "", "", false},
		{"three days left", state(func(s *LoginState) { s.Ends = at.Add(72 * time.Hour) }), Amber, "ChatGPT's login ends in 3 days.", "Pods can't start", true},
		{"hours left", state(func(s *LoginState) { s.Ends = at.Add(5 * time.Hour) }), Amber, "ChatGPT's login ends in 5 hours.", "", true},
		{"not signed in", state(func(s *LoginState) { s.SignedIn, s.Ends = false, time.Time{} }), Red, "ChatGPT is not signed in.", "Pods can't start on your ChatGPT login.", true},
		{"refused", state(func(s *LoginState) { s.Refused = true }), Red, "ChatGPT refused the login.", "Pods can't start", true},
		{"a failed sign-in with a working login", state(func(s *LoginState) { s.Failure = "It stopped." }), Amber, "ChatGPT sign-in did not finish.", "It stopped.", true},
		{"waiting and not signed in", state(func(s *LoginState) { s.SignedIn, s.Waiting = false, true }), Red, "Signing in to ChatGPT.", "Waiting for your browser.", false},
		{"waiting with a working login", state(func(s *LoginState) { s.Waiting = true }), Amber, "Signing in to ChatGPT.", "Waiting for your browser.", false},
		{"cannot read the file", state(func(s *LoginState) { s.Unreadable = true }), Amber, "ChatGPT's login: can't tell.", "", false},
	}
	for _, c := range cases {
		got := LoginWarnings([]LoginState{c.state}, at)
		if c.level == "" {
			if len(got) != 0 {
				t.Errorf("%s: warned %+v", c.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].Level != c.level || got[0].Title != c.title || !strings.Contains(got[0].Detail, c.detail) || (len(got[0].Actions) == 1) != c.button {
			t.Errorf("%s: got %+v", c.name, got)
			continue
		}
		if c.button && (got[0].Actions[0].ID != "signin:chatgpt" || got[0].Actions[0].Label != "Sign in") {
			t.Errorf("%s: button %+v", c.name, got[0].Actions)
		}
	}
	both := LoginWarnings([]LoginState{state(func(s *LoginState) { s.Ends = at.Add(time.Hour) }), {ID: "claude", Name: "Claude"}}, at)
	if len(both) != 2 || both[0].Level != Red || both[1].Level != Amber {
		t.Errorf("reds come first: %+v", both)
	}
	if login, ok := SignInLogin("signin:claude"); !ok || login != "claude" {
		t.Error("a sign-in button's id is not read")
	}
	if _, ok := SignInLogin("drop:sample-dev-x"); ok {
		t.Error("another button's id read as a sign-in")
	}
}

func TestAClaudePodsLoginStopRaisesTheSignInWarningOnlyForATokenOlderThanThePod(t *testing.T) {
	report := sources.PodReport{Job: "sample-dev-1", ReceivedS: 5, Body: bodyOf(sources.PodBody{IdleS: 60, Turn: "over", Stopped: "login", Harness: "claude"})}
	readings := func(pod sources.Machine, rep sources.PodReport) []sources.Result {
		return with(machines(pod), reportsOf(rep))
	}
	signedIn := func(saved time.Duration) []LoginState {
		return []LoginState{{ID: "chatgpt", SignedIn: true}, {ID: "claude", Name: "Claude", SignedIn: true, Saved: now.Add(-saved)}}
	}
	pod := sessionPod("sample-dev-1", 3600) // up for an hour
	refused := func(states []LoginState) bool { return states[1].Refused }
	if got := WithPodRefusals(signedIn(48*time.Hour), readings(pod, report), listed, now); !refused(got) {
		t.Errorf("a token older than the pod: %+v", got)
	}
	if got := WithPodRefusals(signedIn(10*time.Minute), readings(pod, report), listed, now); refused(got) {
		t.Errorf("a token saved after the pod started: %+v", got)
	}
	other := report
	other.Body = bodyOf(sources.PodBody{IdleS: 60, Turn: "over", Stopped: "login", Harness: "pi"})
	if got := WithPodRefusals(signedIn(48*time.Hour), readings(pod, other), listed, now); refused(got) || got[0].Refused {
		t.Errorf("a ChatGPT pod's refusal only shows in its row: %+v", got)
	}
}

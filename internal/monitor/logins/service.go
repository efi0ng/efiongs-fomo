// Package logins is the Monitor's keeper of the model logins: the ChatGPT login (package chatgpttoken) and the Claude token, in the login
// folder the computer's settings name, where they already are and never copied (another program may use the same folder at the
// same time: the renewal's lock file holds them to one renewal). It renews the ChatGPT access token while the Monitor is open and
// signs in when the owner presses a button. It decides no words: it reads the logins as words.LoginState and package words decides
// what the owner sees. No token is ever logged or put in an error.
package logins

import (
	"errors"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/chatgpttoken"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

const (
	// ChatGPT and Claude are the logins' ids (the sign-in buttons' too).
	ChatGPT = "chatgpt"
	Claude  = "claude"

	// keepLife is how much life the stored access token keeps: renewal starts when it has less (a token lasts an hour).
	keepLife    = 50 * time.Minute
	renewEvery  = time.Minute
	chatgptWait = 10 * time.Minute
	claudeWait  = time.Minute // a sign-in that has printed no token by then will not
	chatgptNoun = "ChatGPT"
	claudeNoun  = "Claude"
)

// Service keeps the logins in Dir. Everything outside the process is a field, so a test runs none.
type Service struct {
	Dir        string
	ChatGPT    *chatgpttoken.Manager
	RunClaude  Runner
	Open       func(string) error // opens the browser for the ChatGPT sign-in; nil is the system's
	ClaudeWait time.Duration      // how long a Claude sign-in may run
	Now        func() time.Time
	Log        func(string)
	Changed    func() // called after a sign-in starts or ends, so the window shows it

	mu       sync.Mutex
	refused  bool            // OpenAI refused the stored login: nothing renews until a sign-in
	waiting  map[string]bool // the sign-ins that run
	failure  map[string]string
	lastNote string // the last renewal failure logged, so a failure that goes on is logged once
}

// New is the service on dir.
func New(dir string, log func(string)) *Service {
	return &Service{Dir: dir, ChatGPT: chatgpttoken.New(dir), RunClaude: runClaude, ClaudeWait: claudeWait, Now: time.Now, Log: log,
		waiting: map[string]bool{}, failure: map[string]string{}}
}

func (s *Service) changed() {
	if s.Changed != nil {
		s.Changed()
	}
}

// Readings are the logins as the window shows them, ChatGPT first.
func (s *Service) Readings() []words.LoginState {
	s.mu.Lock()
	refused, waiting, failure := s.refused, s.waiting, s.failure
	chatgpt := words.LoginState{ID: ChatGPT, Name: chatgptNoun, Refused: refused, Waiting: waiting[ChatGPT], Failure: failure[ChatGPT]}
	claude := words.LoginState{ID: Claude, Name: claudeNoun, Waiting: waiting[Claude], Failure: failure[Claude]}
	s.mu.Unlock()

	switch rec, err := s.ChatGPT.Load(); {
	case err == nil && rec.RefreshToken != "":
		chatgpt.SignedIn, chatgpt.Ends = true, time.Unix(rec.RefreshExpiresAt, 0)
	case err != nil && !errors.Is(err, chatgpttoken.ErrNotSignedIn) && !errors.Is(err, chatgpttoken.ErrDamaged):
		chatgpt.Unreadable = true
	}
	rec, found, readable := s.loadClaude()
	claude.SignedIn, claude.Unreadable = found, !readable
	if found {
		claude.Saved = time.Unix(rec.SavedAt, 0)
		claude.Ends = claude.Saved.Add(claudeLifetime)
	}
	return []words.LoginState{chatgpt, claude}
}

// Renew keeps the stored ChatGPT access token above 50 minutes of life. A refusal that needs a sign-in is kept and not tried
// again until the owner signs in; any other failure is tried again at the next call. A login that is missing or damaged has
// nothing to renew.
func (s *Service) Renew() {
	s.mu.Lock()
	skip := s.refused || s.waiting[ChatGPT]
	s.mu.Unlock()
	if skip {
		return
	}
	_, _, err := s.ChatGPT.AccessToken(keepLife)
	var again *chatgpttoken.SignInAgainError
	switch {
	case err == nil:
		s.note("")
	case errors.Is(err, chatgpttoken.ErrNotSignedIn), errors.Is(err, chatgpttoken.ErrDamaged):
	case errors.As(err, &again):
		s.mu.Lock()
		s.refused = true
		s.mu.Unlock()
		s.note("the ChatGPT login was refused: " + err.Error())
		s.changed()
	default:
		s.note("the ChatGPT login could not be renewed: " + err.Error())
	}
}

// ErrSignInNeeded is a refusal that only a new sign-in mends: asking again would not help, so nothing is asked.
var ErrSignInNeeded = errors.New("the ChatGPT login needs a sign-in")

// Token is a ChatGPT access token with at least minLife left, for a pod. It goes through the one manager that renews, so there is one
// refresh at a time. OpenAI's refusal is kept as Renew keeps it, and until a sign-in nothing is asked of OpenAI again.
func (s *Service) Token(minLife time.Duration) (string, error) {
	s.mu.Lock()
	refused := s.refused
	s.mu.Unlock()
	if refused {
		return "", ErrSignInNeeded
	}
	token, _, err := s.ChatGPT.AccessToken(minLife)
	var again *chatgpttoken.SignInAgainError
	if errors.As(err, &again) {
		s.mu.Lock()
		s.refused = true
		s.mu.Unlock()
		s.changed()
	}
	return token, err
}

func (s *Service) note(text string) {
	s.mu.Lock()
	same := text == s.lastNote
	s.lastNote = text
	s.mu.Unlock()
	if text != "" && !same && s.Log != nil {
		s.Log(text)
	}
}

// Run renews at once and then every minute until stop closes.
func (s *Service) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(renewEvery)
	defer ticker.Stop()
	for {
		s.Renew()
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

// SignIn starts the sign-in of a login and returns at once: it runs in its own goroutine while the browser is waited for. It
// reports false when that sign-in already runs or the login is not known.
func (s *Service) SignIn(login string) bool {
	if login != ChatGPT && login != Claude {
		return false
	}
	s.mu.Lock()
	if s.waiting[login] {
		s.mu.Unlock()
		return false
	}
	s.waiting[login], s.failure[login] = true, ""
	s.mu.Unlock()
	s.changed()
	go func() {
		failure := s.signInChatGPT
		if login == Claude {
			failure = s.signInClaude
		}
		said := failure()
		s.mu.Lock()
		s.waiting[login], s.failure[login] = false, said
		if login == ChatGPT && said == "" {
			s.refused = false
		}
		s.mu.Unlock()
		s.changed()
	}()
	return true
}

// signInChatGPT is the ChatGPT sign-in: its failure in words, "" when the login is saved. A damaged store is replaced.
func (s *Service) signInChatGPT() string {
	if err := s.ChatGPT.Login(chatgpttoken.LoginOptions{Open: s.Open, Wait: chatgptWait}); err != nil {
		return "The sign-in did not finish: " + err.Error() + "."
	}
	return ""
}

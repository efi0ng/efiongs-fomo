// Package modelanswer is the Factory Monitor's answer to `review`'s model-login request: on the broker subject
// models.login it gives the owner's ChatGPT access token (at least 45 minutes of life, through the one chatgpttoken manager)
// and the paid-key switch, or no token with the reason in the Monitor's words. The wire shape is the Factory's
// (internal/modellogin, cmd/review/README.md). No answer holds the refresh token, and nothing is logged but the subject asked
// and the outcome.
package modelanswer

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/chatgpttoken"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/logins"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/podfeed"
)

const (
	// NoTokenWait is how long a Monitor with no token waits before saying so: `review` takes the first answer within 10 seconds, so
	// another Monitor's token, sent at once, wins. It stays well under those 10 seconds.
	NoTokenWait    = 3 * time.Second
	reconnectWait  = 2 * time.Second
	retryLogin     = time.Minute // a PC with no broker login yet looks again every minute
	reconnectTries = 30
)

// Answerer serves the subject. Everything outside the process is a field, so a test runs none.
type Answerer struct {
	Token       func(minLife time.Duration) (string, error) // logins.Service.Token
	UsePaidKey  func() bool                                 // the Monitor's switch, read at each request
	NoTokenWait time.Duration
	Log         func(string)

	// ReconnectWait is the pause between the connection's tries (a test shortens it).
	ReconnectWait time.Duration
	// ReconnectTries is how many tries a lost connection makes before it is closed and Serve reads the broker login again (default 30: a broker
	// remade with another address or password, as the CI box is, is found without restarting the Monitor).
	ReconnectTries int
}

// ReasonFor is the Monitor's words for a token it cannot give.
func ReasonFor(err error) string {
	var again *chatgpttoken.SignInAgainError
	switch {
	case errors.Is(err, chatgpttoken.ErrNotSignedIn), errors.Is(err, chatgpttoken.ErrDamaged):
		return "no ChatGPT login is stored"
	case errors.Is(err, logins.ErrSignInNeeded), errors.As(err, &again):
		return "the ChatGPT login was refused or has lapsed; sign in again in the Factory Monitor"
	default:
		return "the ChatGPT login could not be renewed"
	}
}

// Answer is the reply to one request: the token and the switch, or no token and the reason.
func (a *Answerer) Answer() modellogin.Answer {
	token, err := a.Token(podfeed.MinLife)
	if err != nil || token == "" {
		if err == nil {
			err = chatgpttoken.ErrNotSignedIn
		}
		return modellogin.Answer{V: modellogin.ProtocolVersion, Reason: ReasonFor(err), UsePaidKey: a.paid()}
	}
	return modellogin.Answer{V: modellogin.ProtocolVersion, Token: token, UsePaidKey: a.paid()}
}

// paid is the owner's switch now: read when the reply is made, after a renewal or a wait that could have outlasted a change.
func (a *Answerer) paid() bool { return a.UsePaidKey != nil && a.UsePaidKey() }

func (a *Answerer) log(line string) {
	if a.Log != nil {
		a.Log(line)
	}
}

// handle answers one request: at once with a token, after NoTokenWait without. A request that is not version 1 gets no answer.
func (a *Answerer) handle(msg *nats.Msg, stop <-chan struct{}) {
	var req modellogin.Request
	if json.Unmarshal(msg.Data, &req) != nil || req.V != modellogin.ProtocolVersion {
		a.log(modellogin.Subject + ": asked in a form this Monitor does not know, not answered")
		return
	}
	answer := a.Answer()
	outcome := "answered with a token"
	if answer.Token == "" {
		outcome = "answered without a token (" + answer.Reason + ")"
		select {
		case <-time.After(a.NoTokenWait):
		case <-stop:
			return
		}
		answer.UsePaidKey = a.paid()
	}
	data, err := json.Marshal(answer)
	if err != nil || msg.Respond(data) != nil {
		a.log(modellogin.Subject + ": the answer could not be sent")
		return
	}
	a.log(msg.Subject + ": " + outcome)
}

// Serve holds one broker connection that reconnects for good and answers on it until stop closes. With no broker login on this
// PC it looks again every minute. Every Monitor subscribes without a queue group, so each gets every request and the first
// answer wins: a token is answered at once, so a Monitor with none (which waits) never takes the place of one that has it.
func (a *Answerer) Serve(stop <-chan struct{}, login func() (broker.Login, error)) {
	for {
		if b, err := login(); err == nil {
			if nc, closed := a.hold(b, stop); nc != nil {
				select {
				case <-stop:
					nc.Close()
					return
				case <-closed: // out of reach for good: read the login again, it may have been replaced
				}
				continue
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(retryLogin):
		}
	}
}

func (a *Answerer) hold(b broker.Login, stop <-chan struct{}) (*nats.Conn, <-chan struct{}) {
	wait, tries := a.ReconnectWait, a.ReconnectTries
	if wait == 0 {
		wait = reconnectWait
	}
	if tries == 0 {
		tries = reconnectTries
	}
	closed := make(chan struct{})
	nc, err := nats.Connect(b.URL, nats.UserInfo(b.User, b.Password), nats.Name("factory-monitor-models"),
		nats.RetryOnFailedConnect(true), nats.MaxReconnects(tries), nats.ReconnectWait(wait),
		nats.ClosedHandler(func(_ *nats.Conn) { close(closed) }),
		nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) { a.log("the broker said: " + err.Error()) }),
		nats.DisconnectErrHandler(func(_ *nats.Conn, _ error) { a.log(modellogin.Subject + ": the broker is out of reach, trying again") }),
		nats.ReconnectHandler(func(_ *nats.Conn) { a.log(modellogin.Subject + ": the broker is back") }))
	if err != nil {
		return nil, nil
	}
	if _, err := nc.Subscribe(modellogin.Subject, func(msg *nats.Msg) { go a.handle(msg, stop) }); err != nil {
		nc.Close()
		return nil, nil
	}
	return nc, closed
}

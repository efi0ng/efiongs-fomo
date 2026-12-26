// Package modellogin is how `review` gets the owner's ChatGPT subscription for a model pass: it asks the owner's Monitor
// for the login over the broker, proves the token with one tiny OpenAI answer before anything is rented, and chooses the
// route of a run (the subscription, or the paid key when the subscription is unavailable and the owner's switch is on).
// No value in this package's errors or notes is a token.
package modellogin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nats-io/nats.go"
)

// Subject is the broker service the Monitor answers on: the MONITOR account exports it only to the accounts of the pool's
// agent logins, AGENT and each product box's (`internal/brokerconf`).
const Subject = "models.login"

// ProtocolVersion is the `v` of a request and an answer.
const ProtocolVersion = 1

// Request is what `review` sends: nothing but the version. The answer's token is for the account that asked.
type Request struct {
	V int `json:"v"`
}

// Answer is the Monitor's: the ChatGPT access token it holds (none, with the reason, when it holds no working one) and
// the value of its paid-key switch. The token is a one-hour token; Reason is the Monitor's own words, never a token.
type Answer struct {
	V          int    `json:"v"`
	Token      string `json:"token,omitempty"`
	Reason     string `json:"reason,omitempty"`
	UsePaidKey bool   `json:"use_paid_key"`
}

// AskNATS asks the Monitor on the broker connection nc.
func AskNATS(nc *nats.Conn) func(ctx context.Context) (Answer, error) {
	return func(ctx context.Context) (Answer, error) {
		data, err := json.Marshal(Request{V: ProtocolVersion})
		if err != nil {
			return Answer{}, err
		}
		msg, err := nc.RequestWithContext(ctx, Subject, data)
		if err != nil {
			return Answer{}, fmt.Errorf("nothing answered %s: %w", Subject, err)
		}
		var a Answer
		if err := json.Unmarshal(msg.Data, &a); err != nil || a.V != ProtocolVersion {
			return Answer{}, fmt.Errorf("the answer to %s is not a version %d answer", Subject, ProtocolVersion)
		}
		return a, nil
	}
}

package jobtoken

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

// ConnectLimit is the longest Send waits for the broker to take its connection.
const ConnectLimit = 60 * time.Second

// ReplyLimit is the longest Send waits for the broker's reply once connected (the connection's own wait is not counted).
const ReplyLimit = 120 * time.Second

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// ValidID is the only form of job id: it ends up in subjects and in a folder name, so no `.`, `*`, `>` or `/`.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Claims are what a job token says. Folder ends in "/" and is empty for a token that only reports.
type Claims struct {
	Job    string `json:"job"`
	Kind   string `json:"kind"`
	Folder string `json:"folder"`
	Exp    int64  `json:"exp"` // unix seconds
}

// Unverified reads the claims of a token without checking its signature: the broker does that, and a forged token gets
// no connection.
func Unverified(token string) (Claims, error) {
	var c Claims
	head, _, _ := strings.Cut(token, ".")
	raw, err := base64.RawURLEncoding.DecodeString(head)
	if err != nil || json.Unmarshal(raw, &c) != nil || !ValidID(c.Job) {
		return Claims{}, errors.New("the job file's token cannot be read")
	}
	return c, nil
}

// Refused is the broker's own no to a message: a retry changes nothing. Its text holds the broker's words, so a caller
// that shows the error to a user shows a fixed line instead.
type Refused struct{ Why string }

func (e Refused) Error() string { return e.Why }

// Send sends one message (a progress entry or a report) as cistore.job.<id>.<what> on a connection of its own to the
// broker the token file names, with no tailnet join. It ends with ctx. The token is never printed, and no error holds
// it.
func Send(ctx context.Context, tokenFile, what string, msg []byte) error {
	raw, err := os.ReadFile(tokenFile)
	var f File
	if err != nil || json.Unmarshal(raw, &f) != nil || f.Token == "" || f.Broker == "" {
		return errors.New("the token file cannot be used")
	}
	c, err := Unverified(f.Token)
	if err != nil {
		return err
	}
	connect := ConnectLimit
	if deadline, ok := ctx.Deadline(); ok {
		connect = min(connect, time.Until(deadline))
	}
	if connect <= 0 || ctx.Err() != nil {
		return errors.New("the broker did not answer the " + what + " request in time")
	}
	nc, err := nats.Connect(f.Broker, nats.Token(f.Token), nats.CustomInboxPrefix("_INBOX_"+c.Job), nats.Name("cistore-job"), nats.Timeout(connect))
	if err != nil {
		return errors.New("the broker refused or did not answer the connection")
	}
	defer nc.Close()
	ctx, cancel := context.WithTimeout(ctx, ReplyLimit)
	defer cancel()
	answer, err := nc.RequestWithContext(ctx, "cistore.job."+c.Job+"."+what, msg)
	if err != nil {
		return errors.New("the broker did not answer the " + what + " request in time")
	}
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(answer.Data, &r) != nil {
		return errors.New("the broker's answer is not usable")
	}
	if !r.OK {
		return Refused{"refused: " + r.Error}
	}
	return nil
}

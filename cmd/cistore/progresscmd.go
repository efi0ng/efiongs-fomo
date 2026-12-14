package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/nats-io/nats.go"
)

// exitRefused is the exit status of `progress` or `report` when the message was refused for good (not an entry or a
// report, or the broker's side said no), as against 1: not delivered, try again.
const exitRefused = 3

// refusedError is a refusal that a retry cannot change.
type refusedError struct{ why string }

func (e refusedError) Error() string { return e.why }

// progress sends one entry, a spool file, through the job's session (client mode) or, with --token-file, over a direct
// connection to the broker with that token: where the session socket cannot be used (its caller check is Linux's only).
// The file is read and checked here, so a refusal costs no session start and no connection.
func (a *app) progress(args []string) error {
	fs, _ := newFlags("progress")
	tokenFile := fs.String("token-file", "", "")
	pos, err := parse(fs, args, 1, 0)
	if err != nil {
		return err
	}
	job := a.jobFileOf()
	if job == "" && *tokenFile == "" {
		return usageErr("progress: needs a job's session (CISTORE_JOB_FILE names the job file) or --token-file")
	}
	data, err := readEntry(pos[0])
	if err != nil {
		return err
	}
	if *tokenFile != "" {
		err = sendDirect(*tokenFile, "progress", data)
	} else {
		err = a.callSession(job, sessionRequest{Op: "progress", Entry: data})
	}
	if err != nil {
		var refused refusedError
		if errors.As(err, &refused) {
			return refusedError{"progress: " + err.Error()}
		}
		return errors.New("progress: " + err.Error())
	}
	return nil
}

// readEntry is the file's content, when it is an entry the relay could take.
func readEntry(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("progress: cannot read " + path)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, progressMsgMax+1))
	if err != nil {
		return nil, errors.New("progress: cannot read " + path)
	}
	if _, why := checkProgress(data); why != "" {
		return nil, refusedError{"progress: " + why}
	}
	return data, nil
}

// sendDirect sends one message (a progress entry or a report) as cistore.job.<id>.<what> on a connection of its own to
// the broker the token file names, with no tailnet join. The token is never printed.
func sendDirect(tokenFile, what string, msg []byte) error {
	raw, err := os.ReadFile(tokenFile)
	var jf jobFile
	if err != nil || json.Unmarshal(raw, &jf) != nil || jf.Token == "" || jf.Broker == "" {
		return errors.New("the token file cannot be used")
	}
	job, _, _, err := jobOf(jf.Token)
	if err != nil {
		return err
	}
	nc, err := nats.Connect(jf.Broker, nats.Token(jf.Token), nats.CustomInboxPrefix("_INBOX_"+job), nats.Name("cistore-job"), nats.Timeout(connectLimit))
	if err != nil {
		return errors.New("the broker refused or did not answer the connection")
	}
	defer nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), callLimit)
	defer cancel()
	s := &session{job: job, nc: nc}
	_, err = s.brokerCall(ctx, what, json.RawMessage(msg))
	return err
}

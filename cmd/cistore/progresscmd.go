package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/progresslog"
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
	data, err := io.ReadAll(io.LimitReader(f, progresslog.MsgMax+1))
	if err != nil {
		return nil, errors.New("progress: cannot read " + path)
	}
	if _, why := progresslog.Check(data); why != "" {
		return nil, refusedError{"progress: " + why}
	}
	return data, nil
}

// sendDirect sends one message (a progress entry or a report) straight to the broker the token file names (see
// jobtoken.Send); a refusal keeps its kind, so the caller can tell it from a message that did not get through.
func sendDirect(tokenFile, what string, msg []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), jobtoken.ConnectLimit+callLimit)
	defer cancel()
	err := jobtoken.Send(ctx, tokenFile, what, msg)
	var refused jobtoken.Refused
	if errors.As(err, &refused) {
		return refusedError{refused.Why}
	}
	return err
}

package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// NotePath is where the note on the last request is kept, below the project's place in the log store: the Services
// Monitor reads it, whichever machine's daemon served the request.
const NotePath = "releases/last-request.json"

// Putter keeps text in the log store.
type Putter interface {
	Put(ctx context.Context, key, text string) error
}

// Outcome is what became of a request: the tag when it released, and the words.
type Outcome struct {
	Tag, Message string
}

type note struct {
	At      string `json:"at"`
	Message string `json:"message"`
	Tag     string `json:"tag,omitempty"`
	Request string `json:"request,omitempty"`
}

// isoformat is the time as the monitor reads it: a UTC offset, and microseconds only when there are some.
func isoformat(t time.Time) string {
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02T15:04:05-07:00")
	}
	return t.Format("2006-01-02T15:04:05.000000-07:00")
}

// noteText is the note for the outcome of the request for commit, served at now; commit lets a retry of the request's
// deletion tell it was served.
func noteText(now time.Time, o Outcome, commit string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(note{At: isoformat(now), Message: o.Message, Tag: o.Tag, Request: commit})
	return strings.TrimSpace(buf.String())
}

// requestCommit is the commit GitHub's request tag points at, "" when no request waits. It fetches the tag.
func (r Releaser) requestCommit(ctx context.Context) (string, error) {
	return TagCommit(ctx, r.Git, r.Work, RequestTag)
}

// TagCommit is the commit the tag on origin points at, "" when origin has none. It fetches the tag into the clone.
func TagCommit(ctx context.Context, git landing.Git, work, tag string) (string, error) {
	ref := "refs/tags/" + tag
	run := func(args ...string) (string, error) {
		code, text := git(ctx, work, args...)
		if code != 0 {
			return "", fmt.Errorf("git %s failed: %s", args[0], text)
		}
		return text, nil
	}
	listing, err := run("ls-remote", "origin", ref)
	if err != nil {
		return "", err
	}
	if _, ok := refs(listing)[ref]; !ok {
		return "", nil
	}
	if _, err := run("fetch", "-q", "origin", "+"+ref+":"+ref); err != nil {
		return "", err
	}
	return run("rev-parse", ref+"^{commit}")
}

func (r Releaser) serve(ctx context.Context, line Line, commit string) (Outcome, error) {
	if err := r.fetchTarget(ctx, false); err != nil { // the request stays: GitHub could not be asked
		return Outcome{}, notKnown{err}
	}
	on, err := landing.IsAncestor(ctx, r.Git, r.Work, commit, "origin/"+r.Target)
	if err != nil { // the request stays: nothing is known of the commit
		return Outcome{}, notKnown{err}
	}
	if !on {
		return Outcome{Message: fmt.Sprintf("The commit asked for is not on %s, so nothing was released.", r.Target)}, nil
	}
	made, err := r.release(ctx, line, commit)
	if err != nil || made == nil {
		if err == nil {
			return Outcome{Message: "No changes were waiting in the commit asked for, so nothing was released."}, nil
		}
		return Outcome{}, err
	}
	return Outcome{Tag: made.Tag, Message: "Released " + made.Tag + "."}, nil
}

// ServeRequest answers the owner's request for a release, if one waits on GitHub: it releases exactly the commit its
// tag points at (whatever landed since stays for the next release), writes what became of it to the log store for the
// monitor, and only then deletes the tag, so the monitor, which looks for the note when it sees the request gone, finds
// it. It returns the line to say ("" when no request waits) and whether a release was made. A request that could not be
// read stays on GitHub and is tried again; one that could not be released is deleted with the reason recorded, and
// the owner asks again. The tag is deleted after the release's push and the note, not with them: a failure between
// them leaves a request that is found served (by GitHub's tags) and deleted the next time.
func (r Releaser) ServeRequest(ctx context.Context) (string, bool, error) {
	line, ok := RequestLine(r.Lines)
	if !ok {
		return "", false, nil
	}
	if _, err := os.Stat(filepath.Join(r.Work, ".git")); err != nil {
		return "", false, fmt.Errorf("the daemon's clone %s is not made yet; the box's provisioning makes it (a landing does when it was not)", r.Work)
	}
	commit, err := r.requestCommit(ctx)
	if err != nil {
		return "", false, fmt.Errorf("%s release request: %v", line.Name, err)
	}
	if commit == "" {
		return "", false, nil
	}
	fail := func(err error) (string, bool, error) {
		return "", false, fmt.Errorf("%s release request: %v", line.Name, err)
	}
	tag, err := r.releasedIn(ctx, line, commit, false)
	if err != nil {
		return fail(err)
	}
	var outcome Outcome
	if tag != "" { // served already: never again, and its note stays as it is
		outcome = Outcome{Tag: tag, Message: "Released " + tag + "."}
	} else {
		outcome, err = r.serve(ctx, line, commit)
		if errors.As(err, new(notKnown)) { // nothing is known: the request stays for the next try
			return fail(fmt.Errorf("%v; the request stays and is tried again", err))
		}
		if err != nil {
			outcome = Outcome{Message: fmt.Sprintf("No %s release was made: %v", line.Name, err)}
		}
		// before the tag goes: the monitor reads the note when it sees the request gone
		if err := r.writeNote(ctx, outcome, commit); err != nil {
			r.say(fmt.Sprintf("the note on the request could not be written to the log store: %v", err))
		}
	}
	ref := "refs/tags/" + RequestTag
	r.Git(ctx, r.Work, "tag", "-d", RequestTag)
	if out, err := r.Push.PushRefs(ctx, r.Work, false, githubapp.RefPush{Dst: ref}); err != nil {
		if out == "" {
			out = err.Error()
		}
		return fail(fmt.Errorf("the request could not be deleted from GitHub: %s", out))
	}
	return fmt.Sprintf("%s release request: %s", line.Name, outcome.Message), outcome.Tag != "", nil
}

func (r Releaser) writeNote(ctx context.Context, o Outcome, commit string) error {
	if r.Store == nil {
		return fmt.Errorf("the daemon file has no [logstore]")
	}
	return r.Store.Put(ctx, path.Join(r.Prefix, NotePath), noteText(r.Now(), o, commit))
}

func (r Releaser) say(text string) {
	if r.Say != nil {
		r.Say(text)
	}
}

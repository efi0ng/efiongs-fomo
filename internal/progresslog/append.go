package progresslog

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Request is one note to write.
type Request struct {
	Step, Role, Plan, Checkout, Model, Text string
}

// Result is what a write did.
type Result struct {
	Key      string
	Redacted int
	Relay    *Outcome // set when the write went through a relay's spool
	// RefusedForGood is whether the relay refused this very note: it is in the spool's refused/ folder, not in the log.
	RefusedForGood bool
}

// Writer writes notes. Everything it needs from the machine is a field, so a test gives its own.
type Writer struct {
	Sink    Sink
	Relay   *Relay // sent from after the write, when the sink is its spool
	Scanner Scanner
	Getenv  func(string) string
	Procs   ProcTable
	Pid     int
	Git     func(dir string, args ...string) string // git's trimmed output, "" when it fails
	NowMS   func() int64
	Rand    func() string // six hex digits
}

const tries = 3

// Append writes one note: the header the writer stamps, then the text, scanned as a whole (the header holds caller-given
// values too). A Refused is a note that was not written.
func (w Writer) Append(ctx context.Context, r Request) (Result, error) {
	for name, v := range map[string]string{"step": r.Step, "role": r.Role} {
		if !wordPattern.MatchString(v) {
			return Result{}, Refused{fmt.Sprintf("the %s is not letters, digits and '-' (at most %d)", name, WordMax)}
		}
	}
	if strings.TrimSpace(r.Text) == "" || !utf8.ValidString(r.Text) {
		return Result{}, Refused{"the entry is empty or not UTF-8"}
	}
	slug, head, err := w.planAndHead(r)
	if err != nil {
		return Result{}, err
	}
	session, harness := Identify(w.Getenv, w.Procs, w.Pid)
	model := Model(w.Getenv, r.Model)
	body := strings.TrimRight(r.Text, "\n") + "\n"
	for range tries {
		now := w.NowMS()
		key := EntryKey(slug, now, r.Step, r.Role, w.Rand())
		text, found, err := w.Scanner.Scan(ctx, Header(now, r.Step, r.Role, session, harness, model, head)+body)
		if err != nil {
			return Result{}, err
		}
		if len(text) > TextMax {
			return Result{}, Refused{fmt.Sprintf("the entry is over %d KB with its header: write less, or split it", TextMax/1024)}
		}
		put, err := w.Sink.PutNew(ctx, key, text)
		if err != nil {
			return Result{}, err
		}
		if put {
			return w.finish(ctx, key, found), nil
		}
	}
	return Result{}, Refused{"no free entry name after several tries: nothing was written"}
}

func (w Writer) finish(ctx context.Context, key string, found int) Result {
	res := Result{Key: key, Redacted: found}
	if w.Relay != nil {
		out := w.Relay.Send(ctx)
		res.Relay = &out
		name := fileName(key)
		for _, n := range out.RefusedNames {
			res.RefusedForGood = res.RefusedForGood || n == name
		}
	}
	return res
}

// planAndHead is the slug (--plan, else the checkout's branch wip/<slug>) and its head's 12-character short commit.
func (w Writer) planAndHead(r Request) (slug, head string, err error) {
	slug = r.Plan
	if slug == "" {
		branch := w.Git(r.Checkout, "branch", "--show-current")
		if !strings.HasPrefix(branch, "wip/") {
			return "", "", Refused{r.Checkout + " is not on a wip/<plan> branch: give --plan"}
		}
		slug = strings.TrimPrefix(branch, "wip/")
	}
	if !ValidSlug(slug) {
		return "", "", Refused{fmt.Sprintf("'%s' is not a plan name (lower case letters, digits and '-')", slug)}
	}
	if head = w.Git(r.Checkout, "rev-parse", "--short=12", "HEAD"); head == "" {
		head = Unknown
	}
	return slug, head, nil
}

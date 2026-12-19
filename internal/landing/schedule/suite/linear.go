package suite

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// backlog is the status a red run's issue is filed in: Linear's own name for the state of an issue not yet planned.
const backlog = "Backlog"

// LinearTracker is Tracker over the Linear client. The client has no context of its own: a call that outlives the
// context is let go (the client's own timeout ends it), so a slow Linear never holds a pass.
type LinearTracker struct {
	Client   *linear.Client
	Team     string
	Labels   []string // may be none
	Priority string
}

var _ Tracker = LinearTracker{}

func within[T any](ctx context.Context, call func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	got := make(chan answer, 1)
	go func() { v, err := call(); got <- answer{v, err} }()
	select {
	case a := <-got:
		return a.v, a.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func str(o *linear.Object, key string) string {
	s, _ := o.Get(key).(string)
	return s
}

func object(v any) *linear.Object { o, _ := v.(*linear.Object); return o }

func (l LinearTracker) Open(ctx context.Context) ([]Issue, error) {
	listed, err := within(ctx, func() ([]any, error) {
		return l.Client.List(linear.ListOptions{Team: l.Team, OpenOnly: true, AllPages: true, Full: true}, nil)
	})
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, item := range listed {
		o := object(item)
		if o == nil {
			continue
		}
		text := []string{str(o, "title"), str(o, "description")}
		if comments := object(o.Get("comments")); comments != nil {
			nodes, _ := comments.Get("nodes").([]any)
			for _, c := range nodes {
				if c := object(c); c != nil {
					text = append(text, str(c, "body"))
				}
			}
		}
		issues = append(issues, Issue{Identifier: str(o, "identifier"), Title: str(o, "title"), Text: strings.Join(text, "\n")})
	}
	return issues, nil
}

func (l LinearTracker) Create(ctx context.Context, title, text string) (string, error) {
	made, err := within(ctx, func() (*linear.Result, error) {
		return l.Client.Create(linear.CreateOptions{Team: l.Team, Title: title, Description: &text, Labels: l.Labels, Status: backlog, Priority: l.Priority}, nil)
	})
	if err != nil {
		return "", err
	}
	if id := str(object(made.Data), "identifier"); id != "" {
		return id, nil
	}
	return "", fmt.Errorf("the tracker's reply named no issue")
}

func (l LinearTracker) Comment(ctx context.Context, identifier, text string) error {
	_, err := within(ctx, func() (*linear.Result, error) { return l.Client.Comment(identifier, &text, nil) })
	return err
}

func (l LinearTracker) Relate(ctx context.Context, identifier, other string) error {
	_, err := within(ctx, func() (*linear.Result, error) { return l.Client.Relate(identifier, other, "related") })
	return err
}

// Unavailable is the Tracker of a daemon that cannot reach Linear (no login): every filing fails with the reason and is
// tried again from its record, so a login set up later files what waited.
type Unavailable struct{ Err error }

var _ Tracker = Unavailable{}

func (u Unavailable) Open(context.Context) ([]Issue, error)                  { return nil, u.Err }
func (u Unavailable) Create(context.Context, string, string) (string, error) { return "", u.Err }
func (u Unavailable) Comment(context.Context, string, string) error          { return u.Err }
func (u Unavailable) Relate(context.Context, string, string) error           { return u.Err }

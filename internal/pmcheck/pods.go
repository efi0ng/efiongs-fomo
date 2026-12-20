package pmcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// pods is first of the per-product parts, so it also says which products could not be read at all.
func (c *checker) pods(ctx context.Context) []Part {
	var parts []Part
	for _, p := range c.products {
		switch {
		case p.Err != "":
			parts = append(parts, fail(p.Dir, p.Err))
		case p.RepoErr != "":
			parts = append(parts, fail(p.Dir, p.RepoErr))
		}
	}
	var wg sync.WaitGroup
	found := make([]Part, len(c.products))
	for i, p := range c.products {
		if p.Err != "" || !p.HasDevPod {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i] = c.podList(ctx, p)
		}()
	}
	wg.Wait()
	for _, part := range found {
		if part.Heading != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

type podRow struct {
	Name     string  `json:"name"`
	Plan     string  `json:"plan"`
	AgeS     int64   `json:"age_s"`
	Cost     float64 `json:"cost"`
	State    string  `json:"state"`
	Unpushed *bool   `json:"unpushed"`
}

// podList is one product's dev pods. `dev-pod list` also makes Herdr forget the machines of pods that are gone: the
// one thing the check changes outside git's own records.
func (c *checker) podList(ctx context.Context, p Product) Part {
	heading := "pods " + p.Name()
	r := c.Run.Run(ctx, Call{Argv: []string{launcher(p.Dir), "dev-pod", "list", "--json"}, Dir: p.Dir, Timeout: devPodLimit})
	if why := r.reason("dev-pod list"); why != "" {
		return fail(heading, why)
	}
	var rows []podRow
	if err := json.Unmarshal([]byte(r.Stdout), &rows); err != nil {
		return fail(heading, "dev-pod list: the list is not JSON")
	}
	part := Part{Heading: heading}
	for _, row := range rows {
		state := row.State
		if state == "" {
			state = "can't tell"
		}
		line := fmt.Sprintf("%s %s %s $%.2f %s", row.Name, row.Plan, age(row.AgeS), row.Cost, state)
		switch {
		case row.Unpushed == nil:
			line += " unpushed can't tell"
		case *row.Unpushed:
			line += " unpushed"
		}
		part.Lines = append(part.Lines, line)
	}
	return part
}

// age is a pod's age as 45m or 2h30m.
func age(seconds int64) string {
	d := (time.Duration(seconds) * time.Second).Round(time.Minute)
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

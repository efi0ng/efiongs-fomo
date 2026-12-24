package pmcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// commits is, for each product, the newest three commits of its default branch and the workflows whose newest
// finished run there failed.
func (c *checker) commits(ctx context.Context) []Part {
	products := c.readable()
	parts := make([]Part, len(products))
	var wg sync.WaitGroup
	for i, p := range products {
		wg.Add(1)
		go func() {
			defer wg.Done()
			parts[i] = c.branch(ctx, p)
		}()
	}
	wg.Wait()
	return parts
}

func (c *checker) branch(ctx context.Context, p Product) Part {
	if p.Base == "" {
		return fail(p.Name(), p.File+": [plan] base is missing")
	}
	part := Part{Heading: p.Name() + " " + p.Base}
	// A failed fetch leaves the old tip: it is shown, but never as if it were current.
	fetch := c.Run.Run(ctx, Call{Argv: []string{"git", "fetch", "-q", "origin"}, Dir: p.Dir, Timeout: gitLimit})
	if why := fetch.reason("git fetch"); why != "" {
		part.Lines = append(part.Lines, failed(why))
	}
	// The trailing -- makes an unknown branch one clear error line, not git's usage hint.
	log := c.Run.Run(ctx, Call{Argv: []string{"git", "log", "--oneline", "-3", "origin/" + p.Base, "--"}, Dir: p.Dir, Timeout: gitLimit})
	if why := log.reason("git log"); why != "" {
		part.Lines = append(part.Lines, failed(why))
	} else {
		for _, l := range strings.Split(strings.TrimSpace(log.Stdout), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				part.Lines = append(part.Lines, l)
			}
		}
	}
	if p.Repo == "" {
		return part // its own failure is already said
	}
	return Part{Heading: part.Heading, Lines: append(part.Lines, c.failedWorkflows(ctx, p)...)}
}

// runWindow is how many of the newest runs on the branch are read: the branch gets 12 to 28 runs a day, so a daily
// workflow's red run stays among them for days, not hours.
const runWindow = "100"

type workflowRun struct {
	WorkflowName string `json:"workflowName"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HeadSha      string `json:"headSha"`
}

// failedWorkflows is a line for each workflow whose newest finished run on the branch did not succeed. A skipped or
// cancelled run does not count, so the run before it is the newest that does. The runs come newest first, and each workflow is
// told by its own name, so a green run of one never hides a failed run of another (a daily full run among them).
func (c *checker) failedWorkflows(ctx context.Context, p Product) []string {
	r := c.Run.Run(ctx, Call{Argv: []string{"gh", "run", "list", "--repo", p.Repo, "--branch", p.Base, "--limit", runWindow,
		"--json", "workflowName,status,conclusion,headSha"}, Dir: p.Dir, Timeout: ghLimit})
	if why := r.reason("gh run list"); why != "" {
		return []string{failed(why)}
	}
	var runs []workflowRun
	if err := json.Unmarshal([]byte(r.Stdout), &runs); err != nil {
		return []string{failed("gh run list: the list is not JSON")}
	}
	var lines []string
	seen := map[string]bool{}
	for _, run := range runs {
		if run.Status != "completed" || run.Conclusion == "skipped" || run.Conclusion == "cancelled" || seen[run.WorkflowName] {
			continue
		}
		seen[run.WorkflowName] = true
		if run.Conclusion != "success" {
			lines = append(lines, fmt.Sprintf("%s failed on %s", run.WorkflowName, short(run.HeadSha)))
		}
	}
	return lines
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

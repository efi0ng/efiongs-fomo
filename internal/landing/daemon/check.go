package daemon

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// EntryCheckFailed is the exit of a check of one [[caretaker]] entry that the entry itself failed, its login or its
// settings, with the daemon file sound: the daemon's update goes on past it.
const EntryCheckFailed = 3

// Checker is `landing daemon check`: it reads, and writes nothing to GitHub, git, the job service or the disk (Build
// must make a loop without creating anything).
type Checker struct {
	Build Builder
	Out   io.Writer
	// BuildCaretaker is Build for a [[caretaker]] entry.
	BuildCaretaker CaretakerBuilder
	// Notes are more lines for the end of the report, each a thing the owner should know before the daemons run, such
	// as the project that needs a daemon of its own because its release range picks another Factory release. Nil says none.
	Notes func(files []File) []string
	// Only is one project (owner/name): the check is of it alone, with no notes; the daemon's update asks
	// the new program this for each project that runs now. The refusals of the file still apply.
	Only string
	// Siblings are the other daemon files of the folder the checked file is in: with Only, the file's refusals are those
	// that touch it, among them.
	Siblings []File
	// Desk says a daemon file's review desk: one line for each repository it answers, and whether each can be answered.
	// Nil, or a file with no [reviews], says nothing.
	Desk func(ctx context.Context, f File) (lines []string, ok bool)
}

// Check prints which daemon serves which project, each project's open pull requests and what would be done next. It
// gives 0 when every file is sound and every project could run, else 1; with Only naming an entry that could not,
// EntryCheckFailed.
func (c Checker) Check(ctx context.Context, files []File) int {
	code := 0
	if c.Only != "" {
		var refused []string
		for _, f := range files {
			refused = append(refused, RefusalsTouching(f, c.Siblings)...) // the file the daemon runs: a mistake in it stops the update too
		}
		if len(refused) > 0 {
			for _, line := range refused {
				fmt.Fprintf(c.Out, "refused: %s\n", line)
			}
			return 1
		}
		for _, f := range files {
			for _, e := range f.Host.Projects {
				if e.Repo == c.Only {
					if c.project(ctx, f, e) {
						return 0
					}
					return 1
				}
			}
			for _, e := range f.Host.Caretakers {
				if e.Repo == c.Only {
					if c.caretaker(ctx, f, e) {
						return 0
					}
					return EntryCheckFailed
				}
			}
		}
		fmt.Fprintf(c.Out, "no project %s in the daemon files\n", c.Only)
		return 1
	}
	for _, f := range files {
		if len(f.Host.Projects) > 0 {
			fmt.Fprintf(c.Out, "daemon %s (%s) serves %s\n", f.Name, f.Path, names(f.Host.Projects))
		}
		for _, e := range f.Host.Caretakers {
			fmt.Fprintf(c.Out, "daemon %s runs the map caretaker of %s\n", f.Name, e.Repo)
		}
	}
	for _, line := range Refusals(files) {
		fmt.Fprintf(c.Out, "refused: %s\n", line)
		code = 1
	}
	for _, f := range files {
		for _, e := range f.Host.Projects {
			if !c.project(ctx, f, e) {
				code = 1
			}
		}
		for _, e := range f.Host.Caretakers {
			if !c.caretaker(ctx, f, e) {
				code = 1
			}
		}
		if c.Desk != nil && f.Host.Reviews != nil {
			lines, ok := c.Desk(ctx, f)
			fmt.Fprintf(c.Out, "review desk (daemon %s): job kind %s\n", f.Name, f.Host.Reviews.Kind)
			for _, line := range lines {
				fmt.Fprintf(c.Out, "  %s\n", line)
			}
			if !ok {
				code = 1
			}
		}
	}
	if c.Notes != nil {
		for _, line := range c.Notes(files) {
			fmt.Fprintln(c.Out, "note: "+line)
		}
	}
	return code
}

func names(entries []Entry) string {
	repos := make([]string, len(entries))
	for i, e := range entries {
		repos[i] = e.Repo
	}
	return strings.Join(repos, ", ")
}

// places says whether the entry's job commands write the log store where the daemon reads it.
func (c Checker) places(f File, e Entry) bool {
	cfg, err := jobs.LoadConfig(f.Host.Service.Config)
	if err != nil { // the job service's file may be on another box: the places are then not compared
		fmt.Fprintf(c.Out, "  note: the job service's file cannot be read, so its commands' log-store places are not compared: %v\n", err)
	} else if refused := PlaceRefusals(cfg, e); len(refused) > 0 {
		for _, line := range refused {
			fmt.Fprintf(c.Out, "  refused: %s\n", line)
		}
		return false
	}
	return true
}

func (c Checker) caretaker(ctx context.Context, f File, e CaretakerEntry) bool {
	fmt.Fprintf(c.Out, "%s (daemon %s, the map caretaker only)\n", e.Repo, f.Name)
	if !c.places(f, e.Entry()) {
		return false
	}
	w, err := c.BuildCaretaker(ctx, f.Host, e)
	if err == nil && w.Verify != nil {
		err = w.Verify(ctx)
	}
	var open []githubapp.Pull
	if err == nil {
		open, err = w.Loop.Open(ctx)
	}
	if err != nil {
		fmt.Fprintf(c.Out, "  check failed: %v\n", err)
		return false
	}
	fmt.Fprintf(c.Out, "  open caretaker pull requests: %d\n", len(open))
	for _, pr := range open {
		fmt.Fprintf(c.Out, "    #%d %s\n", pr.Number, pr.Head.Ref)
	}
	for _, note := range w.Notes {
		fmt.Fprintf(c.Out, "  note: %s\n", note)
	}
	if w.Schedules != nil {
		for _, line := range w.Schedules(ctx) {
			fmt.Fprintf(c.Out, "  %s\n", line)
		}
	}
	return true
}

func (c Checker) project(ctx context.Context, f File, e Entry) bool {
	fmt.Fprintf(c.Out, "%s (daemon %s)\n", e.Repo, f.Name)
	if !c.places(f, e) {
		return false
	}
	w, err := c.Build(ctx, f.Host, e)
	if err == nil && w.Verify != nil {
		err = w.Verify(ctx)
	}
	var open []string
	var next string
	if err == nil {
		open, next, err = w.Loop.Preview(ctx)
	}
	if err != nil {
		fmt.Fprintf(c.Out, "  check failed: %v\n", err)
		return false
	}
	fmt.Fprintf(c.Out, "  open pull requests: %d\n", len(open))
	for _, line := range open {
		fmt.Fprintf(c.Out, "    %s\n", line)
	}
	fmt.Fprintf(c.Out, "  next: %s\n", next)
	for _, note := range w.Notes {
		fmt.Fprintf(c.Out, "  note: %s\n", note)
	}
	if w.Schedules != nil {
		for _, line := range w.Schedules(ctx) {
			fmt.Fprintf(c.Out, "  %s\n", line)
		}
	}
	return true
}

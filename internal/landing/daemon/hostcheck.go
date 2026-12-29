package daemon

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Refusals are the mistakes across daemon files, one line each, in a stable order: a project listed twice (in one
// file or two), and two places that share a folder, a job kind (a test's or a schedule's) or a place in the log store. A daemon's own
// folder counts as a folder. An empty answer means the files can run side by side.
func Refusals(files []File) []string {
	repos, folders, kinds, prefixes := newTally("project"), newTally("folder"), newTally("job kind"), newTally("log store place")
	desks := newTally("review repository")
	for _, f := range files {
		folders.add(filepath.Clean(f.Host.Dir), f.Name+" (its folder)")
		if r := f.Host.Reviews; r != nil {
			who := f.Name + ": reviews"
			folders.add(filepath.Clean(r.Dir), who)
			kinds.add(r.Kind, who)
			for _, repo := range r.Repos {
				desks.add(strings.ToLower(repo.Name), f.Name) // two desks would answer a request twice
			}
		}
		for _, p := range f.Host.Projects {
			who := f.Name + ": " + p.Repo
			repos.add(strings.ToLower(p.Repo), f.Name)
			for _, dir := range []string{p.Checkout, p.Dir, p.Work} {
				folders.add(filepath.Clean(dir), who)
			}
			kinds.add(p.JobKind, who)
			for _, sc := range p.Schedule {
				kinds.add(sc.Kind, who) // a scheduled job's id is its kind and the day: two projects with one kind would share a job
			}
			prefixes.add(path.Clean(p.LogPrefix), who) // the keys it makes: "store/./one" and "store/one" are one place
		}
		for _, c := range f.Host.Caretakers {
			who := f.Name + ": " + c.Repo
			repos.add(strings.ToLower(c.Repo), f.Name)
			for _, dir := range []string{c.Checkout, c.Dir, c.Work} {
				folders.add(filepath.Clean(dir), who)
			}
			kinds.add(c.Kind, who)
			prefixes.add(path.Clean(c.LogPrefix), who)
		}
	}
	var out []string
	for _, t := range []*tally{repos, folders, kinds, prefixes, desks} {
		out = append(out, t.refusals()...)
	}
	return out
}

// tally groups who uses each value of one sort.
type tally struct {
	what string
	uses map[string][]string
}

func newTally(what string) *tally { return &tally{what: what, uses: map[string][]string{}} }

func (t *tally) add(value, who string) { t.uses[value] = append(t.uses[value], who) }

func (t *tally) refusals() []string {
	var out []string
	for value, who := range t.uses {
		if len(who) < 2 {
			continue
		}
		if t.what == "project" {
			out = append(out, fmt.Sprintf("project %s is listed twice (in %s)", value, strings.Join(who, " and ")))
		} else {
			out = append(out, fmt.Sprintf("%s %s is shared by %s", t.what, value, strings.Join(who, " and ")))
		}
	}
	slices.Sort(out)
	return out
}

// SiblingsOf are the other daemon files in the folder of own: what the host's refusals compare it with. A sibling that
// does not load (broken or half edited) is left out and named, with its error, in skipped: it stops no other daemon.
func SiblingsOf(own File) (others []File, skipped []string) {
	names, _ := filepath.Glob(filepath.Join(filepath.Dir(own.Path), "*.toml")) // the pattern is fixed: no error
	slices.Sort(names)
	ownInfo, ownErr := os.Stat(own.Path)
	for _, name := range names {
		info, err := os.Stat(name)
		if err != nil || !info.Mode().IsRegular() || (ownErr == nil && os.SameFile(ownInfo, info)) {
			continue
		}
		f, err := LoadFile(name)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("daemon file %s is left out of the comparison: %v", name, err))
			continue
		}
		others = append(others, f)
	}
	return others, skipped
}

// RefusalsTouching are the refusals of the files together that own is part of: a project, folder (a daemon's own
// included), job kind or log-store place it shares with another file. What the others share between themselves is theirs.
func RefusalsTouching(own File, others []File) []string {
	theirs := map[string]bool{}
	for _, line := range Refusals(others) {
		theirs[line] = true
	}
	var mine []string
	together := append(slices.Clone(others), own)
	slices.SortStableFunc(together, func(a, b File) int { return strings.Compare(a.Name, b.Name) }) // the order `check` says them in
	for _, line := range Refusals(together) {
		if !theirs[line] {
			mine = append(mine, line)
		}
	}
	return mine
}

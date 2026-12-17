package quality

import (
	"bytes"
	"os/exec"
	"sort"
	"strings"
)

// Landed is one plan landed on the target: a merge the settings' merge titles name, with the branch's diff.
type Landed struct {
	Slug       string
	RunID      string // empty: the title names none and no run joined
	Date       string // the merge's commit date (YYYY-MM-DD)
	SHA        string
	BranchHead string // the merge's second parent
	Diff       Diff
}

const header = "--format=%x01%H %P%x01%cs%x01%s"

// gitStdin is Git with stdin; the revisions of a long list do not fit a command line.
func gitStdin(root, stdin string, args ...string) (string, bool) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if cmd.Run() != nil {
		return "", false
	}
	return stdout.String(), true
}

type section struct{ commits, date, rest string }

// sections are the commits of a header-formatted log; rest is the subject line and what follows.
func sections(text string) []section {
	parts := strings.Split(text, "\x01")
	var out []section
	for i := 1; i+2 < len(parts); i += 3 {
		out = append(out, section{parts[i], parts[i+1], parts[i+2]})
	}
	return out
}

// MatchTitle gives the plan and the optional run id a merge's whole title names, by the first merge title that fits.
func (s *Settings) MatchTitle(title string) (slug, run string, ok bool) {
	for _, re := range s.MergeTitles {
		m := re.FindStringSubmatch(title)
		if m == nil {
			continue
		}
		for i, name := range re.SubexpNames() {
			switch name {
			case "slug":
				slug = m[i]
			case "run":
				run = m[i]
			}
		}
		return slug, run, true
	}
	return "", "", false
}

// LandMerges are the merges on target's first-parent line that the settings' merge titles name, newest first and not
// dated after until (empty: all). Each diff is the merge against its first parent, the whole of the branch's change.
// Empty when git cannot read target.
func (s *Settings) LandMerges(root, target, until string) []Landed {
	listing, ok := Git(root, "log", "--first-parent", "--min-parents=2", "--no-renames", header, target)
	if !ok {
		return nil
	}
	var merges []Landed
	var shas []string
	for _, c := range sections(listing) {
		subject, _, _ := strings.Cut(c.rest, "\n")
		slug, run, matched := s.MatchTitle(subject)
		if !matched || (until != "" && c.date > until) {
			continue
		}
		fields := strings.Fields(c.commits)
		if len(fields) < 3 {
			continue
		}
		merges = append(merges, Landed{Slug: slug, RunID: run, Date: c.date, SHA: fields[0], BranchHead: fields[2]})
		shas = append(shas, fields[0])
	}
	if len(merges) == 0 {
		return nil
	}
	revs := strings.Join(shas, "\n") + "\n"
	log := []string{"log", "--stdin", "--no-walk=unsorted", "--diff-merges=first-parent", "--no-renames", header}
	numstats, ok1 := gitStdin(root, revs, append(log, "--numstat")...)
	patches, ok2 := gitStdin(root, revs, append(log, "-U0", "-p", "--", s.TestDir+"/")...)
	if !ok1 || !ok2 {
		return nil
	}
	numstatOf, patchOf := map[string]string{}, map[string]string{}
	for _, c := range sections(numstats) {
		_, stat, _ := strings.Cut(c.rest, "\n")
		numstatOf[strings.Fields(c.commits)[0]] = stat
	}
	for _, c := range sections(patches) {
		_, patch, _ := strings.Cut(c.rest, "\n")
		patchOf[strings.Fields(c.commits)[0]] = patch
	}
	for i := range merges {
		merges[i].Diff = s.PlanDiff(numstatOf[merges[i].SHA], patchOf[merges[i].SHA])
	}
	return merges
}

// JoinRuns fills a merge's run id from its second parent when the title names none: the newest passing run made for that
// branch head. A merge made by the run's own trial merge is never the key, so a run is attributed to the plan whose
// branch it tested and to no other. jobs are the job records; the landing runs' own results join them.
func JoinRuns(merges []Landed, runs []*Run, jobs []Job) []Landed {
	var all []Job
	for _, r := range runs {
		if !r.Soak() {
			all = append(all, JobOf(r.Result))
		}
	}
	records := SuccessfulByHead(append(all, jobs...))
	out := append([]Landed(nil), merges...)
	for i := range out {
		if out[i].RunID == "" {
			out[i].RunID = records[out[i].BranchHead]
		}
	}
	return out
}

// TouchedFiles gives, for each run's folder, the files its branch changed; nil for a run whose commits are unknown. A
// landed plan's files come from its merge; any other run's from git for the branch it ran (a soak has no head, so its
// commit).
func TouchedFiles(root string, runs []*Run, merges []Landed) map[string]map[string]bool {
	byRun := map[string]map[string]bool{}
	for _, m := range merges {
		if m.RunID != "" {
			byRun[m.RunID] = m.Diff.Touched()
		}
	}
	type span struct{ base, head string }
	cache := map[span]map[string]bool{}
	touched := map[string]map[string]bool{}
	for _, run := range runs {
		if files, ok := byRun[run.ID]; ok && !run.Soak() {
			touched[run.Folder] = files
			continue
		}
		base, _ := run.Result.Get("base").(string)
		head, _ := run.Result.Get("branch_head").(string)
		if head == "" {
			head, _ = run.Result.Get("commit").(string)
		}
		if base == "" || head == "" {
			touched[run.Folder] = nil
			continue
		}
		key := span{base, head}
		if _, seen := cache[key]; !seen {
			cache[key] = ChangedFiles(root, base, head)
		}
		touched[run.Folder] = cache[key]
	}
	return touched
}

// MasterTests is, for each day in ends, the test definitions on target counted at the newest first-parent commit whose
// commit date is not after that day or until; a day before the first commit has none. Empty when git cannot read target.
func (s *Settings) MasterTests(root, target, until string, ends []string) map[string]int {
	log, _ := Git(root, "log", "--first-parent", "--format=%H %cs", target)
	type commit struct{ sha, day string }
	var commits []commit
	for _, line := range strings.Split(log, "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			commits = append(commits, commit{f[0], f[1]})
		}
	}
	sort.Strings(ends)
	counted, found := map[string]int{}, map[string]int{}
	for _, end := range ends {
		i := 0
		for ; i < len(commits); i++ {
			if commits[i].day <= end && (until == "" || commits[i].day <= until) {
				break
			}
		}
		if i == len(commits) {
			continue
		}
		sha := commits[i].sha
		if _, seen := counted[sha]; !seen {
			text := s.grepTestLines(root, sha)
			n := 0
			for _, line := range strings.Split(text, "\n") {
				if s.testLine.MatchString(line) {
					n++
				}
			}
			counted[sha] = n
		}
		found[end] = counted[sha]
	}
	return found
}

// grepTestLines are the lines of the test folder at sha that may define a test. git grep narrows them with the
// settings' pattern, which is Perl-style (the Factory's own, not POSIX); a git without Perl patterns, or a pattern it
// refuses, gets every line of the folder instead, and the settings' pattern then picks the definitions.
func (s *Settings) grepTestLines(root, sha string) string {
	base := []string{"grep", "-h", "--no-line-number", "--no-column", "--no-color"}
	if text, ok := Git(root, append(base, "-P", s.TestDefinition, sha, "--", s.TestDir+"/")...); ok {
		return text
	}
	text, _ := Git(root, append(base, "-e", "", sha, "--", s.TestDir+"/")...)
	return text
}

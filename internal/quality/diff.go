package quality

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// Git is the output of a git command in root; ok is false when it fails (a commit git lacks, say).
func Git(root string, args ...string) (out string, ok bool) {
	cmd := command.New("git", append([]string{"-C", root}, args...)...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if cmd.Run() != nil {
		return "", false
	}
	return stdout.String(), true
}

// FileChange is one file of a diff with its lines added and removed.
type FileChange struct {
	Path           string
	Added, Removed int
}

// Diff is what a branch changed.
type Diff struct {
	Files                    []FileChange
	TestsAdded, TestsRemoved int
	settings                 *Settings
}

// NetTests is the test definitions added minus removed.
func (d Diff) NetTests() int { return d.TestsAdded - d.TestsRemoved }

// TestLines is the lines changed in test files.
func (d Diff) TestLines() int { return d.sum(d.settings.IsTestFile) }

// CodeLines is the lines changed in code files.
func (d Diff) CodeLines() int { return d.sum(d.settings.IsCodeFile) }

func (d Diff) sum(match func(string) bool) int {
	n := 0
	for _, f := range d.Files {
		if match(f.Path) {
			n += f.Added + f.Removed
		}
	}
	return n
}

// TestsPerCodeLine is test lines over code lines rounded to 2 places, nil without code lines.
func (d Diff) TestsPerCodeLine() *float64 {
	if d.CodeLines() == 0 {
		return nil
	}
	v := pyRound(float64(d.TestLines())/float64(d.CodeLines()), 2)
	return &v
}

// Touched is the set of changed paths.
func (d Diff) Touched() map[string]bool {
	set := make(map[string]bool, len(d.Files))
	for _, f := range d.Files {
		set[f.Path] = true
	}
	return set
}

// ParseNumstat reads `git diff --numstat` text; a binary file counts 0.
func ParseNumstat(text string) []FileChange {
	var files []FileChange
	for _, line := range strings.Split(text, "\n") {
		added, rest, _ := strings.Cut(line, "\t")
		removed, path, _ := strings.Cut(rest, "\t")
		if path == "" {
			continue
		}
		a, aErr := strconv.Atoi(added)
		if aErr != nil && added != "-" {
			continue
		}
		r, _ := strconv.Atoi(removed)
		files = append(files, FileChange{Path: path, Added: max(a, 0), Removed: max(r, 0)})
	}
	return files
}

// PlanDiff is the diff from numstat text and the -U0 patch of the test folder: the test definitions added and removed are
// the patch's lines that begin one. Git cannot see a parametrized case.
func (s *Settings) PlanDiff(numstat, testPatch string) Diff {
	d := Diff{Files: ParseNumstat(numstat), settings: s}
	for _, line := range strings.Split(testPatch, "\n") {
		if s.patchLine.MatchString(line) {
			if line[0] == '+' {
				d.TestsAdded++
			} else {
				d.TestsRemoved++
			}
		}
	}
	return d
}

// BranchDiff is what head changed since it left base; ok is false when git cannot tell.
func (s *Settings) BranchDiff(root, base, head string) (Diff, bool) {
	numstat, ok := Git(root, "diff", "--no-renames", "--numstat", base+"..."+head)
	if !ok {
		return Diff{}, false
	}
	patch, ok := Git(root, "diff", "--no-renames", "-U0", base+"..."+head, "--", s.TestDir+"/")
	if !ok {
		return Diff{}, false
	}
	return s.PlanDiff(numstat, patch), true
}

// ChangedFiles is the files head changed since it left base; nil when git cannot tell (an empty set is non-nil).
func ChangedFiles(root, base, head string) map[string]bool {
	names, ok := Git(root, "diff", "--no-renames", "--name-only", base+"..."+head)
	if !ok {
		return nil
	}
	set := map[string]bool{}
	for _, name := range strings.Split(names, "\n") {
		if name != "" {
			set[name] = true
		}
	}
	return set
}

// pyRound is Python's round(x, digits): the nearest value to x's exact decimal expansion, ties to even.
func pyRound(x float64, digits int) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', digits, 64), 64)
	return v
}

// pyFloat is a float as Python's repr prints it, for output through the Python-compatible encoder.
func pyFloat(f float64) linear.Number {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return linear.Number(s)
}

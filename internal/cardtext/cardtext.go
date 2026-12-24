// Package cardtext reads a project's map cards as text, from disk or from a git ref, and parses what the Factory's
// tools quote from them: a card's invariants. map-check and the plan tools share it, so a card is parsed once.
package cardtext

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Dir is the folder of cards, relative to the repository root.
const Dir = "docs/map"

// notCards are files of Dir that are not cards. removed.md records what was taken out of the map.
var notCards = map[string]bool{"README.md": true, "removed.md": true}

// File is one card: its file name (e.g. "job-runner.md") and its text with newlines as LF.
type File struct {
	Name, Text string
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// IsCard is true for the name of a file in Dir that is a card.
func IsCard(name string) bool {
	return strings.HasSuffix(name, ".md") && !notCards[name]
}

// Read returns the cards of the repository at root, sorted by name: as they are on disk when ref is "", else as they are
// at ref (a commit, branch or tag). A folder or ref that has no map folder has no cards.
func Read(root, ref string) ([]File, error) {
	var names []string
	var read func(name string) (string, error)
	if ref == "" {
		entries, err := os.ReadDir(filepath.Join(root, Dir))
		if errors.Is(err, fs.ErrNotExist) {
			return []File{}, nil // no map folder, no cards: as at a ref
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() && IsCard(entry.Name()) {
				names = append(names, entry.Name())
			}
		}
		read = func(name string) (string, error) {
			data, err := os.ReadFile(filepath.Join(root, Dir, name))
			return string(data), err
		}
	} else {
		if _, err := git(root, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			return nil, fmt.Errorf("%s is not a commit of %s", ref, root)
		}
		listed, err := git(root, "ls-tree", "--name-only", "-z", ref, Dir+"/")
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(listed, "\x00") {
			if name := path.Base(entry); entry != "" && IsCard(name) {
				names = append(names, name)
			}
		}
		read = func(name string) (string, error) { return git(root, "show", ref+":"+Dir+"/"+name) }
	}
	sort.Strings(names)
	files := make([]File, 0, len(names))
	for _, name := range names {
		text, err := read(name)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Name: name, Text: lineBreaks.Replace(text)})
	}
	return files, nil
}

func git(root string, args ...string) (string, error) {
	out, err := command.New("git", append([]string{"-C", root}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return string(out), nil
}

var (
	invariantsRe = regexp.MustCompile(`^[*-] \*\*Invariants:\*\*`)
	bulletRe     = regexp.MustCompile(`^[ \t]+[*-] +(.*)$`)
	indentedRe   = regexp.MustCompile(`^[ \t]+(\S.*)$`)
	headingRe    = regexp.MustCompile(`^#{1,6} `)
)

// Item is one invariant: its text as Invariants gives it, and the lines of the card it sits on (First to Last, 0-based
// and inclusive, the bullet line and its wrapped continuations).
type Item struct {
	Text        string
	First, Last int
}

// Invariants are the sub-bullets under the `* **Invariants:**` bullet of the card's Quality section, each as written
// with a wrapped bullet's lines joined by one space. The list ends at the next unindented line.
func Invariants(text string) []string {
	_, items := InvariantList(text)
	found := make([]string, len(items))
	for i, item := range items {
		found[i] = item.Text
	}
	return found
}

// InvariantList is the line of the `* **Invariants:**` bullet (-1 when the card has none) and its items, which
// Invariants reads the texts of.
func InvariantList(text string) (header int, items []Item) {
	header = -1
	inQuality, listing := false, false
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if headingRe.MatchString(line) {
			inQuality, listing = line == "## Quality", false
			continue
		}
		if !inQuality {
			continue
		}
		if invariantsRe.MatchString(line) {
			listing = true
			if header < 0 {
				header = n
			}
			continue
		}
		switch {
		case !listing || line == "":
		case bulletRe.MatchString(line):
			items = append(items, Item{bulletRe.FindStringSubmatch(line)[1], n, n})
		case indentedRe.MatchString(line) && len(items) > 0:
			last := &items[len(items)-1]
			last.Text += " " + indentedRe.FindStringSubmatch(line)[1]
			last.Last = n
		default:
			listing = false
		}
	}
	return header, items
}

// CacheProbe is a throwaway change for the FOMO-368 scope probe (reverted in the step's last commit).
const CacheProbe = 1

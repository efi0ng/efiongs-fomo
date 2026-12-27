package scan

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Commit is a commit a push would publish.
type Commit struct {
	ID      string
	Parents int
}

// NewCommits are the commits of tips that no remote-tracking ref has.
func (s Scanner) NewCommits(tips []string) ([]Commit, error) {
	if len(tips) == 0 {
		return nil, nil
	}
	// Not "--remotes=<remote>": git names the remote of a push by URL with that URL.
	args := append(append([]string{"rev-list", "--parents"}, tips...), "--not", "--remotes", "--")
	out, err := s.output(args...)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for _, line := range strings.Split(out, "\n") {
		if ids := strings.Fields(line); len(ids) > 0 {
			commits = append(commits, Commit{ID: ids[0], Parents: len(ids) - 1})
		}
	}
	return commits, nil
}

// merges is how a commit's changes are read: a merge of two shows what its resolution adds. git shows nothing that way
// for a merge of more, so such a merge is compared with each parent.
const (
	resolution = "--diff-merges=remerge"
	eachParent = "--diff-merges=separate"
)

// Push checks what a push would publish: commits, the new ones of tips, and what its annotated tags say.
func (s Scanner) Push(tips []string, commits []Commit, tags []string) bool {
	var list *terms
	listed := true
	if len(commits) > 0 || len(tags) > 0 {
		list, listed = s.list()
	}
	passed := s.tags(tags, list) && listed
	if len(commits) > 0 {
		passed = s.commits(tips, commits, list) && passed
	}
	return passed && (list == nil || list.passed)
}

func (s Scanner) commits(tips []string, commits []Commit, list *terms) bool {
	var all, two, more []string
	for _, c := range commits {
		all = append(all, c.ID)
		if c.Parents > 2 {
			more = append(more, c.ID)
		} else {
			two = append(two, c.ID)
		}
	}
	// gitleaks splits its --log-opts at spaces and hands them to `git log`.
	what := []string{"--log-opts=" + strings.Join(tips, " ") + " --not --remotes --root " + resolution}
	if len(more) > 0 {
		what = append(what, "--log-opts=--no-walk "+strings.Join(more, " ")+" "+eachParent)
	}
	passed := s.secrets("remove it from the unpushed commits", what...)
	if list == nil && !s.NoreplyIdentity {
		return passed
	}
	ok, err := s.commitObjects(all, list)
	passed = ok && passed
	if list != nil {
		for _, group := range []struct {
			ids    []string
			merges string
		}{{two, resolution}, {more, eachParent}} {
			if len(group.ids) > 0 && err == nil {
				err = errors.Join(s.names(group.ids, group.merges, list), s.added(group.ids, group.merges, list))
			}
		}
	}
	if err != nil {
		s.Say("refused: cannot read the pushed commits: %v", err)
		return false
	}
	return passed
}

// commitObjects checks each commit's identities and everything else it says, as it is stored.
func (s Scanner) commitObjects(ids []string, list *terms) (bool, error) {
	passed := true
	err := s.objects(ids, func(i int, data []byte) {
		at := "commit " + short(ids[i])
		headers, message, _ := strings.Cut(string(data), "\n\n")
		var rest []string
		signature := false
		for _, line := range strings.Split(headers, "\n") {
			name, value, _ := strings.Cut(line, " ")
			// A header's further lines start with a space. A signature's are random letters.
			if name != "" {
				signature = strings.HasPrefix(name, "gpgsig")
			}
			switch {
			case name == "author" || name == "committer":
				passed = s.identity(at+" "+name, value, list) && passed
			case name != "tree" && name != "parent" && !signature:
				rest = append(rest, line)
			}
		}
		if list != nil {
			list.check(at+" message", []byte(strings.Join(rest, "\n")+"\n"+message))
		}
	})
	return passed, err
}

// tags checks what annotated tags say: their messages and who made them. It follows a tag of a tag.
func (s Scanner) tags(ids []string, list *terms) bool {
	passed := true
	if list == nil && !s.NoreplyIdentity {
		return passed
	}
	for len(ids) > 0 {
		var inner []string
		err := s.objects(ids, func(i int, data []byte) {
			at := "tag " + short(ids[i])
			headers, message, _ := strings.Cut(string(data), "\n\n")
			said := []string{message}
			var object string
			for _, line := range strings.Split(headers, "\n") {
				switch name, value, _ := strings.Cut(line, " "); name {
				case "object":
					object = value
				case "tagger":
					passed = s.identity(at+" tagger", value, list) && passed
				case "tag":
					said = append(said, value)
				case "type":
					if value == "tag" {
						inner = append(inner, object)
					}
				}
			}
			if list != nil {
				list.check(at+" message", []byte(strings.Join(said, "\n")))
			}
		})
		if err != nil {
			s.Say("refused: cannot read the pushed tags: %v", err)
			return false
		}
		ids = inner
	}
	return passed
}

// header marks the line of a commit's id in git log's output: no diff line starts with it.
const header = "\x01"

// log runs git log over exactly ids, whatever the machine's git settings say of how a diff looks.
func (s Scanner) log(ids []string, merges string, read func(*bufio.Reader) error, args ...string) error {
	all := append([]string{"-c", "core.quotePath=false", "-c", "log.showSignature=false", "log", "--stdin", "--no-walk",
		"--root", merges, "--no-renames", "--ignore-submodules=none", "--no-ext-diff", "--no-textconv", "--no-color", "--format=tformat:%x01%H"}, args...)
	return s.git(strings.Join(ids, "\n")+"\n", read, all...)
}

// names checks the name of each file the commits add or change.
func (s Scanner) names(ids []string, merges string, list *terms) error {
	return s.log(ids, merges, func(r *bufio.Reader) error {
		commit := ""
		return each(r, 0, func(token string) {
			token = strings.TrimLeft(token, "\n")
			if id, ok := strings.CutPrefix(token, header); ok {
				commit = strings.TrimSpace(id)
			} else if token != "" {
				list.check("commit "+short(commit)+" file name '"+token+"'", []byte(token))
			}
		})
	}, "-z", "--name-only", "--diff-filter=d")
}

// added checks every line the commits add, binary files read as text.
func (s Scanner) added(ids []string, merges string, list *terms) error {
	return s.log(ids, merges, func(r *bufio.Reader) error {
		commit, file, hunk := "", "", false
		return each(r, '\n', func(line string) {
			switch {
			case strings.HasPrefix(line, header):
				commit, hunk = line[len(header):], false
			case strings.HasPrefix(line, "diff --git "):
				file, hunk = "", false
			case !hunk && strings.HasPrefix(line, "+++ "):
				file = patchName(line[len("+++ "):])
			case strings.HasPrefix(line, "@@"):
				hunk = true
			case hunk && strings.HasPrefix(line, "+"):
				list.check("commit "+short(commit)+" file '"+file+"'", []byte(line[1:]))
			}
		})
	}, "-p", "-U0", "--text", "--submodule=short", "--src-prefix=a/", "--dst-prefix=b/")
}

// patchName is the file's name from a patch's "+++" line, which ends a name holding a space with a tab and quotes one
// holding a quote or a control character.
func patchName(text string) string {
	text = strings.TrimSuffix(text, "\t")
	if plain, err := strconv.Unquote(text); err == nil && strings.HasPrefix(text, `"`) {
		text = plain
	}
	return strings.TrimPrefix(text, "b/")
}

// each calls f with every part of r that end ends, however long one is.
func each(r *bufio.Reader, end byte, f func(string)) error {
	for {
		part, err := r.ReadString(end)
		if part != "" {
			f(strings.TrimSuffix(part, string([]byte{end})))
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

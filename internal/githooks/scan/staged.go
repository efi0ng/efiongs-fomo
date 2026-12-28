package scan

import (
	"bytes"
	"os"
	"strings"
)

// Commit checks what a commit is about to hold: the staged changes and who makes it.
func (s Scanner) Commit() bool {
	list, passed := s.list()
	if s.NoreplyIdentity || list != nil {
		for _, who := range []string{"author", "committer"} {
			ident, err := s.output("var", "GIT_"+strings.ToUpper(who)+"_IDENT")
			if err != nil {
				s.Say("refused: cannot read the %s: %v", who, err)
				passed = false
				continue
			}
			passed = s.identity(who, strings.TrimSpace(ident), list) && passed
		}
	}
	passed = s.secrets("take it out and stage the file again", "--staged") && passed
	if list != nil {
		if err := s.staged(list); err != nil {
			s.Say("refused: cannot read the staged files: %v", err)
			passed = false
		}
		passed = list.passed && passed
	}
	return passed
}

// list is the private terms when the project checks them, and whether they could be read.
func (s Scanner) list() (*terms, bool) {
	if !s.PrivateTerms {
		return nil, true
	}
	list, err := s.loadTerms()
	if err != nil {
		s.Say("refused: %v", err)
		return nil, false
	}
	return list, true
}

// staged checks the name and the content of each file the commit adds or changes.
func (s Scanner) staged(list *terms) error {
	raw, err := s.output("diff", "--cached", "--raw", "-z", "--no-abbrev", "--no-renames", "--no-ext-diff",
		"--ignore-submodules=none", "--diff-filter=d")
	if err != nil {
		return err
	}
	// :<old mode> <new mode> <old id> <new id> <status> NUL <name> NUL
	fields := strings.Split(raw, "\x00")
	var ids, names []string
	for i := 0; i+1 < len(fields); i += 2 {
		about, name := strings.Fields(fields[i]), fields[i+1]
		list.check("file name '"+name+"'", []byte(name))
		if len(about) == 5 && about[1] != "160000" { // a submodule's commit is not in this repository
			ids, names = append(ids, about[3]), append(names, name)
		}
	}
	return s.objects(ids, func(i int, data []byte) { list.check("staged file '"+names[i]+"'", data) })
}

// Message checks the commit message in file, its comment lines left out.
func (s Scanner) Message(file string) bool {
	list, passed := s.list()
	if list == nil {
		return passed
	}
	data, err := os.ReadFile(file)
	if err != nil {
		s.Say("refused: cannot read the commit message: %v", err)
		return false
	}
	lines := bytes.Split(data, []byte("\n"))
	kept := lines[:0]
	for _, line := range lines {
		if !bytes.HasPrefix(line, []byte("#")) {
			kept = append(kept, line)
		}
	}
	list.check("commit message", bytes.Join(kept, []byte("\n")))
	return list.passed
}

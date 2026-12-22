// Package nopython is the repository's no-Python rule (owner, 15 December 2026): the tools are Go, so a tracked
// Python file is refused. Its test runs in every check job.
package nopython

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

const rule = "no Python in this repository (owner, 15 December 2026): the tools are Go"

var (
	extensions   = map[string]bool{".py": true, ".pyi": true, ".pyw": true, ".ipynb": true}
	names        = map[string]bool{"pyproject.toml": true, "setup.py": true, "pipfile": true}
	requirements = regexp.MustCompile(`^requirements.*\.txt$`)
	shebang      = regexp.MustCompile(`^#!.*\bpython[0-9.]*\b`)
)

// Violations names each tracked file of the git checkout at root that breaks the rule, with the rule.
func Violations(root string) ([]string, error) {
	cmd := command.New("git", "-C", root, "ls-files", "-z")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files in %s: %w", root, err)
	}
	var found []string
	for _, file := range strings.Split(string(out), "\x00") {
		if file == "" {
			continue
		}
		if why := reason(root, file); why != "" {
			found = append(found, fmt.Sprintf("%s: %s; %s", file, why, rule))
		}
	}
	return found, nil
}

func reason(root, file string) string {
	base := strings.ToLower(path.Base(file))
	switch {
	case extensions[path.Ext(base)]:
		return "a Python source or notebook file"
	case names[base] || requirements.MatchString(base):
		return "a Python project file"
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return "" // a tracked file deleted in the working tree, or a symlink to nothing
	}
	defer f.Close()
	head, _ := io.ReadAll(io.LimitReader(f, 256))
	first, _, _ := bytes.Cut(head, []byte("\n"))
	if shebang.Match(first) {
		return "its first line runs python"
	}
	return ""
}

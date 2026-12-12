package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/tools/internal/changefile"
)

// runPackage checks the workflow package, in the folder dir of the repository (e.g. "workflow"): a pull request that
// changes what a project installs adds a change file, dir/changes/<name>.md, that parses as the release reads it.
func runPackage(root, dir, base string) ([]string, error) {
	top, err := git(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	changed, err := git(top, "diff", "--name-only", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	added, err := git(top, "diff", "--name-only", "--diff-filter=A", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	contents := map[string]string{}
	for _, name := range strings.Split(added, "\n") {
		if isChangeFile(dir, name) {
			text, err := os.ReadFile(filepath.Join(top, filepath.FromSlash(name)))
			if err != nil {
				return nil, err
			}
			contents[name] = string(text)
		}
	}
	return decidePackage(dir, strings.Split(changed, "\n"), contents), nil
}

func isChangeFile(dir, name string) bool {
	return path.Dir(name) == dir+"/changes" && strings.HasSuffix(name, ".md")
}

// notInstalled names a path under dir that is not what a project installs: the package's tests, its changelog and
// its change files.
func notInstalled(dir, name string) bool {
	rest := strings.TrimPrefix(name, dir+"/")
	return strings.HasPrefix(rest, "tests/") || strings.HasPrefix(rest, "changes/") || rest == "CHANGELOG.md"
}

// decidePackage names what is wrong: a change to the installed package with no added change file, or an added one
// the release would refuse. changed is every path the pull request touches; added maps each change file it adds to
// its content.
func decidePackage(dir string, changed []string, added map[string]string) []string {
	problems := []string{}
	for name, text := range added {
		if _, _, err := changefile.Parse(dir+"/changes", path.Base(name), text); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(added) > 0 {
		return problems
	}
	for _, name := range changed {
		if strings.HasPrefix(name, dir+"/") && !notInstalled(dir, name) {
			return append(problems, fmt.Sprintf("%s: the installed package changed in this pull request, so %s/changes/<name>.md must be added", name, dir))
		}
	}
	return problems
}

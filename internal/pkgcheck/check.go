// Package pkgcheck checks the workflow package's own files against the format `fomo-agents` reads, so a header or a list
// that a harness would drop without a word is refused where it is written. It reads a package folder and writes
// nothing. The rules are the ones the package's tests held:
//
//   - every agent and skill header parses as the YAML subset these headers use, and has `name` and `description`;
//   - package.json lists every skill but the optional ones, every agent folder and the extension, all existing;
//   - an agent is one file with the keys every harness loads, named by its file, `mode: subagent`,
//     `inheritSkills: true` and no bash rule;
//   - a bundled-file path in a skill or an agent resolves, and an agent names no skill folder.
package pkgcheck

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
)

// optionalSkills are in the package but not in package.json: the PM needs herdr-desktop.
var optionalSkills = []string{"efiongs-fomo-pm"}

// extension is the one PI extension package.json lists.
const extension = "skills/efiongs-fomo-linear/pi-extension/deny-paths.ts"

// agentKeys are the keys Claude Code, OpenCode and PI (pi-subagents) all load: `name`, `description`, `mode` and
// `permission`; `disallowedTools` is read by Claude Code only and `inheritSkills` by pi-subagents only. A key a harness
// does not know is ignored, but a missing `name`, a `model` or a bash rule makes an agent load in one harness and not
// in another.
var agentKeys = []string{"name", "description", "mode", "permission", "disallowedTools", "inheritSkills"}

var topKey = regexp.MustCompile(`^([A-Za-z_][\w-]*):(?: (.*))?$`)

// Check returns one line for each problem of the package at dir, or an error when the folder cannot be read at all.
func Check(dir string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return nil, fmt.Errorf("%s is no package folder: %w", dir, err)
	}
	agents, _ := filepath.Glob(filepath.Join(dir, "agents", "*.md"))
	skills, _ := filepath.Glob(filepath.Join(dir, "skills", "*", "SKILL.md"))
	sort.Strings(agents)
	sort.Strings(skills)
	var problems []string
	for _, file := range append(slices.Clone(agents), skills...) {
		problems = append(problems, headerFile(dir, file)...)
	}
	problems = append(problems, manifestProblems(dir)...)
	for _, file := range agents {
		problems = append(problems, agentProblems(dir, file)...)
	}
	return append(problems, bundledProblems(dir, agents)...), nil
}

func readHead(file string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	head, ok := agentrender.Head(string(data))
	if !ok {
		return nil, fmt.Errorf("no front matter between '---' lines")
	}
	return head, nil
}

func headerFile(dir, file string) []string {
	head, err := readHead(file)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", relative(dir, file), err)}
	}
	var problems []string
	for _, p := range headerProblems(head, "name", "description") {
		problems = append(problems, fmt.Sprintf("%s: %s", relative(dir, file), p))
	}
	return problems
}

// listed is the paths of a package.json list as written to compare: slash form, no leading "./", sorted.
func listed(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = path.Clean(filepath.ToSlash(p))
	}
	sort.Strings(out)
	return out
}

func manifestProblems(dir string) []string {
	layout, err := agentpkg.ReadLayout(dir)
	if err != nil {
		return []string{fmt.Sprintf("package.json: %v", err)}
	}
	var problems []string
	var want []string
	entries, _ := os.ReadDir(filepath.Join(dir, "skills"))
	for _, e := range entries {
		if e.IsDir() && !slices.Contains(optionalSkills, e.Name()) {
			want = append(want, "skills/"+e.Name())
			if info, err := os.Stat(filepath.Join(dir, "skills", e.Name(), "SKILL.md")); err != nil || !info.Mode().IsRegular() {
				problems = append(problems, fmt.Sprintf("skills/%s: has no SKILL.md", e.Name()))
			}
		}
	}
	sort.Strings(want)
	if got := listed(layout.Skills); !slices.Equal(got, want) {
		problems = append(problems, fmt.Sprintf("package.json: lists the skills %q, not every skill but the optional ones: %q", got, want))
	}
	if !slices.Equal(layout.AgentDirs, []string{"./agents"}) {
		problems = append(problems, fmt.Sprintf(`package.json: lists the agent folders %q, not ["./agents"]`, layout.AgentDirs))
	}
	if got := listed(layout.Extensions); !slices.Equal(got, []string{extension}) {
		problems = append(problems, fmt.Sprintf("package.json: lists the extensions %q, not [%q]", got, extension))
	}
	for _, p := range append(listed(layout.Skills), listed(layout.Extensions)...) {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			problems = append(problems, fmt.Sprintf("package.json: lists %s, which does not exist", p))
		}
	}
	return problems
}

func agentProblems(dir, file string) []string {
	head, err := readHead(file)
	if err != nil {
		return nil // headerFile said so
	}
	where := relative(dir, file)
	keys := map[string]string{}
	for _, line := range head {
		if m := topKey.FindStringSubmatch(line); m != nil {
			keys[m[1]] = m[2]
		}
	}
	var problems, outside []string
	for key := range keys {
		if !slices.Contains(agentKeys, key) {
			outside = append(outside, key)
		}
	}
	sort.Strings(outside)
	if len(outside) > 0 {
		problems = append(problems, fmt.Sprintf("%s: keys outside the shared set: %q", where, outside))
	}
	if stem := strings.TrimSuffix(filepath.Base(file), ".md"); keys["name"] != stem {
		problems = append(problems, fmt.Sprintf("%s: name is %q, not the file's name %q", where, keys["name"], stem))
	}
	if keys["mode"] != "subagent" {
		problems = append(problems, fmt.Sprintf("%s: mode is %q, not subagent", where, keys["mode"]))
	}
	if keys["inheritSkills"] != "true" {
		problems = append(problems, where+": without inheritSkills: true a pi-subagents child sees no skills")
	}
	for _, line := range head {
		if strings.HasPrefix(strings.TrimSpace(line), "bash") {
			problems = append(problems, where+": a bash rule is not shared by all harnesses")
			break
		}
	}
	return problems
}

// Package agentrender turns one agent file of the package into the file a harness reads: the package's own text plus
// that harness's keys (the model). The body is never touched.
package agentrender

import (
	"fmt"
	"regexp"
	"strings"
)

// Agent is one agent file of the package.
type Agent struct {
	Name string // frontmatter name
	Text string
}

// Options say what to add for one harness.
type Options struct {
	Model string // empty: the harness's default model, no key
}

var (
	plainRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	nameRe  = regexp.MustCompile(`(?m)^name:\s*"?([^"\n]+?)"?\s*$`)
)

// openCodeBash is OpenCode's read-only allowlist: the commands a reader of the repository needs (RenderOpenCode adds the
// map's lookup).
var openCodeBash = []string{"git", "rg", "fd", "grep", "ls", "cat"}

// Name returns the agent's frontmatter name.
func Name(text string) (string, error) {
	head, _, ok := split(text)
	if !ok {
		return "", fmt.Errorf("agent file has no frontmatter")
	}
	m := nameRe.FindStringSubmatch(strings.Join(head, "\n"))
	if m == nil {
		return "", fmt.Errorf("agent file has no name")
	}
	return m[1], nil
}

// Head is the frontmatter's lines, without their line ends; ok is false when the file has none (no opening or closing
// "---" line).
func Head(text string) (head []string, ok bool) {
	head, _, ok = split(text)
	for i, line := range head {
		head[i] = strings.TrimRight(line, "\r")
	}
	return head, ok
}

// split separates the frontmatter lines from the rest of the file, which starts with the closing "---" line.
func split(text string) (head []string, rest string, ok bool) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r") != "---" {
		return nil, "", false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r") == "---" {
			return lines[1:i], strings.Join(lines[i:], "\n"), true
		}
	}
	return nil, "", false
}

// Scalar writes s as a YAML value: bare when it is plain, else double-quoted (a model such as provider/model or
// name:high holds characters YAML reads as structure).
func Scalar(s string) string {
	if plainRe.MatchString(s) {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// IsReadOnly reports whether the package marks the agent read-only: its permission map denies edit.
func IsReadOnly(text string) bool {
	head, _, ok := split(text)
	if !ok {
		return false
	}
	in := false
	for _, line := range head {
		switch {
		case strings.HasPrefix(line, "permission:"):
			in = true
		case in && strings.HasPrefix(line, " "):
			if strings.Fields(line)[0] == "edit:" && strings.Contains(line, "deny") {
				return true
			}
		default:
			in = false
		}
	}
	return false
}

// Render returns the agent file for one harness.
func Render(text string, o Options) (string, error) {
	head, rest, ok := split(text)
	if !ok {
		return "", fmt.Errorf("agent file has no frontmatter")
	}
	var out []string
	for _, line := range head {
		if o.Model != "" && strings.HasPrefix(line, "model:") {
			continue // the model chosen for the project replaces the package's
		}
		out = append(out, line)
	}
	if o.Model != "" {
		out = append(out, "model: "+Scalar(o.Model))
	}
	return "---\n" + strings.Join(out, "\n") + "\n" + rest, nil
}

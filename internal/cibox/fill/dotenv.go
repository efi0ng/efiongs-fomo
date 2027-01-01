package fill

import (
	"errors"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

var assignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=`)

// dotenv is a settings or secrets file as its readers see it: each name's value (an empty one is unset) and line.
type dotenv struct {
	text   string
	values map[string]string // by the name as this system compares it
	lines  map[string]string
	names  []string // as the file spells them, in its order
}

// parseDotenv reads text, which source names in a refusal that holds no line.
func parseDotenv(goos, text, source string) (dotenv, error) {
	d := dotenv{text: text, values: map[string]string{}, lines: map[string]string{}}
	if _, err := secretfile.Parse(text, source); err != nil {
		return d, err
	}
	for _, line := range strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		m := assignment.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		one, err := secretfile.Parse(line, source)
		if err != nil {
			return d, err
		}
		if v, key := one[m[1]], machinedir.Fold(goos, m[1]); v != "" {
			if _, seen := d.values[key]; !seen {
				d.names = append(d.names, m[1])
			}
			d.values[key], d.lines[key] = v, line
		}
	}
	return d, nil
}

// withLine is text with name's line replaced by line, or line added at the end; every other line stays.
func withLine(goos, text, name, line string) string {
	end := "\n"
	if strings.Contains(text, "\r\n") {
		end = "\r\n"
	}
	var out []string
	placed := false
	if text != "" {
		for _, old := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n") {
			m := assignment.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(old, "\ufeff")))
			switch {
			case m == nil || machinedir.Fold(goos, m[1]) != machinedir.Fold(goos, name):
				out = append(out, old)
			case !placed:
				out, placed = append(out, line), true
			}
		}
	}
	if !placed {
		out = append(out, line)
	}
	return strings.Join(out, end) + end
}

// render is the line that gives name the value to every reader of these files.
func render(name, value string) (string, error) {
	for _, line := range []string{name + "=" + value, name + `="` + value + `"`, name + "='" + value + "'"} {
		read, err := secretfile.Parse(line, name)
		if err == nil && read[name] == value && !strings.ContainsAny(value, "\r\n") {
			return line, nil
		}
	}
	return "", errors.New(name + ": the value cannot be written as one line of a settings file (it is not shown)")
}

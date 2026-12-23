package mapcaretaker

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
)

// Count is a card's body words and the limit they are held to.
type Count struct{ Words, Limit int }

// Over is true when the card has more words than its limit.
func (c Count) Over() bool { return c.Words > c.Limit }

// Counts asks the project's word-limit command about paths, run in root with the paths as its arguments. It prints one
// line for each path: `<path> <words> <limit>`. A path it leaves out, or a line it cannot read, is an error: a card
// whose length is unknown is never taken as within the limit.
func Counts(root string, s Settings, paths []string) (map[string]Count, error) {
	out, code, err := shell(root, s.WordLimitCommand+` "$@"`, paths...)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("the word-limit command failed (%s): %s", exitText(code, err), tail(out, 300))
	}
	found := map[string]Count{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		words, wordsErr := strconv.Atoi(fields[1])
		limit, limitErr := strconv.Atoi(fields[2])
		if wordsErr == nil && limitErr == nil {
			found[fields[0]] = Count{words, limit}
		}
	}
	for _, p := range paths {
		if _, ok := found[p]; !ok {
			return nil, fmt.Errorf("the word-limit command gave no count for %s", p)
		}
	}
	return found, nil
}

// shell runs script with sh in root, its arguments after it, and gives its combined output and exit status. An error is
// a command that could not start.
func shell(root, script string, args ...string) (string, int, error) {
	var out bytes.Buffer
	cmd := starter.New("sh", append([]string{"-c", script, "sh"}, args...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode(), nil
	}
	return out.String(), 0, err
}

func exitText(code int, err error) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("exit %d", code)
}

// tail is the last n bytes of text, cut at a line.
func tail(text string, n int) string {
	text = strings.TrimSpace(text)
	if len(text) <= n {
		return text
	}
	text = text[len(text)-n:]
	if i := strings.Index(text, "\n"); i >= 0 {
		text = text[i+1:]
	}
	return text
}

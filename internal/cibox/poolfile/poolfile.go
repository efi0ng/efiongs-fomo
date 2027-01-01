// Package poolfile is the pod pool's settings file as text: the marks a start fills, the lines it replaces and the
// trial box's own prefixes and short limits. Edits are by line, never by re-encoding, so the file's comments and
// every other line stay as they are.
package poolfile

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

var tableHead = regexp.MustCompile(`(?m)^\[`)

// TableSpan is where [table] is in text, header included, to the next table or the end.
func TableSpan(text, table string) (start, end int, ok bool) {
	head := regexp.MustCompile(`(?m)^\[` + regexp.QuoteMeta(table) + `\].*$`).FindStringIndex(text)
	if head == nil {
		return 0, 0, false
	}
	if next := tableHead.FindStringIndex(text[head[1]:]); next != nil {
		return head[0], head[1] + next[0], true
	}
	return head[0], len(text), true
}

// WithLimits is text with each named limit's one line replaced: any other line, comments and all, stays.
func WithLimits(text string, names []string, limits map[string]int) (string, error) {
	for _, name := range names {
		line := regexp.MustCompile(`(?m)^` + name + ` = \d[\d_]*`)
		if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
			return "", fmt.Errorf("the pool settings have %d lines for %s, not one", n, name)
		}
		text = line.ReplaceAllLiteralString(text, fmt.Sprintf("%s = %d", name, limits[name]))
	}
	return text, nil
}

// WithPrefix is text with its one top-level prefix line replaced.
func WithPrefix(text, prefix string) (string, error) {
	line := regexp.MustCompile(`(?m)^prefix = "[^"]*"`)
	if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
		return "", fmt.Errorf("the pool settings have %d prefix lines, not one", n)
	}
	return line.ReplaceAllLiteralString(text, `prefix = "`+prefix+`"`), nil
}

// WithTableNamePrefix is text with the one name_prefix line of [table] replaced.
func WithTableNamePrefix(text, table, prefix string) (string, error) {
	start, end, ok := TableSpan(text, table)
	if !ok {
		return "", fmt.Errorf("the pool settings have no [%s] table", table)
	}
	line := regexp.MustCompile(`(?m)^name_prefix = "[^"]*"`)
	body := text[start:end]
	if n := len(line.FindAllStringIndex(body, -1)); n != 1 {
		return "", fmt.Errorf("the pool settings have %d name_prefix lines in [%s], not one", n, table)
	}
	return text[:start] + line.ReplaceAllLiteralString(body, `name_prefix = "`+prefix+`"`) + text[end:], nil
}

// WithLandingPrefix is text whose [landing] table names prefix: the one name_prefix line replaced, or, in a file from before the box had the table,
// the table added with reserve (the one other key a landing table needs).
func WithLandingPrefix(text, prefix string, reserve int) (string, error) {
	if _, _, ok := TableSpan(text, "landing"); ok {
		return WithTableNamePrefix(text, "landing", prefix)
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return fmt.Sprintf("%s\n[landing]\nreserve = %d\nname_prefix = %q\n", text, reserve, prefix), nil
}

// Trial is the pool settings of trial box name: its own pod, dev-pod and landing-pod prefixes and its short limits.
func Trial(template string, t cibox.Trial, name string) (string, error) {
	text, err := WithPrefix(template, t.PodPrefixOf(name))
	if err == nil {
		text, err = WithTableNamePrefix(text, "dev", t.DevPrefixOf(name))
	}
	if err == nil {
		text, err = WithTableNamePrefix(text, "landing", t.LandingPrefixOf(name))
	}
	if err != nil {
		return "", err
	}
	return WithLimits(text, []string{"lease_minutes", "idle_minutes", "backstop_minutes"},
		map[string]int{"lease_minutes": t.LeaseMinutes, "idle_minutes": t.IdleMinutes, "backstop_minutes": t.BackstopMinutes})
}

var mark = regexp.MustCompile(`@[A-Z_]+@`)

// Fill is text with each @NAME@ mark given its value, in the order of names; a mark left without a value is an error, never a literal.
func Fill(text string, names []string, values map[string]string) (string, error) {
	for _, name := range names {
		text = strings.ReplaceAll(text, "@"+name+"@", values[name])
	}
	if left := mark.FindString(text); left != "" {
		return "", fmt.Errorf("the pool settings still have %s without a value", left)
	}
	return text, nil
}

// Prefixes are the name prefixes a pool file gives its pods: the pool's own, the dev pods' and the landings'. A table the file does not have gives "".
type Prefixes struct {
	Pod, Dev, Landing string
	Reserve           int // the landing table's reserve
}

// PrefixesOf reads the prefixes of a pool file's text, marks and all: a mark is only ever inside a string.
func PrefixesOf(text string) (Prefixes, error) {
	var c struct {
		Prefix string `toml:"prefix"`
		Dev    struct {
			NamePrefix string `toml:"name_prefix"`
		} `toml:"dev"`
		Landing struct {
			NamePrefix string `toml:"name_prefix"`
			Reserve    int    `toml:"reserve"`
		} `toml:"landing"`
	}
	if _, err := toml.Decode(text, &c); err != nil {
		return Prefixes{}, fmt.Errorf("the pool settings cannot be read")
	}
	return Prefixes{Pod: c.Prefix, Dev: c.Dev.NamePrefix, Landing: c.Landing.NamePrefix, Reserve: c.Landing.Reserve}, nil
}

// WithCredentials is a filled pool file with its one credentials_file line naming file: a computer's copy of the
// central Droplet's file.
func WithCredentials(text, file string) (string, error) {
	line := regexp.MustCompile(`(?m)^credentials_file = .*$`)
	if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
		return "", fmt.Errorf("the pool settings have %d credentials_file lines, not one", n)
	}
	return line.ReplaceAllLiteralString(text, "credentials_file = "+strconv.Quote(file)), nil
}

// WithBrokerURL is a filled pool file with its one url line naming url.
func WithBrokerURL(text, url string) (string, error) {
	line := regexp.MustCompile(`(?m)^url = .*$`)
	if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
		return "", fmt.Errorf("the pool settings have %d url lines, not one", n)
	}
	return line.ReplaceAllLiteralString(text, "url = "+strconv.Quote(url)), nil
}

// WithPublicKeys is a pool file whose one public_keys line, in [rental], lists keys: the ssh keys the pool puts on its pods.
func WithPublicKeys(text string, keys []string) (string, error) {
	line := regexp.MustCompile(`(?m)^public_keys = \[.*\]$`)
	if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
		return "", fmt.Errorf("the pool settings have %d public_keys lines, not one", n)
	}
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = strconv.Quote(k)
	}
	return line.ReplaceAllLiteralString(text, "public_keys = ["+strings.Join(quoted, ", ")+"]"), nil
}

package setup

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

var (
	brokerURL = regexp.MustCompile(`(?m)^url = "(nats://[^"]+)"`)
	tableHead = regexp.MustCompile(`(?m)^\[`)
)

// brokerAddress is the broker's address in the box's pool file, "" when the file is missing or has none.
func brokerAddress(poolConfig []byte) string {
	if m := brokerURL.FindSubmatch(poolConfig); m != nil {
		return string(m[1])
	}
	return ""
}

// tableSpan is where [table] is in text, header included, to the next table or the end.
func tableSpan(text, table string) (start, end int, ok bool) {
	head := regexp.MustCompile(`(?m)^\[` + regexp.QuoteMeta(table) + `\].*$`).FindStringIndex(text)
	if head == nil {
		return 0, 0, false
	}
	if next := tableHead.FindStringIndex(text[head[1]:]); next != nil {
		return head[0], head[1] + next[0], true
	}
	return head[0], len(text), true
}

// poolLimits are the limit lines of a pool file, by name.
type poolLimits map[string]int

var limitNames = []string{"max_pods", "lease_minutes", "idle_minutes", "backstop_minutes", "reserve"} // reserve is [landing]'s

// readPool reads a pool file by the pool's own type and rules (unknown keys and unusable values are refused).
func readPool(text string) (pool.Config, error) {
	var c pool.Config
	meta, err := toml.Decode(text, &c)
	if err != nil {
		return c, err
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return c, fmt.Errorf("unknown key %s", keys[0])
	}
	return c, c.Validate()
}

// limitsOf are the limits of the release's pool file: it must be a file the pool reads.
func limitsOf(text string) (poolLimits, error) {
	c, err := readPool(text)
	if err != nil {
		return nil, err
	}
	if c.Landing == nil {
		return nil, errors.New("the release's pool settings have no [landing] table")
	}
	return poolLimits{"max_pods": c.MaxPods, "lease_minutes": c.LeaseMinutes, "idle_minutes": c.IdleMinutes, "backstop_minutes": c.BackstopMinutes, "reserve": c.Landing.Reserve}, nil
}

// withLimits is text with each limit's one line replaced: the box's other lines, comments and all, stay its own.
func withLimits(text string, limits poolLimits) (string, error) {
	for _, name := range limitNames {
		line := regexp.MustCompile(`(?m)^` + name + ` = \d[\d_]*`)
		if n := len(line.FindAllStringIndex(text, -1)); n != 1 {
			return "", fmt.Errorf("the pool settings have %d lines for %s, not one", n, name)
		}
		text = line.ReplaceAllLiteralString(text, fmt.Sprintf("%s = %d", name, limits[name]))
	}
	return text, nil
}

// withLandingTable is text with the release's [landing] table added when text has none (a box made before landings leased).
func withLandingTable(text, release string) (string, error) {
	if _, _, ok := tableSpan(text, "landing"); ok {
		return text, nil
	}
	start, end, ok := tableSpan(release, "landing")
	if !ok {
		return "", errors.New("the release's pool settings have no [landing] table")
	}
	return strings.TrimRight(text, "\n") + "\n\n" + strings.Trim(release[start:end], "\n") + "\n", nil
}

// updatePoolLimits puts the limit lines of the release's pool file (and its [landing] table, added when the box's file has none) in the box's, every other
// line staying the box's own; true when one changed (the pool restarts). A trial box keeps its short limits, a box with no pool file is left alone (a start
// makes it), and a release file that cannot be read, a line missing or doubled, or a result the pool would not read is said and the old file stays. It is left
// alone while the program in place is not the pinned one: an old pool refuses the settings it does not know and the restart would take the only pool down.
func (r *run) updatePoolLimits(pinned bool) (bool, error) {
	if r.opt.Trial {
		return false, nil
	}
	old, found, err := read(r.h, r.l.poolConfig())
	if err != nil || !found {
		return false, err
	}
	if !pinned {
		r.h.Say("provision: the pool settings were not updated (the pinned pod-pool is not in place); the pool keeps the old file")
		return false, nil
	}
	skip := func(why error) (bool, error) {
		r.h.Say(fmt.Sprintf("provision: the pool limits were not updated (%v); the pool keeps the old file", why))
		return false, nil
	}
	release, found, err := read(r.h, r.l.releasePoolConfig())
	if err != nil || !found {
		return skip(fmt.Errorf("%s is not readable", r.l.releasePoolConfig()))
	}
	limits, err := limitsOf(string(release))
	if err != nil {
		return skip(err)
	}
	text, err := withLandingTable(string(old), string(release))
	if err == nil {
		text, err = withLimits(text, limits)
	}
	if err != nil {
		return skip(err)
	}
	if text == string(old) {
		return false, nil
	}
	if _, err := readPool(text); err != nil {
		return skip(err)
	}
	if err := r.h.Write(r.l.poolConfig(), []byte(text), Spec{Mode: 0o640}); err != nil {
		return skip(err)
	}
	return true, sh(r.h, "chown", r.l.ci()+":"+r.l.ci(), r.l.poolConfig()) // at once, so a later failure never leaves it root's and unreadable by the pool
}

// splitTables splits a TOML file at each line that starts a table: the lines before the first, then each table to the next.
func splitTables(text string) []string {
	var parts []string
	last := 0
	for _, at := range regexp.MustCompile(`(?m)^[ \t]*\[`).FindAllStringIndex(text, -1) {
		if at[0] > last {
			parts = append(parts, text[last:at[0]])
			last = at[0]
		}
	}
	return append(parts, text[last:])
}

// withKeys is the config with its [keys] table (and the comment lines above its first table) replaced by the release's, every other table staying byte for byte.
func withKeys(config, keys string) string {
	var tables strings.Builder
	for _, part := range splitTables(config) {
		if t := strings.TrimLeft(part, " \t\r\n"); strings.HasPrefix(t, "[") && !strings.HasPrefix(t, "[keys]") {
			tables.WriteString(part)
		}
	}
	return strings.TrimRight(keys, " \t\r\n") + "\n\n" + tables.String()
}

// takeStoreNames gives the box's log store config the release's [keys] table before the release's own use of the names (the daemon reads the clone's
// copy the moment it is checked out): the other tables stay, and a box with no such file is left alone. It does so only when the secrets file holds every name that table
// names (else the config stays and the missing names are said). True when the config changed (the store service restarts). A file that is there and cannot
// be read, or changed since it was read, or the release's keys that cannot be read, fail the set-up: the update returns to the old release. Names are said, never values.
func (r *run) takeStoreNames() (bool, error) {
	raw, _, err := read(r.h, r.l.SecretsFile())
	if err != nil {
		return false, err
	}
	there, err := secretfile.Parse(string(raw), r.l.SecretsFile())
	if err != nil {
		return false, err
	}
	config, found, err := read(r.h, r.l.cistoreConfig())
	if err != nil || !found {
		return false, err
	}
	keys, found, err := read(r.h, r.l.releaseKeys())
	if err != nil || !found {
		return false, fmt.Errorf("%s is not readable", r.l.releaseKeys())
	}
	var doc struct {
		Keys map[string]string `toml:"keys"`
	}
	meta, err := toml.Decode(string(keys), &doc)
	if err != nil {
		return false, fmt.Errorf("%s: %w", r.l.releaseKeys(), err)
	}
	var missing []string
	for _, key := range meta.Keys() {
		if len(key) != 2 || key[0] != "keys" {
			continue
		}
		name := doc.Keys[key[1]]
		if _, ok := there[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		r.h.Say(fmt.Sprintf("provision: %s keeps its keys; %s lacks %s", r.l.cistoreConfig(), r.l.SecretsFile(), strings.Join(missing, ", ")))
		return false, nil
	}
	text := withKeys(string(config), string(keys))
	if text == string(config) {
		return false, nil
	}
	if err := r.h.Write(r.l.cistoreConfig(), []byte(text), Spec{Owner: r.l.ci(), Group: r.l.ci(), Mode: 0o644, Was: &config}); err != nil {
		return false, err
	}
	r.h.Say(fmt.Sprintf("provision: %s names this release's keys", r.l.cistoreConfig()))
	return true, nil
}

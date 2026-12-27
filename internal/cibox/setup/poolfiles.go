package setup

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

var brokerURL = regexp.MustCompile(`(?m)^url = "(nats://[^"]+)"`)

// brokerAddress is the broker's address in the box's pool file, "" when the file is missing or has none.
func brokerAddress(poolConfig []byte) string {
	if m := brokerURL.FindSubmatch(poolConfig); m != nil {
		return string(m[1])
	}
	return ""
}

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

// putPool writes the pool file when its text changed; true when it did. A write that fails is said and the old file stays.
func (r *run) putPool(old, text string) (bool, error) {
	if text == old {
		return false, nil
	}
	if err := r.h.Write(r.l.poolConfig(), []byte(text), Spec{Mode: 0o640}); err != nil {
		r.h.Say(fmt.Sprintf("provision: the pool limits were not updated (%v); the pool keeps the old file", err))
		return false, nil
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

// takeStoreNames gives the box's log store config this release's [keys] table before the release's own use of the names: the other tables stay, and a box
// with no such file is left alone. It does so only when the secrets file holds every name that table names (else the config stays and the missing names are
// said). True when the config changed (the store service restarts). A file that is there and cannot be read, or changed since it was read, fails the set-up:
// the update returns to the old release. Names are said, never values.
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
	var missing []string
	for _, name := range r.box.Secrets.Bucket { // the names the [keys] table holds
		if _, ok := there[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		r.h.Say(fmt.Sprintf("provision: %s keeps its keys; %s lacks %s", r.l.cistoreConfig(), r.l.SecretsFile(), strings.Join(missing, ", ")))
		return false, nil
	}
	text := withKeys(string(config), r.box.StoreKeys())
	if text == string(config) {
		return false, nil
	}
	if err := r.h.Write(r.l.cistoreConfig(), []byte(text), Spec{Owner: r.l.ci(), Group: r.l.ci(), Mode: 0o644, Was: &config}); err != nil {
		return false, err
	}
	r.h.Say(fmt.Sprintf("provision: %s names this release's keys", r.l.cistoreConfig()))
	return true, nil
}

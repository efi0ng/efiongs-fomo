package secretfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// refusedName is the never-send name a local file goes by (as written, as expanded, or its file name), or "".
func refusedName(c config.Config, written, local string) string {
	for _, name := range c.NeverSend.Files {
		if name == written || name == local || strings.EqualFold(name, filepath.Base(local)) {
			return name
		}
	}
	return ""
}

// checkValues refuses a sent value equal to a listed key's value in its file. It says which entry sends which key and which
// listed key it equals, never a value. A listed file that is absent has nothing to equal.
func checkValues(c config.Config, values []sent) error {
	for _, e := range c.NeverSend.EqualTo {
		local, err := c.LocalPath(e.Path)
		if err != nil {
			return fmt.Errorf("never_send.equal_to: path %w", err)
		}
		data, err := os.ReadFile(local)
		if err != nil {
			continue
		}
		var forbidden string
		for _, l := range parse(string(data)) {
			if l.Key == e.Key {
				forbidden = value(l.Raw)
			}
		}
		if forbidden == "" {
			continue
		}
		for _, v := range values {
			if v.value == forbidden || (v.key == "" && strings.TrimSpace(v.value) == forbidden) {
				what := "its text"
				if v.key != "" {
					what = "the key " + v.key
				}
				return fmt.Errorf("secret_files[%d] sends %s, whose value is the value of %s in %s, which never goes to a pod", v.entry, what, e.Key, e.Path)
			}
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

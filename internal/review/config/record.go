package config

import (
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultRecordDir is where a record goes with no record_dir and no git.record_ref, below the folder `review` runs in. The
// "_" keeps a record's catching tests out of a Go module's ./...
const DefaultRecordDir = "tmp/review/_records"

// StoreFolder is the one folder of the log store the review desk keeps records in, a run's in <StoreFolder>/<run id>/, and
// `review ask` reads them from. No setting names it, so none can point the desk's upload elsewhere or lose a record.
const StoreFolder = "catching"

// LoadAskWith is LoadWith for `review ask`, which pushes nothing and keeps its own copy of a record: no record setting is
// refused, and with a records branch the copy goes to DefaultRecordDir.
func LoadAskWith(path string, source Source) (Config, error) {
	return load(path, false, source, func(c *Config) {
		if c.Git.RecordRef != "" {
			c.RecordDir = ""
		}
		c.Git.RecordRef, c.Git.RecordFolder = "", ""
	})
}

// WithOwnRecordDir is the settings text with record_dir set to dir and no records branch, whatever the text says of either:
// for a caller on whose machine no settings may choose where a run writes or pushes.
func WithOwnRecordDir(settings, dir string) (string, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(settings, &doc); err != nil {
		return "", err
	}
	drop(doc, "record_dir")
	for key, value := range doc {
		if git, ok := value.(map[string]any); ok && strings.EqualFold(key, "git") {
			drop(git, "record_ref", "record_folder")
		}
	}
	doc["record_dir"] = dir
	var text strings.Builder
	err := toml.NewEncoder(&text).Encode(doc)
	return text.String(), err
}

// drop deletes the names from table in any spelling of their case: the decoder takes `Record_Dir` for record_dir.
func drop(table map[string]any, names ...string) {
	for key := range table {
		for _, name := range names {
			if strings.EqualFold(key, name) {
				delete(table, key)
			}
		}
	}
}

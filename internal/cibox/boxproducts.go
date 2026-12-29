package cibox

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// BoxCaretaker is a product's map caretaker as a central Droplet needs it. What the audit does is the product's own
// ([[daemon.caretaker]] in its factory.toml); here are the path of its session settings and the names of its secrets and settings.
type BoxCaretaker struct {
	Session string `toml:"session"` // the `review session` settings, a path in the product's repository
	// ClientIDSecret and KeyFileSecret are the caretaker App's; ModelKeySecret is left out where the subscription is the only route.
	ClientIDSecret  string `toml:"client_id_secret"`
	KeyFileSecret   string `toml:"key_file_secret"`
	ModelKeySecret  string `toml:"model_key_secret" optional:"true"`
	PodCapSetting   string `toml:"pod_cap_setting" optional:"true"`
	ModelCapSetting string `toml:"model_cap_setting" optional:"true"`
}

// MapCaretakerName is the [[daemon.caretaker]] name of the one entry the Factory accepts today.
const MapCaretakerName = "map"

// CaretakerSetting is the setting that holds the period of the caretaker of that [[daemon.caretaker]] name.
func CaretakerSetting(name string) string { return daemon.CheckSetting(name + "-caretaker") }

// IsCaretakerSetting is whether a setting holds a caretaker's period, which is never the period of a product's check.
func IsCaretakerSetting(name string) bool {
	return daemon.IsPeriodSetting(name) && strings.HasSuffix(name, "_CARETAKER_DAYS")
}

// The central map caretaker's schedule: its name in the records.
const (
	CaretakerSweep = "map-caretaker"
	// caretakerLimitSeconds is over the longest run session settings give: root reads none, so the limit cannot follow them.
	caretakerLimitSeconds = 4 * 3600
	// maxProductBox keeps a job kind that ends in the box's name within what a schedule's kind may have.
	maxProductBox = 40
	// maxKind is the longest job kind a schedule takes (internal/landing/daemon).
	maxKind = 55
)

// validate is of the caretaker of a product and of a [[caretaker]] entry alike; table names it in a refusal. Entries may
// share one caretaker App's key, never the landing App's: one App would then both write a pull request and approve it.
func (c *BoxCaretaker) validate(f *BoxFile, table string) error {
	switch {
	case !filepath.IsLocal(filepath.FromSlash(c.Session)):
		return fmt.Errorf("%s.session %q must be a path inside the repository", table, c.Session)
	case c.KeyFileSecret == f.App.KeyFileSecret:
		return fmt.Errorf("%s.key_file_secret %q names another App's key file", table, c.KeyFileSecret)
	}
	for _, n := range [][2]string{{"client_id_secret", c.ClientIDSecret}, {"model_key_secret", c.ModelKeySecret}} {
		if n[1] != "" && !slices.Contains(f.Secrets.Box, n[1]) {
			return fmt.Errorf("%s.%s %q is not in secrets.box: the box would never be sent it", table, n[0], n[1])
		}
	}
	for _, n := range [][2]string{{"pod_cap_setting", c.PodCapSetting}, {"model_cap_setting", c.ModelCapSetting}} {
		if n[1] != "" && !slices.Contains(f.Names.Box, n[1]) {
			return fmt.Errorf("%s.%s %q is not in settings.box: the box would never hold it", table, n[0], n[1])
		}
	}
	return nil
}

// A product's job kinds, as the central daemon and the product's box name them: each product's own, so no two share a
// job id. CheckKind is the kind of the product's own scheduled check ([[daemon.check]]) of that name.
func TestKind(p Product) string                { return "pr-test-" + p.Box }
func SuiteKind(p Product) string               { return boxjob.SuiteKind(p.Box) }
func CheckKind(p Product, check string) string { return boxjob.CheckKind(p.Box, check) }
func CaretakerKind(p Product) string           { return "map-caretaker-" + p.Box }

// ProductFolders are a repository's folders on a central Droplet: the copy of it that is only read, the job folder of its
// queue or caretaker and the clone the daemon works in.
type ProductFolders struct{ Copy, Queue, Work string }

// ProductFolders is where p's folders are.
func (b *Box) ProductFolders(p Product) ProductFolders {
	return foldersAt(path.Join(b.Folders.Home, "products", p.Repo))
}

func foldersAt(base string) ProductFolders {
	return ProductFolders{Copy: path.Join(base, "copy"), Queue: path.Join(base, "queue"), Work: path.Join(base, "work")}
}

// CloneURL is where a central Droplet clones a product from, with the read-only deploy key.
func CloneURL(repo string) string { return "git@github.com:" + repo + ".git" }

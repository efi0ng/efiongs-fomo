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

func (c *BoxCaretaker) validate(f *BoxFile) error {
	switch {
	case !filepath.IsLocal(filepath.FromSlash(c.Session)):
		return fmt.Errorf("product.caretaker.session %q must be a path inside the product's repository", c.Session)
	}
	for _, n := range [][2]string{{"client_id_secret", c.ClientIDSecret}, {"model_key_secret", c.ModelKeySecret}} {
		if n[1] != "" && !slices.Contains(f.Secrets.Box, n[1]) {
			return fmt.Errorf("product.caretaker.%s %q is not in secrets.box: the box would never be sent it", n[0], n[1])
		}
	}
	for _, n := range [][2]string{{"pod_cap_setting", c.PodCapSetting}, {"model_cap_setting", c.ModelCapSetting}} {
		if n[1] != "" && !slices.Contains(f.Names.Box, n[1]) {
			return fmt.Errorf("product.caretaker.%s %q is not in settings.box: the box would never hold it", n[0], n[1])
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

// ProductFolders are a product's folders on a central Droplet: the copy of its repository that is only read, its queue's
// job folder and the clone the daemon works in.
type ProductFolders struct{ Copy, Queue, Work string }

// ProductFolders is where p's folders are.
func (b *Box) ProductFolders(p Product) ProductFolders {
	base := path.Join(b.Folders.Home, "products", p.Repo)
	return ProductFolders{Copy: path.Join(base, "copy"), Queue: path.Join(base, "queue"), Work: path.Join(base, "work")}
}

// CloneURL is where a central Droplet clones a product from, with the read-only deploy key.
func CloneURL(repo string) string { return "git@github.com:" + repo + ".git" }

// KeyFile is one caretaker App's key: the setting that names its file on this computer and its place on the box.
type KeyFile struct{ Setting, OnBox string }

// CaretakerKeys are the caretaker Apps' key files the box holds: a product box's one, or one for each product of a central Droplet that has a caretaker.
func (b *Box) CaretakerKeys() []KeyFile {
	if b.Central == nil {
		if b.Secrets.CaretakerKeyFile == "" {
			return nil
		}
		return []KeyFile{{b.Secrets.CaretakerKeyFile, b.CaretakerKey()}}
	}
	var keys []KeyFile
	for _, p := range b.Central.Products {
		if p.Caretaker != nil {
			keys = append(keys, KeyFile{p.Caretaker.KeyFileSecret, b.CaretakerKeyOf(p)})
		}
	}
	return keys
}

// CaretakerKeyOf is the place of p's caretaker App key on a central Droplet.
func (b *Box) CaretakerKeyOf(p Product) string {
	return path.Join(b.Folders.Home, "github-app-caretaker-"+p.Box+".pem")
}

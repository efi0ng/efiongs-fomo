package cibox

import (
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// Which settings a box of a box file takes. No product chooses a value that leaves this computer: a central Droplet's
// lists are the box file's, and a product box takes only those of them its own jobs read, never one that names a secret.

// SecretNames are the names the box's settings list as secrets.
func (b *Box) SecretNames() []string {
	s := b.Secrets
	names := slices.Concat(s.Box, s.Required, s.Trial, s.TrialRequired, s.Bucket, s.PodOAuth, []string{s.AppKeyFile})
	for _, k := range b.CaretakerKeys() {
		names = append(names, k.Setting)
	}
	return slices.DeleteFunc(names, func(n string) bool { return n == "" })
}

// productNames are a central Droplet's setting names a product box may take from: all but its secrets'.
func (b *Box) productNames() Names {
	secrets := b.SecretNames()
	clear := func(names []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(secrets, n) })
	}
	return Names{Box: clear(b.Names.Box), Settable: clear(b.Names.Settable)}
}

// jobSettings narrows a product box's names to the settings its jobs read, which its factory.toml's [landing] names.
// Its test takes the spend cap for one run too, where that may be set at all.
func (b *Box) jobSettings() {
	read := []string{b.Landing.SpendKey, b.Landing.ReadyKey}
	other := func(n string) bool { return !slices.Contains(read, n) }
	b.Names.Box, b.Names.Settable = slices.DeleteFunc(b.Names.Box, other), slices.DeleteFunc(b.Names.Settable, other)
	b.Names.Once = slices.DeleteFunc(slices.Clone(b.Names.Settable), func(n string) bool { return n != b.Landing.SpendKey })
}

// PagesSetting is whether the pages part reads the setting, at each set-up.
func (s Settings) PagesSetting(name string) bool {
	return s.Pages != nil && (name == s.Pages.ReaderSetting || name == s.Pages.RepositorySetting)
}

// CentralReads is whether anything on a central Droplet reads the setting: its set-up (a period, the pages') or a map
// caretaker's job (a cap). A product's jobs run on its own box, so nothing else here does.
func (b *Box) CentralReads(name string) bool {
	return daemon.IsPeriodSetting(name) || b.PagesSetting(name) || slices.ContainsFunc(b.Central.Products, func(p Product) bool {
		return p.Caretaker != nil && (name == p.Caretaker.PodCapSetting || name == p.Caretaker.ModelCapSetting)
	})
}

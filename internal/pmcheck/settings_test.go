package pmcheck

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// Claim 7: a missing file, an unknown key and a missing needed key each name the fault, give the file's full path
// and an example, and print no part.
func TestSettingsAreRefusedByName(t *testing.T) {
	good := t.TempDir()
	cases := []struct {
		name, toml, want string
	}{
		{"missing file", "", "there is no settings file"},
		{"unknown key", settingsToml(good, good) + "colour = \"red\"\n", "unknown key colour"},
		{"products missing", "login_from = " + `"` + filepath.ToSlash(good) + `"` + "\n", "products is missing"},
		{"login_from missing", "products = [" + `"` + filepath.ToSlash(good) + `"` + "]\n", "login_from is missing"},
		{"relative path", settingsToml("widgets", good), "login_from"},
		{"no product", "login_from = \"" + filepath.ToSlash(good) + "\"\nproducts = []\n", "products is empty"},
		{"empty needs_you", settingsToml(good, good) + "needs_you = \"\"\n", "needs_you"},
		{"not TOML", "products = [", "pm.toml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			if c.toml != "" {
				r := newRig(t, c.toml)
				home = r.home
			}
			text, err := Check(context.Background(), Deps{Run: &script{}, Home: home})
			var refused *SettingsError
			if !errors.As(err, &refused) {
				t.Fatalf("got %v, want a SettingsError", err)
			}
			file := filepath.Join(home, ".config", "efiongs-fomo", "pm", "pm.toml")
			for _, want := range []string{c.want, file, "example:", "products   = ["} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal lacks %q:\n%s", want, err)
				}
			}
			if text != "" {
				t.Errorf("printed %q", text)
			}
		})
	}
}

// Decisions 2 to 5: ~ and either slash work in a path, and needs_you may be absent.
func TestSettingsPathForms(t *testing.T) {
	r := newRig(t, "login_from = \"~/src\\\\widgets\"\nneeds_you = \"~/ny.toml\"\nproducts = [\"~/a/b\", \"~\\\\c\"]\n")
	s, err := LoadSettings(r.home)
	if err != nil {
		t.Fatal(err)
	}
	if s.LoginFrom != filepath.Join(r.home, "src", "widgets") || s.NeedsYou != filepath.Join(r.home, "ny.toml") ||
		s.Products[0] != filepath.Join(r.home, "a", "b") || s.Products[1] != filepath.Join(r.home, "c") {
		t.Errorf("paths = %+v", s)
	}
}

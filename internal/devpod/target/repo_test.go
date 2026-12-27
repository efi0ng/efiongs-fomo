package target_test

import (
	"context"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

// Decision 4: the caller's own origin is the clone's address for the repository it names, on GitHub in either form, and for no
// other repository or host.
func TestTheCallersOriginIsTheAddressOfTheRepositoryItNames(t *testing.T) {
	for _, c := range []struct{ origin, repo, want string }{
		{"https://github.com/acme/widget.git", "widget", "acme/widget"},
		{"git@github.com:acme/widget.git", "widget", "acme/widget"},
		{"https://github.com/acme/widget", "widget", "acme/widget"},
		{"ssh://git@github.com/acme/widget.git", "widget", "acme/widget"},
		{"https://github.com/acme/widget.git", "other", ""},
		{"https://example.invalid/acme/widget.git", "widget", ""},
	} {
		dir := t.TempDir()
		git(t, dir, "init", "--quiet")
		git(t, dir, "remote", "add", "origin", c.origin)
		if got := target.OriginAddress(context.Background(), dir, c.repo); got != c.want {
			t.Errorf("origin %s for %s: %q, want %q", c.origin, c.repo, got, c.want)
		}
	}
}

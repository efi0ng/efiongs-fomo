package setup_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
)

// The daemon user is made a Factory host in its own home and owns the file, so the install user (not root) reads the choice and its own
// `fomo-agents host set` can change it; a choice the user already made, even a package of its own, is not overwritten.
func TestTheSetUpMakesTheDaemonUserAFactoryHostAndKeepsItsOwnChoice(t *testing.T) {
	w := centralNew(t)
	file := w.box.HostFile()
	if !strings.HasPrefix(file, w.box.Folders.Home) {
		t.Fatalf("the host file %s is not in the daemon user's home %s", file, w.box.Folders.Home)
	}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if h, err := agentconf.ParseHost(w.host.Text(file)); err != nil || h.Package != "" {
		t.Fatalf("the host file is %q: %v", w.host.Text(file), err)
	}
	if f := w.host.Files[file]; f.Owner != w.box.Users.Daemon || f.Mode != 0o644 {
		t.Errorf("the host file belongs to %s (mode %o), want the daemon user %s", f.Owner, f.Mode, w.box.Users.Daemon)
	}
	var chowned bool
	for _, c := range w.host.Commands() {
		chowned = chowned || c == "chown "+w.box.Users.Daemon+":"+w.box.Users.Daemon+" "+file
	}
	if !chowned {
		t.Error("the set-up's last step does not hand the host file to the daemon user")
	}

	own := "package = \"1.2.3\"\n"
	w.host.Files[file] = &settest.File{Data: []byte(own), Owner: w.box.Users.Daemon, Group: w.box.Users.Daemon, Mode: 0o644}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := w.host.Text(file); got != own {
		t.Errorf("a host's own choice was replaced by %q", got)
	}

	// A file that does not read stops the set-up with its path and the error; it is not replaced.
	broken := "package = [\n"
	w.host.Files[file].Data = []byte(broken)
	err := w.run(setup.Options{})
	if err == nil || !strings.Contains(err.Error(), file) {
		t.Errorf("an unreadable host file: set-up error %v, want one naming %s", err, file)
	}
	if got := w.host.Text(file); got != broken {
		t.Errorf("an unreadable host file was replaced by %q", got)
	}
}

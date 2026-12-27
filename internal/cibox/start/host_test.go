package start_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
)

// A start makes the daemon user a Factory host before the provisioning script places the package for it, and the file asks for the
// Factory's range: no package line.
func TestAStartWritesTheDaemonUsersHostFileBeforeTheProjectsScript(t *testing.T) {
	w := newWorld(t)
	w.productUp()
	d, trial := w.trial()
	for name, run := range map[string]func() error{
		"live":  func() error { return w.run(w.deps(), start.Options{}) },
		"trial": func() error { return w.run(d, trial) },
	} {
		w.commands, w.inputs, w.boxFiles = nil, nil, map[string][]byte{}
		if err := run(); err != nil {
			t.Fatal(name, err, w.said())
		}
		file := w.box.HostFile()
		h, err := agentconf.ParseHost(string(w.boxFiles[file]))
		if err != nil || h.Package != "" || w.boxModes[file] != "644" {
			t.Errorf("%s: the host file is %q (mode %s), want one with no package line: %v", name, w.boxFiles[file], w.boxModes[file], err)
		}
		wrote, script := -1, -1
		for i, c := range w.commands {
			switch {
			case strings.Contains(c, "mv -f") && strings.Contains(c, file):
				wrote = i
			case strings.Contains(w.inputs[i], "ci-box provision") && script < 0:
				script = i
			}
		}
		if wrote < 0 || script < 0 || wrote > script {
			t.Errorf("%s: the host file was written at command %d and the provisioning script ran at %d", name, wrote, script)
		}
	}
}

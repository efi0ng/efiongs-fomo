package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
)

// transport notes each request made through the default client, which DigitalOcean's and Tailscale's clients use.
type transport struct{ asked []string }

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.asked = append(t.asked, r.URL.Host)
	return nil, errors.New("no network in this test")
}

// With no --box and no box file named on this computer, every command that works on a box stops with the one line that
// says how to name one, even in a checkout with a [ci_box] table: nothing of DigitalOcean, Tailscale or a box is reached,
// so a `stop` there cannot destroy a Droplet.
func TestWithNoBoxFileEveryBoxCommandStopsBeforeAnyCall(t *testing.T) {
	home, checkout, programs := t.TempDir(), t.TempDir(), t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "AppData", "LOCALAPPDATA"} {
		t.Setenv(name, home)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, name := range []string{"DIGITAL_OCEAN_ADMIN_API_KEY", "TAILSCALE_OAUTH_CLIENT_ID", "TAILSCALE_OAUTH_CLIENT_SECRET"} {
		t.Setenv(name, "key")
	}
	called := filepath.Join(programs, "called")
	for _, program := range []string{"tailscale", "ssh"} {
		if err := os.WriteFile(filepath.Join(programs, program), []byte("#!/bin/sh\necho \"$0\" >>'"+called+"'\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", programs)
	web := &transport{}
	old := http.DefaultTransport
	http.DefaultTransport = web
	t.Cleanup(func() { http.DefaultTransport = old })
	for name, text := range map[string]string{"factory.toml": "[ci_box]\nsettings = \"ci-box.toml\"\n", "ci-box.toml": "[droplet]\nname = \"example-ci\"\n"} {
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(checkout)
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	want := "ci-box: no box file: give --box, or name it as box_file in " + machine + "\n"

	for _, args := range [][]string{
		{"start"}, {"start", "--product", "example-product"}, {"stop"}, {"stop", "--force"}, {"stop", "--product", "example-product"}, {"status"},
		{"settings", "set", "A=1"}, {"settings", "set", "A=1", "--product", "example-product"}, {"secrets", "push"}, {"box", "push"}, {"dev-pod-settings"},
	} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != exitFailed || out.Len() != 0 || errs.String() != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errs.String())
		}
	}
	if _, err := os.Stat(called); !errors.Is(err, fs.ErrNotExist) || len(web.asked) != 0 {
		t.Errorf("a program ran (%v) or a request was made: %v", err, web.asked)
	}
}

// --config and --target are no command's flags: a bad command line, before the box file named beside them is read.
func TestARemovedFlagIsABadCommandLineBeforeAnythingIsRead(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "central.toml")
	for _, args := range [][]string{
		{"start", "--config", "factory.toml"}, {"start", "--target", "main"}, {"start", "--product", "example-product", "--target", "main"},
		{"stop", "--config", "factory.toml"}, {"status", "--config", "factory.toml"}, {"set-up", "--config", "factory.toml"}, {"set-up", "--target", "main"},
		{"settings", "set", "A=1", "--config", "factory.toml"}, {"secrets", "push", "--config", "factory.toml"}, {"box", "push", "--config", "factory.toml"},
		{"dev-pod-settings", "--config", "factory.toml"},
	} {
		if args[0] != "set-up" {
			args = append(args, "--box", missing)
		}
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != exitUsage || out.Len() != 0 || !strings.Contains(errs.String(), " takes ") || !strings.Contains(errs.String(), "usage:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errs.String())
		}
	}
}

// A box with neither a central Droplet's copy of its box file nor a product box's note is left as it is.
func TestASetUpThatFindsNeitherFileChangesNothing(t *testing.T) {
	host := settest.New()
	deps := setUpDeps{Getenv: emptyEnv, Host: func(io.Writer) setup.Host { return host }}
	err := setUpCommand(nil, io.Discard, deps)
	if err == nil || !strings.Contains(err.Error(), cibox.BoxCopy) || !strings.Contains(err.Error(), cibox.ProductCopy) || len(host.Events) != 0 {
		t.Errorf("%v after %d effects", err, len(host.Events))
	}
}

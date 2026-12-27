package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

func emptyEnv(string) string { return "" }

// The set-up is root's: anyone else is refused before a file or a user is touched, and a failed set-up says so in its own line and the
// exit status is 1 whatever the cause.
func TestTheSetUpIsRootsAndSaysItsFailureInItsOwnLine(t *testing.T) {
	t.Chdir(t.TempDir())
	host := settest.New()
	host.Files[cibox.BoxCopy] = &settest.File{Data: []byte(boxtest.CentralText), Mode: 0o600}
	deps := setUpDeps{Getenv: emptyEnv, Host: func(io.Writer) setup.Host { return host },
		Fetcher: func(*cibox.Box, func(string) string) (setup.Fetcher, error) { return &settest.Fetch{}, nil }}

	deps.Euid = 1000
	if err := setUpCommand(nil, io.Discard, deps); err == nil || !strings.Contains(err.Error(), "root's one-shot") || len(host.Events) != 0 {
		t.Errorf("a user's set-up gave %v after %d effects", err, len(host.Events))
	}
	deps.Euid = 0
	var out bytes.Buffer
	if err := setUpCommand([]string{"--trial"}, &out, deps); !errors.Is(err, errReported) || !strings.HasPrefix(out.String(), "provision failed: the pinned landing could not be installed") {
		t.Errorf("a failed set-up gave %v and said %q", err, out.String())
	}
	if code := run([]string{"set-up", "--nonsense"}, io.Discard, io.Discard); code != exitUsage {
		t.Errorf("a bad command line exits %d", code)
	}
}

// The programs are fetched with no HOME in the environment, as a service gives it: the cache is root's own.
func TestTheProgramsAreFetchedWithNoHome(t *testing.T) {
	root := t.TempDir()
	pin := filepath.Join(root, filepath.FromSlash(launcher.PinFile))
	if err := os.MkdirAll(filepath.Dir(pin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pin, []byte(`{"suite":"v1","tools":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	box, err := cibox.CentralBox(boxtest.CentralText, "central.toml", root)
	if err != nil {
		t.Fatal(err)
	}
	fetch, err := pinnedFetcher(box, emptyEnv)
	if err != nil {
		t.Fatalf("with no HOME: %v", err)
	}
	if got := fetch.(setup.Pinned).Cache; got != "/root/.cache/efiongs-fomo/suites" {
		t.Errorf("the cache is %q", got)
	}
}

// On a box that has its copy of a box file the set-up reads that alone: no factory.toml, the Factory's own users, and no --config.
func TestTheSetUpReadsOnlyTheBoxsCopyOfItsBoxFile(t *testing.T) {
	t.Chdir(t.TempDir())
	host := settest.New()
	host.Files[cibox.BoxCopy] = &settest.File{Data: []byte(boxtest.CentralText), Mode: 0o600}
	deps := setUpDeps{Getenv: emptyEnv, Host: func(io.Writer) setup.Host { return host },
		Fetcher: func(*cibox.Box, func(string) string) (setup.Fetcher, error) { return &settest.Fetch{}, nil }}

	if err := setUpCommand([]string{"--config", "factory.toml"}, io.Discard, deps); err == nil || !strings.Contains(err.Error(), "give no --config") || len(host.Events) != 0 {
		t.Errorf("with --config: %v after %d effects", err, len(host.Events))
	}
	var out bytes.Buffer
	if err := setUpCommand(nil, &out, deps); !errors.Is(err, errReported) || !strings.HasPrefix(out.String(), "provision failed: the pinned landing could not be installed") {
		t.Errorf("the set-up gave %v and said %q", err, out.String())
	}
	if made := strings.Join(host.Commands(), "\n"); !strings.Contains(made, "useradd --system --home-dir /srv/factory --shell /usr/sbin/nologin factory") {
		t.Errorf("the set-up ran:\n%s", made)
	}
}

// A central Droplet's provisioning that stops before its set-up says why.
func TestACentralProvisioningThatFailsSaysWhy(t *testing.T) {
	host := settest.New()
	host.Files[cibox.BoxCopy] = &settest.File{Data: []byte(boxtest.CentralText), Mode: 0o600}
	host.Answer = func(argv []string) (int, string, bool) {
		return 1, "no release", strings.Contains(strings.Join(argv, " "), "fomo-agents install")
	}
	var out bytes.Buffer
	deps := setUpDeps{Getenv: emptyEnv, Host: func(io.Writer) setup.Host { return host }}
	if err := provisionCommand(nil, &out, deps); !errors.Is(err, errReported) || !strings.HasPrefix(out.String(), "provision failed: the Factory's release was not placed") {
		t.Errorf("%v, said %q", err, out.String())
	}
}

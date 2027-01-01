package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/sops/sopstest"
)

type testServer struct{ name string }

func (s testServer) Status(context.Context) (tailnet.Status, error) {
	return tailnet.Status{Peer: map[string]tailnet.Peer{s.name: {HostName: s.name, DNSName: s.name + ".tail.test.", Online: true, TailscaleIPs: []string{"100.64.0.7"}}}}, nil
}

func (s testServer) Run(context.Context, string, string, []byte, time.Duration) (remote.Result, error) {
	return remote.Result{Output: "prefix = \"x-\"\n[broker]\nlisten = \"100.64.0.7:4222\"\nurl = \"nats://100.64.0.7:4222\"\ncredentials_file = \"/etc/pod-pool/pool.json\"\n"}, nil
}

// Claim: an empty computer goes from set-up to add to set-up and has every file, through the command itself, with a real
// checkout of the ops repository and the pinned sops; status then finds nothing missing.
func TestAnEmptyComputerIsFilledByTheCommands(t *testing.T) {
	const mark = "sekrit"
	sops := sopstest.Program(t)
	work := t.TempDir()
	t.Chdir(work) // no checkout's .env says who is asking
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recovery, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	origin, first, second := filepath.Join(work, "origin.git"), filepath.Join(work, "first"), filepath.Join(work, "second")
	git(work, "init", "-q", "--bare", "-b", "main", origin)
	git(work, "clone", "-q", origin, first)
	write(filepath.Join(first, "box.toml"), boxtest.CentralText)
	write(filepath.Join(first, "rights.toml"), "recovery = \""+recovery.Recipient().String()+"\"\n")
	push := func() {
		t.Helper()
		git(first, "add", "-A")
		git(first, "commit", "-qm", "change")
		git(first, "push", "-q", "origin", "HEAD:main")
	}
	push()

	keep := realComputer
	t.Cleanup(func() { realComputer = keep })
	realComputer = computerOutside{
		Tailnet: testServer{"example-factory"}, SSH: testServer{"example-factory"},
		Fetch: func(url string) ([]byte, error) {
			if strings.Contains(url, "getsops/sops") {
				return sops, nil
			}
			return nil, errors.New("no network in a test")
		},
		Hidden: func(string) ([]byte, error) { return nil, errors.New("no terminal") },
	}
	for _, name := range []string{"FOMO_IDENTITY", "SECRETS_FILES", "SETTINGS_FILE"} {
		t.Setenv(name, "")
	}
	var shown strings.Builder
	// on runs a command on the computer whose home folder is home.
	on := func(home string, args ...string) string {
		t.Helper()
		for name, dir := range map[string]string{"HOME": home, "USERPROFILE": home, "LOCALAPPDATA": filepath.Join(home, "local"),
			"APPDATA": filepath.Join(home, "roaming"), "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache")} {
			t.Setenv(name, dir)
		}
		var out, errs bytes.Buffer
		if code := run(append([]string{"computer"}, args...), &out, &errs); code != 0 {
			t.Fatalf("computer %s: exit %d\n%s%s", args[0], code, out.String(), errs.String())
		}
		t.Log("computer " + strings.Join(args[:1], " ") + ":\n" + out.String())
		shown.WriteString(out.String() + errs.String())
		return out.String()
	}
	addLine := func(out string) []string {
		t.Helper()
		m := regexp.MustCompile(`(?m)^ci-box computer add (.*)$`).FindStringSubmatch(out)
		if m == nil {
			t.Fatal(out)
		}
		words := regexp.MustCompile(`"[^"]*"|\S+`).FindAllString(m[1], -1)
		for i := range words {
			words[i] = strings.Trim(words[i], `"`)
		}
		return words
	}
	base := func(home string) string {
		t.Helper()
		dir, err := cibox.Where{Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}.System().Base()
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}

	mac, pc := filepath.Join(work, "mac"), filepath.Join(work, "pc")
	box := filepath.Join(first, "box.toml")
	line := addLine(on(mac, "set-up", "--name", "mac", "--box", box))
	on(mac, append(append([]string{"add"}, line...), "--box", box)...)
	write(filepath.Join(base(mac), "secrets", "secrets.env"), "SHARED_TOKEN="+mark+"-shared\n")
	write(filepath.Join(base(mac), "keys", "app.pem"), mark+"-app\n")
	write(filepath.Join(base(mac), "secrets", "settings.env"), "APP_KEY_FILE="+filepath.Join(base(mac), "keys", "app.pem")+"\n")
	on(mac, "import", "--plain", "all")
	push()

	git(work, "clone", "-q", origin, second)
	line = addLine(on(pc, "set-up", "--name", "pc", "--box", filepath.Join(second, "box.toml")))
	on(mac, append([]string{"add"}, line...)...)
	push()
	git(second, "pull", "-q")
	// The first set-up left the pointer, so no --box.
	on(pc, "set-up", "--name", "pc")
	for file, want := range map[string]string{
		filepath.Join(base(pc), "secrets", "secrets.env"):  "SHARED_TOKEN=" + mark + "-shared\n",
		filepath.Join(base(pc), "secrets", "settings.env"): "APP_KEY_FILE=" + filepath.Join(base(pc), "keys", "app.pem") + "\n",
		filepath.Join(base(pc), "keys", "app.pem"):         mark + "-app\n",
	} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: %v, not as wanted", file, err)
		}
	}
	if status := on(pc, "status"); !strings.Contains(status, "nothing is missing and nothing differs") {
		t.Error(status)
	}
	on(pc, "check", second)
	if strings.Count(shown.String(), "acting as the owner") < 5 {
		t.Error("a command that writes did not say whom it acts as")
	}
	if strings.Contains(shown.String(), mark) {
		t.Error("a command showed a value")
	}
}

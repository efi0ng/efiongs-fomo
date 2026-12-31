package enroll_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nkeys"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/enroll"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

const serverPool = `prefix = "x-"
[broker]
listen = "100.64.0.7:4222"
url = "nats://100.64.0.7:4222"
credentials_file = "/etc/pod-pool/pool.json"
`

type server struct{ name string }

func (s server) Status(context.Context) (tailnet.Status, error) {
	return tailnet.Status{Peer: map[string]tailnet.Peer{s.name: {HostName: s.name, Online: true, TailscaleIPs: []string{"100.64.0.7"}}}}, nil
}

func (s server) Run(context.Context, string, string, []byte, time.Duration) (remote.Result, error) {
	return remote.Result{Output: serverPool}, nil
}

// Claim: set-up makes the keys once, shows only their public halves, leaves the login files as they are and writes the
// computer's files of the running server; the line it prints lists the computer; a private key given by mistake is not
// repeated.
func TestSetUpShowsOnlyPublicKeysAndItsLineListsTheComputer(t *testing.T) {
	box := boxtest.Central(t)
	home := t.TempDir()
	where := cibox.Where{Root: box.Root, Home: home, GOOS: runtime.GOOS, Environ: []string{"LOCALAPPDATA=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config")}}
	folder := box.Credentials(where)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"user":"agent","password":"sentinel"}`)
	if err := os.WriteFile(filepath.Join(folder, "agent.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := server{box.Droplet.Name}
	d := enroll.Deps{Box: box, Where: where, Tailnet: s, SSH: s, Out: &out, DevPods: func() (string, error) { return "machine.toml", nil }}
	if err := enroll.SetUp(context.Background(), d, "laptop"); err != nil {
		t.Fatal(err, out.String())
	}
	first := out.String()
	out.Reset()
	if err := enroll.SetUp(context.Background(), d, "laptop"); err != nil || out.String() != first {
		t.Errorf("a second set-up: %v\n%s\nthen\n%s", err, first, out.String())
	}
	var private []string
	for _, account := range computers.Accounts {
		seed, err := os.ReadFile(brokerlogin.KeyFile(filepath.Join(folder, account+".json")))
		if err != nil {
			t.Fatal(err)
		}
		kp, err := nkeys.FromSeed(seed)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := kp.PrivateKey()
		private = append(private, string(seed), string(raw))
	}
	ssh, err := os.ReadFile(filepath.Join(folder, computers.SSHKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	private = append(private, strings.Split(string(ssh), "\n")[1])
	for _, secret := range append(private, "sentinel") {
		if strings.Contains(first, secret) {
			t.Fatal("set-up showed a private key or a password")
		}
	}
	if now, _ := os.ReadFile(filepath.Join(folder, "agent.json")); !bytes.Equal(now, old) {
		t.Error("the login file was changed")
	}
	at := filepath.ToSlash(folder)
	for file, want := range map[string]string{"pod-pool.toml": `credentials_file = "` + at + `/monitor.json"`, "cistore.toml": `driver_credentials = "` + at + `/driver.json"`} {
		text, _ := os.ReadFile(filepath.Join(folder, file))
		if !strings.Contains(string(text), want) || !strings.Contains(string(text), `"nats://100.64.0.7:4222"`) {
			t.Errorf("%s:\n%s", file, text)
		}
	}

	line := regexp.MustCompile(`(?m)^ci-box computer add (.*)$`).FindStringSubmatch(first)
	if line == nil {
		t.Fatal(first)
	}
	words := regexp.MustCompile(`"[^"]*"|\S+`).FindAllString(line[1], -1)
	for i := range words {
		words[i] = strings.Trim(words[i], `"`)
	}
	if err := enroll.Add(d, words); err != nil {
		t.Fatal(err, out.String())
	}
	list, _, err := computers.Read(filepath.Join(box.Root, computers.FileName))
	if err != nil || len(list) != 1 || list[0].Name != "laptop" {
		t.Fatalf("the list: %+v, %v", list, err)
	}
	out.Reset()
	words[1] = "agent=" + private[0]
	if err := enroll.Add(d, words); !errors.Is(err, enroll.ErrRefused) || strings.Contains(out.String(), private[0]) {
		t.Errorf("a private key in place of a public one: %v: %s", err, out.String())
	}
}

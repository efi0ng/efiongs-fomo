package enroll_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/nats-io/nkeys"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/enroll"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/fill"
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

type server struct {
	name, pool string // pool is the server's pool file, serverPool when ""
}

func (s server) Status(context.Context) (tailnet.Status, error) {
	return tailnet.Status{Peer: map[string]tailnet.Peer{s.name: {HostName: s.name, DNSName: s.name + ".tail.test.", Online: true, TailscaleIPs: []string{"100.64.0.7"}}}}, nil
}

func (s server) Run(context.Context, string, string, []byte, time.Duration) (remote.Result, error) {
	return remote.Result{Output: cmp.Or(s.pool, serverPool)}, nil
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
	s := server{name: box.Droplet.Name}
	d := enroll.Deps{Box: box, Where: where, Tailnet: s, SSH: s, Out: &out, DevPods: func() (string, error) { return "machine.toml", nil }}
	if err := enroll.SetUp(context.Background(), d, fill.Options{Name: "laptop"}); err != nil {
		t.Fatal(err, out.String())
	}
	first := out.String()
	out.Reset()
	if err := enroll.SetUp(context.Background(), d, fill.Options{Name: "laptop"}); err != nil || out.String() != first {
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
		if !strings.Contains(string(text), want) || !strings.Contains(string(text), `"nats://example-factory.tail.test:4222"`) { // the server's name, though its own file holds a number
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
	if err := enroll.Add(context.Background(), d, words); err != nil {
		t.Fatal(err, out.String())
	}
	list, _, err := computers.Read(filepath.Join(box.Root, computers.FileName))
	if err != nil || len(list) != 1 || list[0].Name != "laptop" {
		t.Fatalf("the list: %+v, %v", list, err)
	}
	// The same again changes nothing; other keys replace, and an age key stays; a setting of a newer release is never dropped.
	file := filepath.Join(box.Root, computers.FileName)
	// The line carries the computer's age key; a later line without one keeps it.
	listedAge := `age = "` + strings.TrimPrefix(words[len(words)-1], "age=") + `"`
	add := func(words []string, say string) string {
		t.Helper()
		out.Reset()
		if err := enroll.Add(context.Background(), d, words); (err != nil) != strings.Contains(say, "nothing was written") || !strings.Contains(out.String(), say) {
			t.Errorf("add: %v: %s", err, out.String())
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	write := func(more string) {
		t.Helper()
		text, _ := os.ReadFile(file)
		if err := os.WriteFile(file, append(text, more+"\n"...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if text := add(words, "unchanged"); !strings.Contains(text, listedAge) {
		t.Error("the age key is not listed: " + text)
	}
	other := slices.Clone(words[:len(words)-1])
	for i, account := range computers.Accounts {
		kp, _ := nkeys.CreateUser()
		public, _ := kp.PublicKey()
		other[i+1] = account + "=" + public
	}
	if text := add(other, "REPLACED"); !strings.Contains(text, listedAge) {
		t.Error("adding dropped the age key: " + text)
	}
	// An age key added to a listed computer replaces nothing, and is not said to.
	made, err := computers.MakeKeys(t.TempDir(), "desk")
	if err != nil {
		t.Fatal(err)
	}
	desk := []string{made.Name}
	for _, account := range computers.Accounts {
		desk = append(desk, account+"="+*made.Key(account))
	}
	desk = append(desk, "ssh="+made.SSH)
	add(desk, "desk added to ")
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	add(append(slices.Clone(desk), "age="+identity.Recipient().String()), "with these keys and no age key, which is added: no key is replaced")
	if strings.Contains(out.String(), "REPLACED") {
		t.Error("only an age key was added: " + out.String())
	}
	write(`newer = "setting"`)
	if text := add(words, "nothing was written"); !strings.Contains(text, `newer = "setting"`) {
		t.Error("rewriting dropped a newer setting")
	}
	// An address with a login in it is neither shown nor kept, and nothing is written.
	out.Reset()
	d.Tailnet, d.SSH = s, server{name: s.name, pool: strings.Replace(serverPool, "nats://", "nats://sentinel-token@", 1)}
	before, _ := os.ReadFile(filepath.Join(folder, "pod-pool.toml"))
	err = enroll.SetUp(context.Background(), d, fill.Options{Name: "laptop"})
	after, _ := os.ReadFile(filepath.Join(folder, "pod-pool.toml"))
	if err == nil || strings.Contains(out.String(), "sentinel-token") || !bytes.Equal(before, after) {
		t.Errorf("a login in the broker's address: %v: %s", err, out.String())
	}
	out.Reset()
	words[1] = "agent=" + private[0]
	if err := enroll.Add(context.Background(), d, words); !errors.Is(err, enroll.ErrRefused) || strings.Contains(out.String(), private[0]) {
		t.Errorf("a private key in place of a public one: %v: %s", err, out.String())
	}
}

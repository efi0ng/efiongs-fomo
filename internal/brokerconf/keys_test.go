package brokerconf_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nkeys"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

// Claim: each service and product box signs in with its file's key, the config holds no password and no private key, and
// a push keeps every key.
func TestEveryLoginIsAKeyThatSignsInAndAPushKeeps(t *testing.T) {
	b := pool.Broker{Listen: "127.0.0.1:-1", StoreDir: t.TempDir()}
	one, _ := computer(t, "one")
	list := computers.List{one}
	keyDir := t.TempDir()
	if err := brokerconf.WriteFor(keyDir, b, nil, brokerconf.Made{Computers: list, Boxes: []string{"box-a"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(keyDir, brokerconf.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	keys := string(data)
	has, err := server.ProcessConfigFile(filepath.Join(keyDir, brokerconf.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}

	if regexp.MustCompile(`password|\bS[AU][A-Z2-7]{50,}`).MatchString(keys) {
		t.Error("the config holds a password or a private key")
	}

	files := []string{brokerconf.PoolCred, brokerconf.AgentCred, brokerconf.MonitorCred, brokerconf.ServeCred, brokerconf.DriverCred, brokerconf.JobsCred,
		brokerconf.CallerCred, brokerconf.NeedsYouCred, brokerconf.OwnerCred}
	for _, file := range brokerconf.BoxFiles {
		files = append(files, filepath.Join(brokerconf.BoxDir, "box-a", file))
	}
	if len(has.Users) != 0 || len(has.Nkeys) != len(files)+1+len(computers.Accounts) {
		t.Fatalf("%d passwords and %d keys for %d logins", len(has.Users), len(has.Nkeys), len(files))
	}
	srv := pooltest.Server(t, filepath.Join(keyDir, brokerconf.ConfigFile))
	for _, file := range files {
		login, err := brokerlogin.Load(filepath.Join(keyDir, file))
		if err != nil || login.Seed == "" {
			t.Fatalf("%s is not a key's file: %v", file, err)
		}
		nc, err := login.Connect(srv.ClientURL())
		if err != nil {
			t.Errorf("%s does not sign in: %v", file, err)
			continue
		}
		nc.Close()
		pair, err := nkeys.FromSeed([]byte(login.Seed))
		if err != nil {
			t.Fatal(file, err)
		}
		public, _ := pair.PublicKey()
		if !regexp.MustCompile(`(?m)^# login ` + login.User + ` ` + public + `$`).MatchString(keys) {
			t.Errorf("%s: its key is not in the config under its user name", file)
		}
	}

	for _, pushed := range []computers.List{nil, list} {
		text, err := brokerconf.Rewrite(keys, b, pushed)
		if err != nil {
			t.Fatal(err)
		}
		if keys, err = brokerconf.Rewrite(text, b, list); err != nil {
			t.Fatal(err)
		}
	}
	if now, err := os.ReadFile(filepath.Join(keyDir, brokerconf.ConfigFile)); err != nil || keys != string(now) {
		t.Errorf("two pushes did not keep every key (%v)", err)
	}
}

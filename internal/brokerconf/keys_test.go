package brokerconf_test

import (
	"os"
	"path/filepath"
	"reflect"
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

// Claim: with keys chosen each service and product box has the account and the very permissions its password had, signs
// in with the file it had, and the config holds no password and no private key; a push keeps every key. Unchosen, the
// broker takes passwords as before.
func TestAKeyInPlaceOfEachPasswordKeepsWhatEveryLoginMayDo(t *testing.T) {
	b := pool.Broker{Listen: "127.0.0.1:-1", StoreDir: t.TempDir()}
	one, _ := computer(t, "one")
	list := computers.List{one}
	write := func(keys bool) (dir, text string) {
		dir = t.TempDir()
		if err := brokerconf.WriteFor(dir, b, nil, brokerconf.Made{Computers: list, Keys: keys, Boxes: []string{"box-a"}}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, brokerconf.ConfigFile))
		if err != nil {
			t.Fatal(err)
		}
		return dir, string(data)
	}
	parse := func(dir string) *server.Options {
		opts, err := server.ProcessConfigFile(filepath.Join(dir, brokerconf.ConfigFile))
		if err != nil {
			t.Fatal(err)
		}
		return opts
	}
	passwordDir, passwords := write(false)
	keyDir, keys := write(true)

	if regexp.MustCompile(`password|\bS[AU][A-Z2-7]{50,}`).MatchString(keys) {
		t.Error("the config with keys holds a password or a private key")
	}
	if !regexp.MustCompile(`user: "pool", password: "[0-9a-f]+"`).MatchString(passwords) || len(parse(passwordDir).Nkeys) != 4 {
		t.Error("with keys unchosen the logins are not passwords as before")
	}
	if _, err := os.Stat(filepath.Join(passwordDir, brokerconf.IdleCred)); err == nil {
		t.Error("with keys unchosen there is a login more than before")
	}

	files := []string{brokerconf.PoolCred, brokerconf.AgentCred, brokerconf.MonitorCred, brokerconf.ServeCred, brokerconf.DriverCred, brokerconf.JobsCred,
		brokerconf.CallerCred, brokerconf.NeedsYouCred, brokerconf.OwnerCred}
	for _, file := range brokerconf.BoxFiles {
		files = append(files, filepath.Join(brokerconf.BoxDir, "box-a", file))
	}
	had, has := parse(passwordDir), parse(keyDir)
	if len(has.Users) != 0 || len(has.Nkeys) != len(files)+1+len(computers.Accounts) {
		t.Fatalf("%d passwords and %d keys for %d logins", len(has.Users), len(has.Nkeys), len(files))
	}
	srv := pooltest.Server(t, filepath.Join(keyDir, brokerconf.ConfigFile))
	for _, file := range files {
		login, err := brokerlogin.Load(filepath.Join(keyDir, file))
		if err != nil || login.Password != "" || login.Seed == "" {
			t.Fatalf("%s is not a key's file: %v", file, err)
		}
		before, err := brokerlogin.Load(filepath.Join(passwordDir, file))
		if err != nil || before.User != login.User {
			t.Fatalf("%s: the user name changed: %q, %q (%v)", file, before.User, login.User, err)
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
		var found bool
		for _, k := range has.Nkeys {
			if k.Nkey != public {
				continue
			}
			found = true
			for _, u := range had.Users {
				if u.Username == login.User && (u.Account.Name != k.Account.Name || !reflect.DeepEqual(u.Permissions, k.Permissions)) {
					t.Errorf("%s: account %s with %+v, its password was in %s with %+v", file, k.Account.Name, k.Permissions, u.Account.Name, u.Permissions)
				}
			}
		}
		if !found {
			t.Errorf("%s: its key is not in the config", file)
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

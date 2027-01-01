package brokerconf_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

// computer makes a computer's keys in a folder of its own, which holds no password.
func computer(t *testing.T, name string) (computers.Computer, string) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), name)
	c, err := computers.MakeKeys(folder, name)
	if err != nil {
		t.Fatal(err)
	}
	return c, folder
}

// Claim: a computer's key has its account's own rights and no more, in every account; two computers sign in, an unknown
// one and a removed one are refused; the services' own logins stay; a rewrite keeps every login, the issuer and the product boxes.
func TestAComputersKeyHasItsAccountsRightsAndNoMore(t *testing.T) {
	dir := t.TempDir()
	b := pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}
	if err := brokerconf.Write(dir, b, nil, "box-a"); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(dir, brokerconf.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	one, oneFolder := computer(t, "one")
	two, twoFolder := computer(t, "two")
	_, unknownFolder := computer(t, "unknown")

	rewrite := func(old string, list computers.List) (string, *server.Server) {
		t.Helper()
		text, err := brokerconf.Rewrite(old, b, list)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), brokerconf.ConfigFile)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		opts, err := server.ProcessConfigFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// Every key user stands for one account's login: the same account, the very same permissions.
		logins := map[string]*server.NkeyUser{}
		named := map[string]string{} // the public key of each of the config's own logins, by the login's name
		for _, m := range regexp.MustCompile(`(?m)^# login (\S+) (\S+)$`).FindAllStringSubmatch(text, -1) {
			named[m[2]] = m[1]
		}
		for _, k := range opts.Nkeys {
			if name, own := named[k.Nkey]; own {
				logins[k.Account.Name+"/"+name] = k
			}
		}
		stands := map[string]string{"agent": "AGENT/agent", "monitor": "MONITOR/monitor", "owner": "OWNER/owner", "driver": "CISTORE_JOBS/driver"}
		if len(opts.Nkeys) != len(named)+4*len(list) {
			t.Fatalf("%d key users for %d logins and %d computers", len(opts.Nkeys), len(named), len(list))
		}
		for _, c := range list {
			for account, login := range stands {
				var found bool
				for _, k := range opts.Nkeys {
					if k.Nkey != *c.Key(account) {
						continue
					}
					found = true
					want := logins[login]
					if k.Account.Name != want.Account.Name || !reflect.DeepEqual(k.Permissions, want.Permissions) {
						t.Errorf("%s's %s key: account %s with %+v, its login is in %s with %+v", c.Name, account, k.Account.Name, k.Permissions, want.Account.Name, want.Permissions)
					}
				}
				if !found {
					t.Errorf("%s's %s key is not in the config", c.Name, account)
				}
			}
		}
		srv := pooltest.Server(t, file)
		pooltest.Refuses(t, srv, pooltest.Key(t, filepath.Join(dir, brokerconf.ServeCred)))
		return text, srv
	}
	signIn := func(srv *server.Server, folder, account string, options ...nats.Option) (*nats.Conn, error) {
		t.Helper()
		login, err := brokerlogin.Load(filepath.Join(folder, account+".json"))
		if err != nil {
			t.Fatal(err)
		}
		nc, err := login.Connect(srv.ClientURL(), options...)
		if err == nil {
			t.Cleanup(nc.Close)
		}
		return nc, err
	}

	both, srv := rewrite(string(written), computers.List{one, two})
	for _, folder := range []string{oneFolder, twoFolder} {
		for _, account := range computers.Accounts {
			if _, err := signIn(srv, folder, account); err != nil {
				t.Errorf("a listed computer's %s key: %v", account, err)
			}
		}
	}
	for _, account := range computers.Accounts {
		if _, err := signIn(srv, unknownFolder, account); err == nil {
			t.Errorf("an unlisted computer's %s key signed in", account)
		}
		if _, err := signIn(srv, dir, account); err != nil {
			t.Errorf("the %s login beside the computers' keys: %v", account, err)
		}
	}
	// The one thing an agent must never do, tried: answer models.login.
	denied := make(chan error, 4)
	agent, err := signIn(srv, oneFolder, "agent", nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) { denied <- err }))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.SubscribeSync(modellogin.Subject); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-denied:
		if !strings.Contains(err.Error(), "Permissions Violation") {
			t.Errorf("the agent's key subscribing %s: %v", modellogin.Subject, err)
		}
	case <-time.After(5 * time.Second):
		t.Error("an agent's key may answer models.login")
	}

	less, srv := rewrite(both, computers.List{one})
	if _, err := signIn(srv, twoFolder, "agent"); err == nil {
		t.Error("a removed computer signed in")
	}
	if _, err := signIn(srv, oneFolder, "agent"); err != nil {
		t.Errorf("the other computer after the removal: %v", err)
	}
	if strings.Contains(less, two.Agent) {
		t.Error("the removed computer's key is still in the config")
	}
	back, err := brokerconf.Rewrite(less, b, nil)
	if err != nil || back != string(written) {
		t.Errorf("a rewrite for no computers is not the config as it was written: %v", err)
	}
	if _, err := brokerconf.Rewrite(fmt.Sprintf("%.100s", both), b, nil); err == nil {
		t.Error("a config that lacks its logins was rewritten")
	}
}

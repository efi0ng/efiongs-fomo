package brokerlogin_test

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// Claim: a computer whose key the broker does not take yet signs in with its password, the broker knowing other keys or
// none; a connection made with a key that the broker stops taking ends closed, and the next dial uses the password.
func TestThePasswordServesUntilTheBrokerTakesTheKey(t *testing.T) {
	dir := t.TempDir()
	b := pool.Broker{Listen: "127.0.0.1:" + strconv.Itoa(freePort(t)), StoreDir: filepath.Join(dir, "js")}
	mine, err := computers.MakeKeys(dir, "mine")
	if err != nil {
		t.Fatal(err)
	}
	other, err := computers.MakeKeys(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	if err := brokerconf.Write(dir, b, nil); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, brokerconf.ConfigFile)
	old, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var srv *server.Server
	serve := func(list computers.List) {
		t.Helper()
		if srv != nil {
			srv.Shutdown()
			srv.WaitForShutdown()
		}
		text, err := brokerconf.Rewrite(string(old), b, list)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		srv = pooltest.Server(t, config)
	}
	refuses := func() {
		t.Helper()
		creds, err := brokerconf.LoadCredentials(filepath.Join(dir, brokerconf.ServeCred))
		if err != nil {
			t.Fatal(err)
		}
		pooltest.Refuses(t, srv, creds.User, creds.Password)
	}
	signedInAs := func(nc *nats.Conn) string {
		t.Helper()
		z, err := srv.Connz(&server.ConnzOptions{Username: true})
		if err != nil {
			t.Fatal(err)
		}
		id, err := nc.GetClientID()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range z.Conns {
			if c.Cid == id {
				return c.AuthorizedUser
			}
		}
		return ""
	}
	login, err := brokerlogin.Load(filepath.Join(dir, brokerconf.AgentCred))
	if err != nil {
		t.Fatal(err)
	}
	dial := func(want string, options ...nats.Option) *nats.Conn {
		t.Helper()
		nc, err := login.Connect(srv.ClientURL(), options...)
		if err != nil {
			t.Fatalf("expected to sign in as %s: %v", want, err)
		}
		t.Cleanup(nc.Close)
		if got := signedInAs(nc); got != want {
			t.Errorf("signed in as %s, want %s", got, want)
		}
		return nc
	}

	serve(nil) // no key at all: the broker sends nothing to sign
	dial("agent")
	serve(computers.List{other}) // it knows keys, not this one, and nothing answers its question
	dial("agent")
	refuses()
	dial("agent")
	// The monitor's answering connection retries a failed first connect in the background, where a refusal is not seen.
	closings := make(chan struct{}, 4)
	retrying := dial("agent", nats.RetryOnFailedConnect(true), nats.ClosedHandler(func(*nats.Conn) { closings <- struct{}{} }))
	retrying.Close()
	<-closings
	select {
	case <-closings:
		t.Error("the refused first try told the caller's closed handler as well")
	case <-time.After(200 * time.Millisecond):
	}

	serve(computers.List{mine})
	for name, after := range map[string]computers.List{"a broker that lost the key": {other}, "a broker with no keys": nil} {
		serve(computers.List{mine})
		closed := make(chan struct{})
		dial(mine.Agent, nats.MaxReconnects(-1), nats.ReconnectWait(50*time.Millisecond), nats.ClosedHandler(func(*nats.Conn) { close(closed) }),
			nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}))
		serve(after)
		refuses()
		select {
		case <-closed:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: the connection made with the key was never closed, so its holder never dials with the password", name)
		}
		dial("agent")
	}
}

// Claim: every sign-in to the broker with a login goes through this package, so each takes a key where there is one.
func TestNoProgramSignsInToTheBrokerItself(t *testing.T) {
	own := regexp.MustCompile(`nats\.(UserInfo|UserInfoHandler|Nkey|NkeyOptionFromSeed|UserCredentials|UserJWT)\b`)
	root := filepath.Join("..", "..")
	read := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "tmp" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/brokerlogin/") || strings.HasPrefix(rel, "internal/pool/pooltest/") {
			return nil
		}
		read++
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if found := own.Find(text); found != nil {
			t.Errorf("%s signs in with %s: use brokerlogin.Login.Connect", rel, found)
		}
		return nil
	})
	if err != nil || read < 100 {
		t.Fatalf("read %d files: %v", read, err)
	}
}

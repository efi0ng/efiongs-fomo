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

// Claim: a credentials file that holds a password and no key is refused, and the refusal says what to do and shows no
// value; a connection made with a key that the broker stops taking, or that reaches a broker which asks for no
// signature, ends closed, so its holder dials anew.
func TestAPasswordIsRefusedAndADroppedKeyCloses(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"user":"agent","password":"value-marker"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := brokerlogin.Load(old); err == nil || !strings.Contains(err.Error(), "`ci-box computer set-up`") || strings.Contains(err.Error(), "value-marker") {
		t.Errorf("a file with a password alone: %v", err)
	}

	address := "127.0.0.1:" + strconv.Itoa(freePort(t))
	b := pool.Broker{Listen: address, StoreDir: filepath.Join(dir, "js")}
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
	written, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var srv *server.Server
	stop := func() {
		if srv != nil {
			srv.Shutdown()
			srv.WaitForShutdown()
		}
	}
	serve := func(list computers.List) {
		t.Helper()
		stop()
		text, err := brokerconf.Rewrite(string(written), b, list)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		srv = pooltest.Server(t, config)
	}
	login, err := brokerlogin.Load(filepath.Join(dir, brokerconf.AgentCred))
	if err != nil {
		t.Fatal(err)
	}
	unsigned := filepath.Join(dir, "unsigned.conf")
	if err := os.WriteFile(unsigned, []byte("listen: "+address+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, after := range map[string]func(){
		"a broker that lost the key": func() {
			serve(computers.List{other})
			// serve's own sign-in: without it the refusal reads as a timeout.
			pooltest.Refuses(t, srv, pooltest.Key(t, filepath.Join(dir, brokerconf.ServeCred)))
		},
		"a broker that asks for no signature": func() { stop(); srv = pooltest.Server(t, unsigned) },
	} {
		serve(computers.List{mine})
		closed := make(chan struct{})
		nc, err := login.Connect(srv.ClientURL(), nats.MaxReconnects(-1), nats.ReconnectWait(50*time.Millisecond),
			nats.ClosedHandler(func(*nats.Conn) { close(closed) }), nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}))
		if err != nil {
			t.Fatal(name, err)
		}
		t.Cleanup(nc.Close)
		after()
		select {
		case <-closed:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: the connection made with the key was never closed, so its holder never dials anew", name)
		}
	}
}

// Claim: every sign-in to the broker with a login goes through this package, so each is made with a key.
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

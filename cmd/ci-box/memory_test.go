package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

// `memory` prints one JSON line with the clock's time (or the one it is given) and nothing else; a stray word is a bad command line.
func TestTheMemoryCommandPrintsOneLine(t *testing.T) {
	proc := filepath.Join(t.TempDir(), "proc")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "loadavg"), []byte("1.50 1 1 1/2 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Unix(1796000123, 0) }
	var out bytes.Buffer
	none := memory.Sender{CentralCopy: filepath.Join(proc, "none"), ProductCopy: filepath.Join(proc, "none")}
	if err := memoryCommand([]string{"--proc", proc, "--passwd", filepath.Join(proc, "none")}, &out, &out, clock, none); err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil || strings.Count(out.String(), "\n") != 1 || line["t"] != float64(1796000123) || line["load1"] != 1.5 {
		t.Errorf("the output is %q (%v)", out.String(), err)
	}
	if err := memoryCommand([]string{"stray"}, &out, &out, clock, none); err == nil {
		t.Error("a stray word was accepted")
	}
}

// Claim: the line is printed and the command ends well, with one short reason, when the send is impossible, refused or
// unanswered; a box with neither a central Droplet's copy nor a product box's sends nothing and says nothing.
func TestTheLineIsPrintedAndTheUnitEndsWellWhateverTheSendMeets(t *testing.T) {
	dir := t.TempDir()
	broker := filepath.Join(dir, "broker")
	if err := brokerconf.Write(broker, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}, nil); err != nil {
		t.Fatal(err)
	}
	real := pooltest.Server(t, filepath.Join(broker, brokerconf.ConfigFile))
	pooltest.Refuses(t, real, pooltest.Key(t, filepath.Join(broker, brokerconf.ServeCred)))
	open := pooltest.Server(t, "") // takes any login: serve is played by a subscriber
	mark, missing := filepath.Join(dir, "mark"), filepath.Join(dir, "none")
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	heard := make(chan struct{}, 10)
	listen := func() { // hears and never answers
		nc := pooltest.Connect(t, open)
		if _, err := nc.Subscribe(boxreading.SubjectCentral, func(*nats.Msg) { heard <- struct{}{} }); err != nil {
			t.Fatal(err)
		}
		_ = nc.Flush()
	}
	box := func(url, login string) memory.Sender {
		store := filepath.Join(t.TempDir(), "cistore.toml")
		if err := os.WriteFile(store, fmt.Appendf(nil, "[broker]\nurl = %q\ndriver_credentials = %q\n", url, filepath.ToSlash(login)), 0o600); err != nil {
			t.Fatal(err)
		}
		return memory.Sender{CentralCopy: mark, ProductCopy: missing, Store: store, Limit: 300 * time.Millisecond}
	}
	driver := filepath.Join(broker, brokerconf.DriverCred)
	wrong := filepath.Join(dir, "wrong.json")
	unknown, _ := pooltest.NewLogin("driver")
	if err := os.WriteFile(wrong, fmt.Appendf(nil, `{"user":"driver","seed":%q}`, unknown.Seed), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(sender memory.Sender) string {
		t.Helper()
		var out, errs bytes.Buffer
		started := time.Now()
		if err := memoryCommand([]string{"--proc", missing, "--passwd", missing, "--now", "5"}, &out, &errs, time.Now, sender); err != nil {
			t.Errorf("the command failed: %v", err)
		}
		if !strings.HasPrefix(out.String(), `{"t": 5, `) || strings.Count(out.String(), "\n") != 1 || time.Since(started) > 10*time.Second {
			t.Errorf("after %s the output is %q", time.Since(started), out.String())
		}
		return errs.String()
	}
	said := func(name string, sender memory.Sender, want string) {
		t.Helper()
		got := run(sender)
		if !strings.HasPrefix(got, "ci-box memory: the reading was not sent: ") || !strings.Contains(got, want) || strings.Count(got, "\n") != 1 ||
			strings.Contains(got, "127.0.0.1") || strings.Contains(got, "password") {
			t.Errorf("%s: said %q, want %q", name, got, want)
		}
	}

	noStore := box("", driver)
	noStore.Store = missing
	said("no settings file", noStore, "names no broker")
	said("no login", box(open.ClientURL(), missing), "login cannot be read")
	said("no broker", box("nats://127.0.0.1:1", driver), "cannot be reached")
	said("a key the broker does not know", box(real.ClientURL(), wrong), "refused the driver login")
	said("a login without the right", box(real.ClientURL(), filepath.Join(broker, brokerconf.ServeCred)), "refused the send")
	said("no serve", box(real.ClientURL(), driver), "nothing takes readings")
	product := box(open.ClientURL(), driver)
	product.CentralCopy, product.ProductCopy = missing, mark
	said("a login that names no box", product, "names no product box")

	// serve is played: it says no, then nothing at all.
	refusing := pooltest.Connect(t, open)
	sub, err := refusing.Subscribe(boxreading.SubjectCentral, func(m *nats.Msg) { _ = m.Respond([]byte(`{"ok":false,"error":"the reading is over 60 minutes old"}`)) })
	if err != nil {
		t.Fatal(err)
	}
	_ = refusing.Flush()
	said("serve's refusal", box(open.ClientURL(), driver), "cistore serve refused it: the reading is over 60 minutes old")
	_ = sub.Unsubscribe()
	_ = refusing.Flush()
	listen()
	said("no answer", box(open.ClientURL(), driver), "no answer within")
	<-heard

	neither := box(open.ClientURL(), driver)
	neither.CentralCopy = missing
	if got := run(neither); got != "" || len(heard) != 0 {
		t.Errorf("a box with neither said %q and sent %d readings", got, len(heard))
	}
}

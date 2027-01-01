package broker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

func TestReadGivesTheLoginAndTheBrokerAddress(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	made, _ := pooltest.NewLogin("monitor")
	creds := fmt.Sprintf(`{"user":"monitor","seed":%q}`, made.Seed)
	write("monitor.json", creds)
	write("pod-pool.toml", "prefix = \"x\"\nurl = \"nats://wrong\"\n[broker]\nlisten = \"1.2.3.4:4222\"\nurl = \"nats://100.1.1.1:4222\" # tailnet\n[rental]\nurl = \"nats://also-wrong\"\n")
	got, err := Read(dir)
	if err != nil || got.URL != "nats://100.1.1.1:4222" || got.Sign.Credentials != made.Credentials {
		t.Fatalf("got %+v, %v", got, err)
	}

	if err := os.Remove(filepath.Join(dir, "monitor.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); !errors.Is(err, ErrNoLogin) {
		t.Errorf("no credentials file: %v", err)
	}
	write("monitor.json", creds)
	write("pod-pool.toml", "[broker]\nlisten = \"1.2.3.4:4222\"\n")
	if _, err := Read(dir); !errors.Is(err, ErrNoLogin) {
		t.Errorf("no broker address: %v", err)
	}
	write("pod-pool.toml", "[broker\n")
	if _, err := Read(dir); !errors.Is(err, ErrNoLogin) || strings.Contains(err.Error(), made.Seed) {
		t.Errorf("an unreadable pool file: %v", err)
	}
}

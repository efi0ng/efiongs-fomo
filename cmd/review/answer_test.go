package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// `review answer` needs a daemon file with a [reviews] table: anything else is a usage error, before anything is read or
// asked of GitHub.
func TestAnswerNeedsADaemonFileWithAReviewsTable(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "d.toml")
	text := "dir = \"/srv/d\"\n[jobs]\nrunner = \"/bin/r\"\nconfig = \"/etc/r.toml\"\ncredentials = \"/etc/c.json\"\n[[project]]\nrepo = \"acme/widgets\"\ncheckout = \"/srv/c\"\ndir = \"/srv/j\"\nwork = \"/srv/w\"\njob_kind = \"w-test\"\nlog_prefix = \"w\"\nclient_id = \"Iv1.x\"\nkey_file = \"/etc/k.pem\"\n"
	if err := os.WriteFile(plain, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"no file":       {"answer"},
		"missing file":  {"answer", "--daemon-file", filepath.Join(t.TempDir(), "none.toml")},
		"no [reviews]":  {"answer", "--daemon-file", plain},
		"unknown flags": {"answer", "--daemon-file", plain, "--request", "1"},
	} {
		var out, errs bytes.Buffer
		if code := runMain(args, &out, &errs); code != run.ExitUsage {
			t.Errorf("%s: status %d (%s)", name, code, strings.TrimSpace(errs.String()))
		}
	}
}

// review run starts in the review checkout, so the paths handed on must be absolute: a relative one would mean another place there.
func TestAnswerHandsOnAbsolutePathsAndAlwaysTheSettingsCheckout(t *testing.T) {
	from, err := absolute("", ".")
	if err != nil || !filepath.IsAbs(from) {
		t.Fatalf("the default settings checkout: %q, %v", from, err)
	}
	key, err := absolute(filepath.Join("keys", "deploy"), "")
	if err != nil || !filepath.IsAbs(key) {
		t.Fatalf("a relative deploy key file: %q, %v", key, err)
	}
	if got := passed(from, "", ""); len(got) != 2 || got[0] != "--settings-from" || got[1] != from {
		t.Errorf("only the settings checkout: %v", got)
	}
	if got := passed(from, "pool", key); len(got) != 6 {
		t.Errorf("all three: %v", got)
	}
	// The daemon's own Factory release (the settings checkout's placed package) goes on, so the pods this review rents take it.
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fomo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".fomo", "placed.json"), []byte(`{"package":"v0.20261225.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := passed(checkout, "", ""); len(got) != 4 || got[2] != "--host-package" || got[3] != "v0.20261225.1" {
		t.Errorf("the daemon's release: %v", got)
	}
}

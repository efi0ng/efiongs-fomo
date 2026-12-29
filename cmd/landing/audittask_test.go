package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// auditCards fetches the target, runs `map-caretaker next` in a detached checkout of its head and leaves no checkout behind,
// whether the program names a card, says none is left (exit 1) or fails.
func TestAuditCardsRunsNextInACheckoutOfTheFetchedHeadAndLeavesNoWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake map-caretaker is a shell script")
	}
	p := gitfixture.New(t, map[string]string{"cards/a.md": "a\n"}, nil)
	other := filepath.Join(p.Root, "other")
	gitfixture.Git(t, p.Root, "clone", p.Origin, other)
	gitfixture.Write(t, other, "new.txt", "newer\n")
	gitfixture.Git(t, other, "add", "-A")
	gitfixture.Git(t, other, "commit", "-m", "newer")
	gitfixture.Git(t, other, "push", "origin", "main")
	head := gitfixture.Git(t, other, "rev-parse", "HEAD")

	record := filepath.Join(t.TempDir(), "record")
	script := func(body string) string {
		file := filepath.Join(t.TempDir(), "map-caretaker")
		text := "#!/bin/sh\necho \"$*\" > " + record + "\nwhile [ $# -gt 0 ]; do [ \"$1\" = --root ] && ls \"$2\" > " + record + ".ls && git -C \"$2\" rev-parse HEAD > " + record + ".head; shift; done\n" + body + "\n"
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return file
	}
	cases := map[string]struct {
		body  string
		card  string
		found bool
		fails bool
	}{
		"a card":    {"echo b.md", "b.md", true, false},
		"none":      {"echo no card to audit; exit 1", "", false, false},
		"a failure": {"exit 2", "", false, true},
	}
	for name, c := range cases {
		t.Setenv("PATH", filepath.Dir(script(c.body))+string(os.PathListSeparator)+os.Getenv("PATH")) // the daemon runs the bare name
		cards := auditCards{Work: p.Main, Target: "main", Settings: "audit.toml"}
		card, found, err := cards.Next(context.Background(), []string{"x.md", "y.md"})
		if card != c.card || found != c.found || (err != nil) != c.fails {
			t.Errorf("%s: got %q, %v, %v", name, card, found, err)
		}
		args, _ := os.ReadFile(record)
		if !strings.Contains(string(args), "next --settings audit.toml --root ") || !strings.Contains(string(args), "--map-check map-check --skip x.md,y.md") {
			t.Errorf("%s: arguments %q", name, args)
		}
		if seen, _ := os.ReadFile(record + ".head"); strings.TrimSpace(string(seen)) != head {
			t.Errorf("%s: the checkout was at %q, want the fetched head %s", name, seen, head)
		}
		if ls, _ := os.ReadFile(record + ".ls"); !strings.Contains(string(ls), "new.txt") {
			t.Errorf("%s: the checkout held %q", name, ls)
		}
		if list := gitfixture.Git(t, p.Main, "worktree", "list"); strings.Count(list, "\n") != 0 {
			t.Errorf("%s: worktrees left behind:\n%s", name, list)
		}
	}
}

// The list and the single read are two moments: the head is the single read's, with its state and mergeability, and the
// owner's earlier request for changes is told beside their newest decision.
func TestAnAuditPullRequestIsReadAtOneHeadWithAllTheOwnerEverAsked(t *testing.T) {
	const pull = `{"number":7,"state":%q,"mergeable":true,"head":{"ref":"wip/a-1","sha":%q,"repo":{"full_name":"acme/widgets"}},"base":{"ref":"main"}}`
	state := "open"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/widgets/installation":
			fmt.Fprint(w, `{"id":3}`)
		case "/app/installations/3/access_tokens":
			fmt.Fprintf(w, `{"token":"t","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case "/repos/acme/widgets/pulls":
			fmt.Fprintf(w, "["+pull+"]", "open", "listed")
		case "/repos/acme/widgets/pulls/7":
			fmt.Fprintf(w, pull, state, "pushed")
		case "/repos/acme/widgets/pulls/7/reviews":
			fmt.Fprint(w, `[{"id":1,"state":"CHANGES_REQUESTED","submitted_at":"2026-01-01T00:00:00Z","user":{"login":"o"}},{"id":2,"state":"APPROVED","submitted_at":"2026-01-02T00:00:00Z","user":{"login":"o"}}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "app.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &githubapp.Client{ClientID: "c", KeyFile: keyFile, Repo: "acme/widgets", BaseURL: srv.URL}
	forge := auditForge{Read: client, Prefix: "wip/a-", Target: "main", Owner: "o"}
	got, err := forge.Pulls(context.Background())
	if err != nil || len(got) != 1 || got[0].Head != "pushed" || !got[0].EverAsked || got[0].ChangesRequested {
		t.Fatalf("%+v, %v", got, err)
	}
	state = "closed"
	if got, err = forge.Pulls(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("closed since the list: %+v, %v", got, err)
	}
}

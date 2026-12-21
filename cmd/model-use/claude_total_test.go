package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Claim 5: a Claude session read again through the account cache replaces its own row: its total's excess is in the
// row once, however many reads.
func TestAClaudeTotalIsInTheAccountsRowOnce(t *testing.T) {
	_, now := loadCases(t)
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "projects", "p", "a.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// 1M output tokens of opus-5-5 cost $20; the total holds 1.5M
	line := func(id string) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-12-11T09:00:00Z","cwd":"/w","message":{"id":%q,"model":"claude-opus-5-5","usage":{"input_tokens":0,"output_tokens":1000000}}}`, id)
	}
	total := `{"type":"cost-state","modelUsage":{"claude-opus-5-5":{"inputTokens":0,"outputTokens":1500000,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}}`
	write := func(mtime float64, mode int, lines ...string) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|mode, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			fmt.Fprintln(f, l)
		}
		f.Close()
		at := time.Unix(int64(mtime), 0)
		os.Chtimes(path, at, at)
	}
	read := func(c cache) cache {
		in := inputOf(c)
		known, _ := json.Marshal(in.known)
		knownFile := filepath.Join(t.TempDir(), "known.json")
		os.WriteFile(knownFile, known, 0o644)
		out, _, code := runCase(t, []string{"sessions", "--since", jsonNumber(in.since), "--known", knownFile, "--home", home}, now)
		var r readResult
		if code != 0 || json.Unmarshal([]byte(out), &r) != nil {
			t.Fatalf("exit %d: %s", code, out)
		}
		return merge(c, r, in.since+2+60)
	}
	usd := func(c cache) (sum float64) {
		for _, e := range c.Sessions {
			var v float64
			json.Unmarshal(e["usd"], &v)
			sum += v
		}
		return sum
	}
	write(1796126400, os.O_TRUNC, line("m1"), total)
	c := read(cache{ReadAt: 1796126400 - 1})
	if got := usd(c); got != 30 {
		t.Fatalf("first read: $%v, want m1 $20 and the $10 the total holds beyond it", got)
	}
	write(1796126500, os.O_APPEND, line("m2")) // after the total: resumed
	if c = read(c); usd(c) != 50 {
		t.Errorf("read again: $%v, want $50: m1, m2 and the $10 once", usd(c))
	}
	if c = read(c); usd(c) != 50 {
		t.Errorf("a session not touched since: $%v, want its row as it was", usd(c))
	}
}

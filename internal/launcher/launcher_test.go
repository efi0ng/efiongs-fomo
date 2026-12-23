package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// pinOf is a pin naming one tool for linux-amd64, whose file is data.
func pinOf(tool string, data []byte) *manifest.Manifest {
	return &manifest.Manifest{Suite: "v0.1.0", Tools: map[string]manifest.Tool{tool: {Version: "1.0.0", Files: map[string]manifest.File{
		"linux-amd64": {Name: tool + "-linux-amd64", SHA256: sum(data)},
	}}}}
}

// Claim 1: a download whose sha256 differs from the pin is refused and kept nowhere; a cached good binary is used
// without the network; a cached file that is not the pin's is replaced.
func TestEnsureRefusesAWrongSha256AndReusesACachedGoodBinary(t *testing.T) {
	good := []byte("the right bytes")
	served := []byte("other bytes")
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/download/v0.1.0/tool-linux-amd64" {
			http.NotFound(w, r)
			return
		}
		w.Write(served)
	}))
	defer srv.Close()
	src := Source{Releases: srv.URL, Fetch: HTTPFetch}
	pin, cache := pinOf("tool", good), t.TempDir()

	_, err := src.Ensure(pin, "tool", cache, "linux-amd64")
	var refusal Refusal
	if !errors.As(err, &refusal) || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("wrong bytes: %v, want a refusal", err)
	}
	if left, _ := filepath.Glob(filepath.Join(cache, "v0.1.0", "*")); len(left) != 0 {
		t.Errorf("a refused download was kept: %v", left)
	}

	served = good
	path, err := src.Ensure(pin, "tool", cache, "linux-amd64")
	if err != nil || !HasSHA256(path, sum(good)) {
		t.Fatalf("good bytes: %v %s", err, path)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Errorf("the cached binary is not executable: %v", info.Mode())
	}

	before := hits
	src.Fetch = func(string) ([]byte, error) { t.Fatal("the network was used for a cached binary"); return nil, nil }
	if again, err := src.Ensure(pin, "tool", cache, "linux-amd64"); err != nil || again != path || hits != before {
		t.Errorf("second use: %v %s (hits %d -> %d)", err, again, before, hits)
	}

	os.WriteFile(path, []byte("tampered"), 0o755)
	src.Fetch = HTTPFetch
	if _, err := src.Ensure(pin, "tool", cache, "linux-amd64"); err != nil || !HasSHA256(path, sum(good)) {
		t.Errorf("a cached file with another sha256 was not replaced: %v", err)
	}

	if _, err := src.Ensure(pin, "nope", cache, "linux-amd64"); err == nil || !strings.Contains(err.Error(), "no tool nope in the pinned suite v0.1.0; it has: tool") {
		t.Errorf("unknown tool: %v", err)
	}
	if _, err := src.Ensure(pin, "tool", cache, "darwin-amd64"); err == nil || !strings.Contains(err.Error(), "no tool binary for darwin-amd64; the pinned release has: linux-amd64") {
		t.Errorf("no binary for the machine: %v", err)
	}
}

func TestCacheRootIsAftCacheThenTheFactorysSuitesFolder(t *testing.T) {
	home := func() (string, error) { return filepath.Join("h", "me"), nil }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		name, goos string
		env        map[string]string
		want       string
	}{
		{"AFT_CACHE wins", "windows", map[string]string{"AFT_CACHE": "x", "LOCALAPPDATA": "l"}, "x"},
		{"windows", "windows", map[string]string{"LOCALAPPDATA": "l"}, filepath.Join("l", "efiongs-fomo", "cache", "suites")},
		{"linux ignores LOCALAPPDATA", "linux", map[string]string{"LOCALAPPDATA": "l"}, filepath.Join("h", "me", ".cache", "efiongs-fomo", "suites")},
	} {
		if got, err := CacheRoot(env(c.env), c.goos, home); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	if key, ok := PlatformKey("windows", "amd64"); !ok || key != "windows-amd64" {
		t.Errorf("windows/amd64: %q %v", key, ok)
	}
	if _, ok := PlatformKey("plan9", "amd64"); ok {
		t.Error("plan9 has a key")
	}
}

// Place copies the program once, leaves one that already has the sha256 alone, and replaces another by renaming it aside.
func TestPlaceCopiesOnceAndReplacesADifferentFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	os.WriteFile(src, []byte("v2"), 0o755)
	dst := filepath.Join(dir, "bin", "fomo")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("v1"), 0o755)

	if changed, err := Place(src, dst, sum([]byte("v2"))); err != nil || !changed || !HasSHA256(dst, sum([]byte("v2"))) {
		t.Fatalf("replace: %v %v", changed, err)
	}
	if changed, err := Place(src, dst, sum([]byte("v2"))); err != nil || changed {
		t.Errorf("same bytes: changed=%v %v", changed, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(dst)); len(left) != 1 {
		t.Errorf("the folder holds %d files, want only fomo", len(left))
	}
}

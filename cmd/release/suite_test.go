package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/sourcehash"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestPrepareWritesTheVersionAndChangelogDeletesTheChangeFilesAndNumbersTheTag(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, settingsFile), "kind = \"tools\"\n")
	write(t, filepath.Join(root, "cmd/alpha/version.go"), "package main\n\nconst Version = \"0.0.0\"\n")
	write(t, filepath.Join(root, "cmd/alpha/CHANGELOG.md"), "# alpha changelog\n")
	write(t, filepath.Join(root, "cmd/beta/version.go"), "package main\n\nconst Version = \"2.0.0\"\n")
	write(t, filepath.Join(root, "changes/alpha/initial.md"), "MAJOR\n\nFirst release.\n")
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@users.noreply.github.com", "commit", "-q", "--allow-empty", "-m", "x"},
		{"tag", "v0.20261128.0"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	message, tagMessage := filepath.Join(t.TempDir(), "msg"), filepath.Join(t.TempDir(), "tag")
	rule, err := loadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := rule.prepare(root, "20261128", message, tagMessage)
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v0.20261128.1" {
		t.Errorf("tag %q", tag)
	}
	if got := read(t, filepath.Join(root, "cmd/alpha/version.go")); got != "package main\n\nconst Version = \"1.0.0\"\n" {
		t.Errorf("version.go %q", got)
	}
	if got := read(t, filepath.Join(root, "cmd/alpha/CHANGELOG.md")); got != "# alpha changelog\n\n## 1.0.0\n\nFirst release.\n" {
		t.Errorf("CHANGELOG.md %q", got)
	}
	if got := read(t, filepath.Join(root, "cmd/beta/version.go")); got != "package main\n\nconst Version = \"2.0.0\"\n" {
		t.Errorf("a tool without change files was touched: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "changes/alpha/initial.md")); !os.IsNotExist(err) {
		t.Errorf("the change file is still there: %v", err)
	}
	if got := read(t, message); got != "Release v0.20261128.1\n\nalpha 1.0.0\n" {
		t.Errorf("commit message %q", got)
	}
	if got := read(t, tagMessage); got != "efiongs-fomo v0.20261128.1\n\n## alpha 1.0.0\n\nFirst release.\n" {
		t.Errorf("tag message %q", got)
	}
}

func TestTheManifestNamesEachToolsVersionSourceHashAndBinaries(t *testing.T) {
	root := "../.." // relative, as the workflow passes it
	dist := t.TempDir()
	tools, err := readTools(root)
	if err != nil {
		t.Fatal(err)
	}
	for name := range tools {
		for _, platform := range platforms {
			write(t, filepath.Join(dist, assetName(name, platform)), name+platform)
		}
	}
	var out bytes.Buffer
	if err := writeManifest(root, "v0.20261128.0", dist, &out); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Read(&out)
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := m.Tools["map-check"]
	if m.Suite != "v0.20261128.0" || !ok || len(m.Tools) != len(tools) || tool.Version != tools["map-check"].Version {
		t.Fatalf("got %+v", m)
	}
	abs, _ := filepath.Abs(root)
	if want, err := sourcehash.Tool(abs, "map-check"); err != nil || tool.SourceSHA256 != want {
		t.Errorf("source hash %s, want %s", tool.SourceSHA256, want)
	}
	sum, _ := fileSHA256(filepath.Join(dist, "map-check-linux-amd64"))
	if got := tool.Files["linux-amd64"]; got.Name != "map-check-linux-amd64" || got.SHA256 != sum || len(tool.Files) != 3 {
		t.Errorf("files %+v", tool.Files)
	}
	os.Remove(filepath.Join(dist, "map-check-darwin-arm64"))
	if err := writeManifest(root, "v0.20261128.0", dist, &out); err == nil {
		t.Error("a manifest was written with a binary missing")
	}
}

func TestReadToolsRefusesAMissingOrMalformedVersionGo(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "cmd/alpha/main.go"), "package main\n")
	if _, err := readTools(root); err == nil || !os.IsNotExist(err) {
		t.Errorf("a missing version.go: %v", err)
	}
	write(t, filepath.Join(root, "cmd/alpha/version.go"), "package main\n\nconst Version = 1\n")
	if _, err := readTools(root); err == nil || !strings.Contains(err.Error(), "cmd/alpha/version.go must hold exactly one") {
		t.Errorf("a malformed Version constant: %v", err)
	}
	write(t, filepath.Join(root, "cmd/alpha/version.go"), "package main\n\nconst Version = \"1.0.0\"\n")
	if tools, err := readTools(root); err != nil || tools["alpha"] != (Tool{"1.0.0", ""}) {
		t.Errorf("no CHANGELOG.md reads as empty: %+v, %v", tools, err)
	}
}

func TestOnlyMarkdownFilesDirectlyUnderChangesToolAreChangeFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"changes/alpha/a.md", "changes/readme.md", "changes/alpha/deep/b.md", "changes/alpha/notes.txt"} {
		write(t, filepath.Join(root, name), "PATCH\nx\n")
	}
	changes, err := readChanges(root)
	if err != nil || len(changes) != 1 || len(changes["alpha"]) != 1 || changes["alpha"][0].Name != "a.md" {
		t.Errorf("got %+v, %v", changes, err)
	}
	if changes, err := readChanges(t.TempDir()); err != nil || len(changes) != 0 {
		t.Errorf("no changes folder: %+v, %v", changes, err)
	}
}

// Claim 6: a build run without a Mac makes everything but the Mac Monitor, the Mac run makes only that (with cgo), the Windows Monitor is a
// window program, and no manifest is written while the Mac Monitor is missing.
func TestAReleaseWithoutTheMacMonitorWritesNoManifest(t *testing.T) {
	tools := []string{"alpha", "monitor"}
	var plain, mac []string
	for _, s := range steps(tools, false) {
		plain = append(plain, s.asset())
	}
	for _, s := range steps(tools, true) {
		mac = append(mac, s.asset())
	}
	if got := strings.Join(plain, " "); strings.Contains(got, "monitor-darwin") || len(plain) != 5 {
		t.Errorf("the build without a Mac makes %s", got)
	}
	if strings.Join(mac, " ") != "monitor-darwin-arm64" {
		t.Errorf("the Mac build makes %v", mac)
	}
	args, env := step{"monitor", "windows-amd64"}.command("out.exe")
	if !strings.Contains(strings.Join(args, " "), "-ldflags=-H=windowsgui") || !strings.Contains(strings.Join(env, " "), "CGO_ENABLED=0") {
		t.Errorf("Windows Monitor: %v %v", args, env)
	}
	if args, _ := (step{"alpha", "windows-amd64"}).command("out.exe"); strings.Contains(strings.Join(args, " "), "windowsgui") {
		t.Errorf("another tool is a window program: %v", args)
	}
	if _, env := (step{"monitor", "darwin-arm64"}).command("out"); !strings.Contains(strings.Join(env, " "), "CGO_ENABLED=1") {
		t.Errorf("the Mac Monitor is not built with cgo: %v", env)
	}

	root, dist := "../..", t.TempDir()
	all, err := readTools(root)
	if err != nil {
		t.Fatal(err)
	}
	for name := range all {
		for _, s := range steps([]string{name}, false) {
			write(t, filepath.Join(dist, s.asset()), name)
		}
	}
	var out bytes.Buffer
	if err := writeManifest(root, "v0.20261128.0", dist, &out); err == nil || !strings.Contains(err.Error(), "monitor-darwin-arm64 is missing") || out.Len() != 0 {
		t.Errorf("manifest without the Mac Monitor: %v, wrote %d bytes", err, out.Len())
	}
	if err := build(root, dist, true); runtime.GOOS != "darwin" && err == nil {
		t.Error("the Mac build ran off a Mac")
	}
}

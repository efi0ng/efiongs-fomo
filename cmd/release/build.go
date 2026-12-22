package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/sourcehash"
)

// platforms are the release targets, as manifest.json names them (<os>-<arch>).
var platforms = []string{"windows-amd64", "linux-amd64", "darwin-arm64"}

// assetName is the release asset of tool for platform: map-check-windows-amd64.exe, map-check-linux-amd64, ...
func assetName(tool, platform string) string {
	if strings.HasPrefix(platform, "windows-") {
		return tool + "-" + platform + ".exe"
	}
	return tool + "-" + platform
}

// step is one binary to build: a tool for a platform.
type step struct{ tool, platform string }

// needsMac says whether the binary has to be built with cgo on a Mac: the Mac window (WebKit) is C code behind cgo, which no other system
// can make. Everything else is built with CGO_ENABLED=0 anywhere.
func (s step) needsMac() bool { return s.tool == "monitor" && s.platform == "darwin-arm64" }

// asset is the release file the step makes.
func (s step) asset() string { return assetName(s.tool, s.platform) }

// command is the go build command line and its environment. On Windows the Monitor is a window program (no console of its own; its
// commands join the caller's terminal).
func (s step) command(out string) (args, env []string) {
	goos, goarch, _ := strings.Cut(s.platform, "-")
	args = []string{"build", "-trimpath"}
	if s.tool == "monitor" && goos == "windows" {
		args = append(args, "-ldflags=-H=windowsgui")
	}
	args = append(args, "-o", out, "./cmd/"+s.tool)
	cgo := "0"
	if s.needsMac() {
		cgo = "1"
	}
	return args, []string{"CGO_ENABLED=" + cgo, "GOOS=" + goos, "GOARCH=" + goarch}
}

// steps are the binaries one build run makes: with mac false, everything but what needs a Mac; with mac true, only that.
func steps(tools []string, mac bool) []step {
	var out []step
	for _, tool := range tools {
		for _, platform := range platforms {
			if s := (step{tool, platform}); s.needsMac() == mac {
				out = append(out, s)
			}
		}
	}
	return out
}

// build compiles into dist the binaries of steps(tools, mac). The Mac ones are built only on a Mac (mac true); a run elsewhere leaves them
// out, so the manifest, which needs every binary, refuses a release until a Mac run has added them.
func build(root, dist string, mac bool) error {
	if dist == "" {
		return fmt.Errorf("build needs --dist")
	}
	if mac && runtime.GOOS != "darwin" {
		return fmt.Errorf("--mac builds the Mac window with cgo and runs only on a Mac (this is %s)", runtime.GOOS)
	}
	names, err := toolNames(root)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	for _, s := range steps(names, mac) {
		out, err := filepath.Abs(filepath.Join(dist, s.asset()))
		if err != nil {
			return err
		}
		args, env := s.command(out)
		cmd := starter.New("go", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building %s for %s: %w", s.tool, s.platform, err)
		}
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// writeManifest writes manifest.json for suite: each tool's version, source hash and binaries in dist.
func writeManifest(root, suite, dist string, w io.Writer) error {
	if suite == "" || dist == "" {
		return fmt.Errorf("manifest needs --suite and --dist")
	}
	root, err := filepath.Abs(root) // sourcehash takes package paths relative to it
	if err != nil {
		return err
	}
	tools, err := readTools(root)
	if err != nil {
		return err
	}
	m := manifest.Manifest{Suite: suite, Tools: map[string]manifest.Tool{}}
	for name, tool := range tools {
		hash, err := sourcehash.Tool(root, name)
		if err != nil {
			return err
		}
		files := map[string]manifest.File{}
		for _, platform := range platforms {
			asset := assetName(name, platform)
			sum, err := fileSHA256(filepath.Join(dist, asset))
			if os.IsNotExist(err) {
				return fmt.Errorf("%s is missing from %s: no manifest is written until every binary is there (the Mac ones come from a Mac run, build --mac)", asset, dist)
			}
			if err != nil {
				return err
			}
			files[platform] = manifest.File{Name: asset, SHA256: sum}
		}
		m.Tools[name] = manifest.Tool{Version: tool.Version, SourceSHA256: hash, Files: files}
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(out, '\n'))
	return err
}

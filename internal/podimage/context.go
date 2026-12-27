package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
)

// The targets of images/pod/Dockerfile.
const (
	Base    = "base"
	Factory = "factory"
)

// The repository files of each target's context, by their place in the context; the factory's context holds the base's too.
var (
	baseFiles = map[string]string{
		"Dockerfile":          "images/pod/Dockerfile",
		"install-tools.sh":    "images/pod/install-tools.sh",
		"install-claude-code": "images/pod/install-claude-code",
		"smoke.sh":            "images/pod/smoke.sh",
		"browsertest/go.mod":  "browsertest/go.mod",
		"browsertest/go.sum":  "browsertest/go.sum",
	}
	factoryFiles = map[string]string{"go.mod": "go.mod", "go.sum": "go.sum"}
)

// Where two versions that are build arguments are written.
const (
	gostyleFile    = "internal/gostyle/main.go"
	browsertestMod = "browsertest/go.mod"
)

var (
	staticcheckLine = regexp.MustCompile(`(?m)^const Staticcheck = "([^"]+)"`)
	playwrightLine  = regexp.MustCompile(`github\.com/mxschmitt/playwright-go (v\S+)`)
)

// Inputs is everything a target is built from: nothing else reaches the build, so its hash is the tag.
type Inputs struct {
	Target string
	Files  map[string][]byte // by place in the context, line endings read as LF
	Args   map[string]string // the build arguments
}

// Context reads the target's inputs from the repository and the image's tools.
func Context(repo fs.FS, tools []pins.Tool, target string) (Inputs, error) {
	in := Inputs{Target: target, Files: map[string][]byte{}, Args: map[string]string{}}
	if target != Base && target != Factory {
		return in, fmt.Errorf("-target %q is neither %s nor %s", target, Base, Factory)
	}
	files := maps.Clone(baseFiles)
	if target == Factory {
		maps.Copy(files, factoryFiles)
	}
	read := func(name string) ([]byte, error) {
		b, err := fs.ReadFile(repo, name)
		return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), err
	}
	for place, name := range files {
		b, err := read(name)
		if err != nil {
			return in, err
		}
		in.Files[place] = b
	}
	found := func(name string, re *regexp.Regexp, arg string) error {
		b, err := read(name)
		if err != nil {
			return err
		}
		m := re.FindSubmatch(b)
		if m == nil {
			return fmt.Errorf("%s: no line matching %s", name, re)
		}
		in.Args[arg] = string(m[1])
		return nil
	}
	if err := found(browsertestMod, playwrightLine, "PLAYWRIGHT_GO_VERSION"); err != nil {
		return in, err
	}
	if target == Factory {
		if err := found(gostyleFile, staticcheckLine, "STATICCHECK"); err != nil {
			return in, err
		}
	}
	for _, t := range tools {
		name := strings.ToUpper(strings.ReplaceAll(t.Name, "-", "_"))
		in.Args[name+"_VERSION"] = t.Version
		if d, ok := t.Download(pins.LinuxAMD64); ok {
			in.Args[name+"_URL"], in.Args[name+"_SHA256"] = d.URL, d.SHA256
		}
	}
	return in, nil
}

// Tag is the hash of the inputs, after factory- for the Factory's form.
func (in Inputs) Tag() string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(in.Files)) {
		fmt.Fprintf(h, "file %s %d\n%s", name, len(in.Files[name]), in.Files[name])
	}
	for _, name := range slices.Sorted(maps.Keys(in.Args)) {
		fmt.Fprintf(h, "arg %s=%s\n", name, in.Args[name])
	}
	tag := hex.EncodeToString(h.Sum(nil))[:16]
	if in.Target == Factory {
		return Factory + "-" + tag
	}
	return tag
}

// Write puts the files into dir, and the build arguments into its file build-args, one NAME=value a line.
func (in Inputs) Write(dir string) error {
	if dir == "" {
		return fmt.Errorf("-dir is needed")
	}
	var args strings.Builder
	for _, name := range slices.Sorted(maps.Keys(in.Args)) {
		fmt.Fprintf(&args, "%s=%s\n", name, in.Args[name])
	}
	files := maps.Clone(in.Files)
	files["build-args"] = []byte(args.String())
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// What a change must touch for the workflow to look at the image: every input, what decides the tag and the push, and the
// review's settings, whose commands the workflow runs in the image.
var triggers = []string{
	"images/pod/", "internal/podimage/", "internal/devpod/pins/", gostyleFile,
	".github/workflows/pod-image.yml", ".github/scripts/pod-image.sh",
	reviewFile, ".github/scripts/pod-image-review.sh", ".github/scripts/pod-image-review-run.sh",
}

// Needed reports whether one of the changed paths reaches the workflow.
func Needed(changed []string) bool {
	inputs := slices.Concat(triggers, slices.Collect(maps.Values(baseFiles)), slices.Collect(maps.Values(factoryFiles)))
	return slices.ContainsFunc(changed, func(p string) bool {
		return slices.ContainsFunc(inputs, func(in string) bool {
			return p == in || strings.HasSuffix(in, "/") && strings.HasPrefix(path.Clean(p), in)
		})
	})
}

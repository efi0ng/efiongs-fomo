package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
)

// layer is a tar of the named files; "name -> target" is a symlink.
func layer(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, n := range names {
		h := &tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o644}
		if name, target, ok := strings.Cut(n, " -> "); ok {
			h.Name, h.Typeflag, h.Linkname = name, tar.TypeSymlink, target
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// saved is a `docker save` archive of the layers, in the registry's layout.
func saved(t *testing.T, layers ...[]byte) io.Reader {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	add := func(name string, body []byte) {
		if err := w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	for i, l := range layers {
		names = append(names, fmt.Sprintf("blobs/sha256/%d", i))
		add(names[i], l)
	}
	add("blobs/sha256/config", []byte(`{"architecture":"amd64"}`))
	manifest, _ := json.Marshal([]map[string]any{{"Layers": names}})
	add("manifest.json", manifest)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

// Claude Code, a host key or an npm cache in one layer is refused, also when a later layer hides it, and also in a
// compressed layer; a layer that cannot be read is never a pass.
func TestAForbiddenFileInAnyLayerIsRefusedThoughALaterLayerHidesIt(t *testing.T) {
	for _, file := range []string{
		"opt/agent-tools/lib/node_modules/@anthropic-ai/claude-code/cli.js",
		"opt/agent-tools/lib/node_modules/@anthropic-ai/claude-code-linux-x64/claude",
		"home/agent/.local/bin/claude",
		"usr/local/bin/claude -> /opt/elsewhere/claude",
		"home/agent/.local/share/claude/versions/2.1.0",
		"etc/ssh/ssh_host_ed25519_key",
		"root/.npm/_cacache/index-v5/aa",
		"home/agent/.npm/_logs/debug.log",
	} {
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write(layer(t, file))
		w.Close()
		name, _, _ := strings.Cut(file, " -> ")
		dir, base := name[:strings.LastIndex(name, "/")+1], name[strings.LastIndex(name, "/")+1:]
		for _, first := range [][]byte{layer(t, file), z.Bytes()} {
			found, err := CheckImage(saved(t, first, layer(t, dir+".wh."+base)))
			if err != nil || len(found) != 1 || !strings.HasSuffix(found[0], ": "+name) {
				t.Errorf("%s: found %q, %v", file, found, err)
			}
		}
	}
	if found, err := CheckImage(saved(t, []byte("not a layer"))); err == nil {
		t.Errorf("an unreadable layer passed: %q", found)
	}
}

func TestTheSettingsFileTheInstallScriptAndTheLinkToNothingAreAccepted(t *testing.T) {
	found, err := CheckImage(saved(t, layer(t,
		"etc/claude-code/managed-settings.json", "usr/local/bin/install-claude-code",
		"usr/local/bin/claude -> /opt/agent-tools/bin/claude", "etc/ssh/sshd_config", "home/agent/.npmrc")))
	if err != nil || len(found) != 0 {
		t.Errorf("found %q, %v", found, err)
	}
}

// Each input of a target changes its tag (the base's inputs the factory's too, the factory's own only the factory's), and a
// checkout with CRLF line endings has the tag of one with LF.
func TestATagChangesWithEachOfItsTargetsInputsAndNotWithLineEndings(t *testing.T) {
	tools, err := pins.Image()
	if err != nil {
		t.Fatal(err)
	}
	repo := func() fstest.MapFS {
		m := fstest.MapFS{}
		for _, name := range []string{gostyleFile, browsertestMod, "go.mod", "go.sum", "browsertest/go.sum", "images/pod/Dockerfile",
			"images/pod/install-tools.sh", "images/pod/install-claude-code", "images/pod/smoke.sh"} {
			b, err := os.ReadFile("../../" + name)
			if err != nil {
				t.Fatal(err)
			}
			m[name] = &fstest.MapFile{Data: bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))}
		}
		return m
	}
	tag := func(m fstest.MapFS, tools []pins.Tool, target string) string {
		in, err := Context(m, tools, target)
		if err != nil {
			t.Fatal(err)
		}
		return in.Tag()
	}
	base, factory := tag(repo(), tools, Base), tag(repo(), tools, Factory)
	for name := range repo() {
		m := repo()
		if name == gostyleFile {
			m[name].Data = bytes.Replace(m[name].Data, []byte("staticcheck@v"), []byte("staticcheck@v9"), 1)
		} else {
			m[name].Data = append(m[name].Data, "\n// changed\n"...)
		}
		ofBase := name != "go.mod" && name != "go.sum" && name != gostyleFile
		if (tag(m, tools, Base) != base) != ofBase || tag(m, tools, Factory) == factory {
			t.Errorf("%s: the base's tag should change: %v, the factory's always", name, ofBase)
		}
		if !Needed([]string{"README.md", name}) {
			t.Errorf("%s changes a tag but does not start the workflow", name)
		}
	}
	raised := append([]pins.Tool(nil), tools...)
	raised[0].Version += ".1"
	if tag(repo(), raised, Base) == base || tag(repo(), raised, Factory) == factory {
		t.Error("a raised pin keeps a tag")
	}
	crlf := repo()
	for _, f := range crlf {
		f.Data = bytes.ReplaceAll(f.Data, []byte("\n"), []byte("\r\n"))
	}
	if tag(crlf, tools, Base) != base || tag(crlf, tools, Factory) != factory {
		t.Error("CRLF line endings change a tag")
	}
	if !Needed([]string{"review.toml"}) {
		t.Error("a change to the review's settings does not start the workflow")
	}
	if Needed([]string{"README.md", "internal/review/run/run.go"}) {
		t.Error("an unrelated change starts the workflow")
	}
}

// A tag that is there is skipped; only the registry saying it does not know it pushes; anything else is an error.
func TestAnExistingTagOrAnUnclearRegistryAnswerPushesNothing(t *testing.T) {
	for _, c := range []struct {
		token, status int
		body, want    string
	}{
		{200, 200, `{"schemaVersion":2}`, Skip},
		{200, 404, `{"errors":[{"code":"MANIFEST_UNKNOWN"}]}`, Push},
		{200, 404, `{"errors":[{"code":"NAME_UNKNOWN"}]}`, Push},
		{200, 404, `<html>not found</html>`, ""},
		{200, 403, `{"errors":[{"code":"DENIED"}]}`, ""},
		{200, 500, ``, ""},
		{401, 404, `{"errors":[{"code":"NAME_UNKNOWN"}]}`, ""},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.URL.Path == "/token" {
				w.WriteHeader(c.token)
				io.WriteString(w, `{"token":"t"}`)
				return
			}
			w.WriteHeader(c.status)
			io.WriteString(w, c.body)
		}))
		got, err := Registry{Base: s.URL, Client: s.Client()}.Choose(context.Background(), "o/n", "t")
		s.Close()
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("token %d, manifest %d %s: %q, %v", c.token, c.status, c.body, got, err)
		}
	}
}

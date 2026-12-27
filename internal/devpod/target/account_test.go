package target_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
)

// account is a target whose ssh runs every command for real on this machine (bash for a Linux target; PowerShell 7 for a
// Windows target, where the generated PowerShell is run by the platform job), with its folder under the test's temp folder, and a
// server of hand-built archives that counts what it is asked for.
type account struct {
	t       *testing.T
	windows bool
	srv     *sshtest.Server
	remote  target.Remote
	root    string
	mu      sync.Mutex
	files   map[string][]byte
	served  map[string]int
	url     string
}

// forEachSystem runs the test for a Linux target and a Windows target. The scripts of each are run for real, so each runs only on
// a machine of its own kind (a Windows one needs PowerShell 7 too); the other is skipped.
func forEachSystem(t *testing.T, body func(t *testing.T, a *account)) {
	for _, goos := range []string{config.Linux, config.Windows} {
		t.Run(goos, func(t *testing.T) {
			if goos == config.Linux && runtime.GOOS != "linux" {
				t.Skip("the Linux target's scripts are run by sh on a Linux machine")
			}
			if goos == config.Windows {
				if runtime.GOOS != "windows" {
					t.Skip("the Windows target's scripts are run by PowerShell on Windows: the platform job")
				}
				if _, err := exec.LookPath("pwsh"); err != nil {
					t.Skip("PowerShell 7 is not installed here")
				}
			}
			body(t, newAccount(t, goos))
		})
	}
}

func newAccount(t *testing.T, goos string) *account {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed here")
	}
	private, public := sshtest.NewKey(t)
	srv := sshtest.Start(t, public)
	srv.Shell = bash
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "fomo")
	tgt := config.Target{Name: "acct", Address: srv.Address, Port: srv.Port, User: "u", HostKey: srv.HostKey, OS: goos, Folder: folder,
		PathFirst: []string{filepath.Join(root, "own-tools")}}
	client, err := podssh.NewClient(private)
	if err != nil {
		t.Fatal(err)
	}
	a := &account{t: t, windows: goos == config.Windows, srv: srv, root: root, files: map[string][]byte{}, served: map[string]int{},
		remote: target.Remote{Client: client, Target: tgt}}
	s := httptest.NewServer(http.HandlerFunc(a.handle))
	t.Cleanup(s.Close)
	a.url = s.URL
	// A global git configuration of the account's own, never this machine's.
	home := filepath.Join(root, "home")
	os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return a
}

func (a *account) handle(rw http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	a.mu.Lock()
	data, ok := a.files[path]
	if ok && !strings.HasSuffix(path, "manifest.json") {
		a.served[path]++
	}
	a.mu.Unlock()
	if !ok {
		http.NotFound(rw, r)
		return
	}
	rw.Write(data)
}

// serve offers a file at a path and returns its address. A path offered again has the new content; every fetch is counted.
func (a *account) serve(path string, data []byte) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files[path] = data
	return a.url + "/" + path
}

func (a *account) fetched() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, c := range a.served {
		n += c
	}
	return n
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// fakeMarker ends a fake Windows program: the test binary itself, and after it the text the program prints (TestMain).
const fakeMarker = "\x00FAKE" + "OUT:"

// program is what a fake tool is: on a Linux account a script that prints what it is asked for; on a Windows account a copy of the
// test binary with its text after it, which answers any run with that text (TestMain), so each program has its own sha256.
func (a *account) program(output string) []byte {
	if a.windows {
		self, err := os.Executable()
		if err != nil {
			a.t.Fatal(err)
		}
		data, err := os.ReadFile(self)
		if err != nil {
			a.t.Fatal(err)
		}
		return append(data, []byte(fakeMarker+output)...)
	}
	return []byte("#!/bin/sh\necho '" + output + "'\n")
}

// TestMain lets a copy of the test binary play a Windows program: it prints the text kept after it and exits.
func TestMain(m *testing.M) {
	if os.Getenv("FOMO_FAKE_SLEEP") != "" { // a copy of this binary playing a harness that is running a session
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
	if base := filepath.Base(os.Args[0]); base == "fomo-agents" || base == "fomo-agents.exe" {
		os.Exit(fakeAgents(os.Args[1:]))
	}
	if base := filepath.Base(os.Args[0]); base == "fomo" || base == "fomo.exe" { // the clone's launcher, asked for `hooks on DIR`
		fmt.Printf("hooks: on in %s\n", os.Args[len(os.Args)-1])
		os.Exit(0)
	}
	if runtime.GOOS == "windows" {
		if text, ok := fakeText(); ok {
			fmt.Println(text)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// fakeText is the text kept after the marker in the last bytes of this executable.
func fakeText() (string, bool) {
	self, err := os.Executable()
	if err != nil {
		return "", false
	}
	f, err := os.Open(self)
	if err != nil {
		return "", false
	}
	defer f.Close()
	const tail = 512
	if _, err := f.Seek(-tail, io.SeekEnd); err != nil {
		return "", false
	}
	data, _ := io.ReadAll(f)
	i := bytes.LastIndex(data, []byte(fakeMarker))
	if i < 0 {
		return "", false
	}
	return string(data[i+len(fakeMarker):]), true
}

// archive packs files (a tar.gz on Linux, a stored zip on Windows) the way the publishers pack theirs.
func (a *account) archive(files map[string][]byte) []byte {
	var out bytes.Buffer
	if a.windows {
		z := zip.NewWriter(&out)
		for name, data := range files {
			w, _ := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			w.Write(data)
		}
		z.Close()
		return out.Bytes()
	}
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg})
		tw.Write(data)
	}
	tw.Close()
	gz.Close()
	return out.Bytes()
}

// fakeNpm is the npm of the fake node: `npm install --global --prefix P name@version ...` makes the program P/bin/<name> (on Windows
// P\<name>.cmd) of a package called <name>-pkg, which prints its version when asked, as the real package's program does.
func (a *account) fakeNpm() []byte {
	if a.windows {
		return []byte("@echo off\r\nfor /f \"tokens=1,2 delims=@\" %%a in (\"%~5\") do (set pkg=%%a& set ver=%%b)\r\nset prog=%pkg:-pkg=%\r\nif not exist \"%~4\" mkdir \"%~4\"\r\n>\"%~4\\%prog%.cmd\" echo @echo %ver% (Claude Code)\r\n")
	}
	return []byte(`#!/bin/sh
spec=$5; prefix=$4; pkg=${spec%@*}; ver=${spec##*@}; prog=${pkg%-pkg}
mkdir -p "$prefix/bin"
printf '#!/bin/sh\necho "%s (Claude Code)"\n' "$ver" > "$prefix/bin/$prog"
chmod 755 "$prefix/bin/$prog"
`)
}

// toolSet builds the seven pinned tools at the given versions (by name; the default is 1.0.0), each a fake that reports its own
// version, in archives like the publishers'. The needs-you and fomo-agents of the release are served separately.
func (a *account) toolSet(versions map[string]string) []pins.Tool {
	v := func(name string) string {
		if s := versions[name]; s != "" {
			return s
		}
		return "1.0.0"
	}
	exe := func(s string) string {
		if a.windows {
			return s + ".exe"
		}
		return s
	}
	var tools []pins.Tool
	add := func(t pins.Tool, archive []byte, rawFile bool) {
		ext := map[bool]string{false: ".tar.gz", true: ".zip"}[a.windows]
		name := t.Name + "-" + t.Version
		if rawFile {
			ext = ""
		}
		d := pins.Download{URL: a.serve(name+ext, archive), SHA256: sum(archive)}
		t.Linux, t.Windows = d, d
		tools = append(tools, t)
	}
	node := pins.Tool{Name: "node", Version: v("node"), Into: "node24"}
	var nodeFiles map[string][]byte
	if a.windows {
		nodeFiles = map[string][]byte{"node-v/node.exe": a.program("v" + node.Version), "node-v/npm.cmd": a.fakeNpm()}
	} else {
		nodeFiles = map[string][]byte{"node-v/bin/node": a.program("v" + node.Version), "node-v/bin/npm": a.fakeNpm()}
	}
	add(node, a.archive(nodeFiles), false)
	for _, h := range []string{"claude", "opencode"} {
		tools = append(tools, pins.Tool{Name: h, Version: v(h), Npm: h + "-pkg"})
	}
	for _, p := range []struct{ name, said, dir string }{{"rg", "ripgrep %s (fake)", "rg-x/"}, {"fd", "fd %s", "fd-x/"}, {"gitleaks", "%s", ""}} {
		t := pins.Tool{Name: p.name, Version: v(p.name), Program: p.name}
		add(t, a.archive(map[string][]byte{p.dir + exe(p.name): a.program(fmt.Sprintf(p.said, t.Version))}), false)
	}
	jq := pins.Tool{Name: "jq", Version: v("jq"), Program: "jq"}
	add(jq, a.program("jq-"+jq.Version), true)
	return tools
}

// release serves the suite's manifest and the Factory's fomo-agents, needs-you, model-use and cistore for both systems, each saying text.
func (a *account) release(text string) string {
	type file struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	tools := map[string]any{}
	for _, name := range []string{"fomo-agents", "needs-you", "model-use", "cistore"} {
		files := map[string]file{}
		for _, p := range []string{"linux-amd64", "windows-amd64"} {
			body := []byte("#!/bin/sh\necho " + name + " " + text + "\n")
			if a.windows {
				body = a.program(name + " " + text)
			}
			asset := name + "-" + p + "-" + text
			a.serve("download/"+suiteTag+"/"+asset, body)
			files[p] = file{asset, sum(body)}
		}
		tools[name] = map[string]any{"version": "1.0.0", "files": files}
	}
	manifest, _ := json.Marshal(map[string]any{"suite": suiteTag, "tools": tools})
	a.serve("download/"+suiteTag+"/manifest.json", manifest)
	return a.url
}

func (a *account) request(tools []pins.Tool) target.InstallRequest {
	return target.InstallRequest{Remote: a.remote, Pins: tools, Suite: suiteTag, ReleasesURL: a.url}
}

// uploads is how many files the target was sent: a Linux upload is `cat >`, a Windows one reads standard input into a stream.
func (a *account) uploads() int {
	n := 0
	for _, c := range a.srv.Commands() {
		if s := script(c.Line); strings.Contains(s, "cat > ") || strings.Contains(s, "OpenStandardInput") && strings.Contains(s, "$stream") {
			n++
		}
	}
	return n
}

// install runs the plan and the install the way Step 4's command does and returns what was said.
func (a *account) install(tools []pins.Tool) (due target.Due, said []string, err error) {
	q := a.request(tools)
	if due, err = target.PlanInstalls(context.Background(), q, "pc.acct"); err != nil {
		return due, nil, err
	}
	err = target.Install(context.Background(), q, due, func(s string) { said = append(said, s) })
	return due, said, err
}

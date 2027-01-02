package target_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
)

const (
	suiteTag      = "v0.20261217.0"
	chatgptCanary = "chatgpt-canary-7f3a91"
	claudeCanary  = "claude-canary-52bd08"
	paidCanary    = "paid-canary-c41e66"
	projectCanary = "project-secret-canary-90d2"
	targetCanary  = "target-secret-canary-3e77"
	words         = "Fix \"the thing\" with $HOME and $(rm -rf x) it's `done`"
)

var canaries = []string{chatgptCanary, claudeCanary, paidCanary, projectCanary, targetCanary}

// world is a target (a stub ssh server that records every command with its input), the machine's settings, the Monitor's model login
// and the suite release holding pod-login.
type world struct {
	t          *testing.T
	srv        *sshtest.Server
	cfg        config.Config
	tgt        config.Target
	dir        string
	exists     map[string]bool // the folders the target has
	feed       string
	release    string
	model      *modellogin.Source
	privateKey []byte
}

func (w *world) windows() bool { return w.tgt.Windows() }

func newWorld(t *testing.T, goos string, answer modellogin.Answer) *world {
	t.Helper()
	private, public := sshtest.NewKey(t)
	w := &world{t: t, dir: t.TempDir(), exists: map[string]bool{}, privateKey: private}
	w.srv = sshtest.Start(t, public)
	w.srv.Reply = w.reply
	folder, a, b := "/home/u/fomo", "/home/u/a", "/home/u/b"
	if goos == config.Windows {
		folder, a, b = `C:\fomo`, `C:\work\a`, `C:\work\b`
	}
	w.tgt = config.Target{Name: "acct", Address: w.srv.Address, Port: w.srv.Port, User: "u", HostKey: w.srv.HostKey, OS: goos, Folder: folder,
		Products: map[string]string{"alpha": a, "beta": b, "gamma": a + "-gone"}, PathFirst: []string{folder + "/pinned"}}
	w.exists[a], w.exists[b] = true, true
	write := func(name, text string) string {
		p := filepath.Join(w.dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	targetFile := "/home/u/own.env"
	if goos == config.Windows {
		targetFile = `C:\fomo\own.env`
	}
	w.tgt.SecretFiles = []config.SecretFile{{Env: "TARGET_SECRET", File: targetFile}}
	w.feed = filepath.Join(w.dir, "feeds")
	w.cfg = config.Config{SSHKeyFile: filepath.Join(w.dir, "key"), WorkUser: "agent", FeedDir: w.feed, KnownHostsFile: filepath.Join(w.dir, "known_hosts"),
		PaidKeyFile: write("paid.env", "PAID_NAME="+paidCanary+"\n"), PaidKeyName: "PAID_NAME",
		ModelLogin:  &config.ModelLogin{Model: "check-model", ClaudeTokenFile: write("claude.json", `{"token":"`+claudeCanary+`"}`)},
		Session:     &config.Session{ModelFile: "/home/agent/model.env", Note: "The project's note."},
		SecretFiles: []config.SecretFile{{Env: "PROJECT_SECRET", File: "/home/agent/.proj.env"}}, Targets: []config.Target{w.tgt}}
	openai := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if answer.UsePaidKey {
			rw.WriteHeader(http.StatusTooManyRequests)
			rw.Write([]byte(`{"error":{"code":"` + modellogin.LimitCode + `"}}`))
			return
		}
		rw.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	t.Cleanup(openai.Close)
	w.model = &modellogin.Source{
		AskRaw: func(context.Context) (modellogin.Answer, error) { return answer, nil },
		Check: func(ctx context.Context, token string) (modellogin.Verdict, error) {
			return modellogin.Check(ctx, openai.Client(), openai.URL, "check-model", token)
		},
		Switch: modellogin.SwitchFile{Path: filepath.Join(w.dir, "switch.json")},
	}
	w.release = w.releases()
	w.privateKey = private
	return w
}

// releases serves the suite's manifest and a pod-login for each platform, as the release does.
func (w *world) releases() string {
	type file struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	binary := []byte("pod-login-binary")
	sum := sha256.Sum256(binary)
	files := map[string]file{}
	mux := http.NewServeMux()
	for _, p := range []string{"linux-amd64", "windows-amd64"} {
		files[p] = file{"pod-login-" + p, hex.EncodeToString(sum[:])}
		mux.HandleFunc("/download/"+suiteTag+"/pod-login-"+p, func(rw http.ResponseWriter, _ *http.Request) { rw.Write(binary) })
	}
	manifest, _ := json.Marshal(map[string]any{"suite": suiteTag, "tools": map[string]any{"pod-login": map[string]any{"version": "1.0.0", "files": files}}})
	mux.HandleFunc("/download/"+suiteTag+"/manifest.json", func(rw http.ResponseWriter, _ *http.Request) { rw.Write(manifest) })
	s := httptest.NewServer(mux)
	w.t.Cleanup(s.Close)
	return s.URL
}

// script is a recorded command line as the target's shell ran it: a Windows command carries its PowerShell script encoded.
func script(line string) string {
	const prefix = "pwsh -NoProfile -NonInteractive -OutputFormat Text -EncodedCommand "
	if !strings.HasPrefix(line, prefix) {
		return line
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, prefix))
	if err != nil {
		return line
	}
	words := make([]uint16, len(raw)/2)
	for i := range words {
		words[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(words))
}

var (
	linuxUpload   = regexp.MustCompile(`cat > '([^']*)'$`)
	windowsUpload = regexp.MustCompile(`\$path = '([^']*)'`)
	existsCheck   = regexp.MustCompile(`^\[ -d '([^']*)' \]$|Test-Path -LiteralPath '([^']*)' -PathType`)
)

// reply answers what the target's shell would: the machine type, the folders that exist, and the receiver's lines.
func (w *world) reply(line string) (string, uint32, bool) {
	s := script(line)
	switch {
	case s == "uname -m":
		return "x86_64\n", 0, true
	case line == w.receiverLine() || line == w.receiverLine("prepare-opencode"):
		return "opencode: created\n", 0, true
	}
	if m := existsCheck.FindStringSubmatch(s); m != nil {
		dir := m[1] + m[2]
		switch {
		case w.exists[dir]:
			return "", 0, true
		case w.windows():
			return "", 3, true
		}
		return "", 1, true
	}
	return "", 0, false
}

func (w *world) receiverLine(args ...string) string {
	r := target.Remote{Target: w.tgt}
	program := r.Join("bin", "pod-login")
	if w.windows() {
		program += ".exe"
	}
	return r.ReceiverLine(program, args...)
}

// uploads are the files put on the target, by path, with their text.
func (w *world) uploads() map[string]string {
	out := map[string]string{}
	for _, c := range w.srv.Commands() {
		s := script(c.Line)
		if m := linuxUpload.FindStringSubmatch(s); m != nil {
			out[m[1]] = c.Stdin
		} else if m := windowsUpload.FindStringSubmatch(s); m != nil && strings.Contains(s, "OpenStandardInput") {
			out[m[1]] = c.Stdin
		}
	}
	return out
}

func (w *world) remote() target.Remote {
	w.t.Helper()
	client, err := podssh.NewClient(w.privateKey)
	if err != nil {
		w.t.Fatal(err)
	}
	return target.Remote{Client: client, Target: w.tgt}
}

func (w *world) login(harness string) ([]string, error) {
	w.cfg.Targets = []config.Target{w.tgt}
	env := map[string]string{"PROJECT_SECRET": "KEY=" + projectCanary, "TARGET_SECRET": "KEY=" + targetCanary}
	return target.Login(context.Background(), target.LoginRequest{Config: w.cfg, Target: w.tgt, Harness: harness, Remote: w.remote(), Model: w.model,
		Getenv: func(k string) string { return env[k] }, Suite: suiteTag, ReleasesURL: w.release})
}

// noCanary: no secret is in any command line the target was sent, nor in what the caller is told.
func (w *world) noCanary(extra ...string) {
	w.t.Helper()
	texts := append([]string{}, extra...)
	for _, c := range w.srv.Commands() {
		texts = append(texts, c.Line, script(c.Line))
	}
	for _, text := range texts {
		for _, canary := range canaries {
			if strings.Contains(text, canary) {
				w.t.Errorf("%q holds a secret", text)
			}
		}
	}
}

// Claims 1 and 7 for both systems, and the done-when's "the same files and record as a pod would": a Windows target and a Linux
// target each get the target's own secret file, the model file with Claude's token, pod-login for the system, the ChatGPT login pushed as opencode (a Claude Code target has only the second push) and a feed record marked local that names the pinned known-hosts file; nothing secret is on a command line. The
// project's pod paths go to the Linux target only.
func TestALoginDeliversTheSameFilesAndRecordAWindowsAndALinuxTargetEach(t *testing.T) {
	for _, goos := range []string{config.Linux, config.Windows} {
		t.Run(goos, func(t *testing.T) {
			w := newWorld(t, goos, modellogin.Answer{V: 1, Token: chatgptCanary})
			notes, err := w.login("claude")
			if err != nil {
				t.Fatal(err)
			}
			up := w.uploads()
			r := w.remote()
			want := map[string]string{w.tgt.SecretFiles[0].File: "KEY=" + targetCanary + "\n", r.Join("model.env"): "CLAUDE_CODE_OAUTH_TOKEN=" + claudeCanary + "\n"}
			program := r.Join("bin", "pod-login")
			if w.windows() {
				program += ".exe"
			} else {
				want["/home/agent/.proj.env"] = "KEY=" + projectCanary + "\n"
			}
			want[program] = "pod-login-binary"
			for file, text := range want {
				if up[file] != text {
					t.Errorf("%s holds %q, want %q (uploads %v)", file, up[file], text, keys(up))
				}
			}
			if w.windows() && (up["/home/agent/.proj.env"] != "" || !strings.Contains(strings.Join(notes, "\n"), "were not sent to the Windows target")) {
				t.Errorf("a pod's path went to a Windows target, or was dropped without a word: %v", notes)
			}
			var pushes []string
			receiver := r.ReceiverLine(program)
			for _, c := range w.srv.Commands() {
				if c.Line == receiver {
					pushes = append(pushes, c.Stdin)
				}
			}
			if len(pushes) != 1 || pushes[0] != `{"access":"`+chatgptCanary+`","harness":"opencode"}`+"\n" {
				t.Errorf("the pushes are %q", pushes)
			}
			data, err := os.ReadFile(filepath.Join(w.feed, "dev_pod_feed-acct.json"))
			if err != nil {
				t.Fatal(err)
			}
			var rec map[string]any
			json.Unmarshal(data, &rec)
			wantRec := map[string]any{"name": "acct", "address": w.tgt.Address, "port": float64(w.tgt.Port), "user": "u", "harness": "opencode", "key_file": w.cfg.SSHKeyFile,
				"known_hosts": w.cfg.KnownHostsFile, "receiver": receiver, "local": true}
			if len(rec) != len(wantRec) {
				t.Errorf("the record is %v", rec)
			}
			for k, v := range wantRec {
				if rec[k] != v {
					t.Errorf("record %s is %v, want %v", k, rec[k], v)
				}
			}
			if pinned, _ := os.ReadFile(w.cfg.KnownHostsFile); !strings.Contains(string(pinned), "[127.0.0.1]:") || !strings.Contains(string(pinned), strings.Fields(w.srv.HostKey)[1]) {
				t.Errorf("the known-hosts file holds %q", pinned)
			}
			w.noCanary(string(data), strings.Join(notes, "\n"))
		})
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Claim: the paid route is refused for a target, before anything is sent, and the key is in no message.
func TestTheRouteIsRefusedBeforeAnythingIsSentWhenItIsThePaidKey(t *testing.T) {
	w := newWorld(t, config.Linux, modellogin.Answer{V: 1, Token: chatgptCanary, UsePaidKey: true})
	_, err := w.login("opencode")
	if err == nil || !strings.Contains(err.Error(), "paid key") {
		t.Fatalf("the paid route was not refused: %v", err)
	}
	if n := len(w.srv.Commands()); n != 0 {
		t.Errorf("%d commands were sent", n)
	}
	if _, statErr := os.Stat(filepath.Join(w.feed, "dev_pod_feed-acct.json")); statErr == nil {
		t.Error("a record was written")
	}
	w.noCanary(err.Error())
}

// Claim: a target whose host key is not the machine file's pin is refused before a byte is sent, by a login and by a session.
func TestATargetThatShowsAnotherHostKeyIsRefusedBeforeAnythingIsSent(t *testing.T) {
	w := newWorld(t, config.Linux, modellogin.Answer{V: 1, Token: chatgptCanary})
	_, other := sshtest.NewKey(t) // any other key line: the pin is not the server's
	w.tgt.HostKey = other
	if _, err := w.login("claude"); err == nil || !strings.Contains(err.Error(), "host key") {
		t.Errorf("the login: %v", err)
	}
	task, _ := session.ForPlan("p1")
	err := target.Start(context.Background(), w.request(task, "claude", []target.Product{{Repo: "alpha", Root: "."}}, nil, "", ""))
	if err == nil || !strings.Contains(err.Error(), "host key") {
		t.Errorf("the session: %v", err)
	}
	if n := len(w.srv.Commands()); n != 0 {
		t.Errorf("%d commands reached a target with another host key", n)
	}
}

// openTab records the Herdr tab a session opens.
type openTab struct{ argv [][]string }

func (o *openTab) Has(program string) bool { return program == "herdr-app" }
func (o *openTab) Run(_ context.Context, argv []string, _ time.Duration) (int, string, error) {
	o.argv = append(o.argv, argv)
	return 0, "", nil
}

func (w *world) request(task session.Task, harness string, products []target.Product, plan *target.Product, cwd, token string) target.SessionRequest {
	w.cfg.Targets = []config.Target{w.tgt}
	return target.SessionRequest{Config: w.cfg, Target: w.tgt, Task: task, Harness: harness, Remote: w.remote(), Products: products, Plan: plan, Cwd: cwd,
		ProgressToken: token, Local: &openTab{}, Say: func(string) {}}
}

// Claims 3, 4, 5 and 12 as far as dev-pod goes: the launcher line names each product by both parts with its clone, in the order
// given, the folder to start in and the progress token's file as they were given; the owner's words reach the target as the
// prompt file's input and are on no command line; a product with no clone is one warning and skipped, and the plan's product
// with none is refused before the launcher or the prompt is sent.
func TestASessionLineNamesEachProductAndCarriesNoPromptTextOrSecret(t *testing.T) {
	for _, goos := range []string{config.Linux, config.Windows} {
		t.Run(goos, func(t *testing.T) {
			w := newWorld(t, goos, modellogin.Answer{V: 1, Token: chatgptCanary})
			task, _ := session.ForQuickFix("ABC-12", words)
			a, b, gone := target.Product{Repo: "alpha", Root: "."}, target.Product{Repo: "beta", Root: "."}, target.Product{Repo: "gamma", Root: "."}
			tab, said := &openTab{}, []string{}
			q := w.request(task, "claude", []target.Product{b, gone, a}, &a, "", "/tokens/progress.json")
			if w.windows() {
				q.ProgressToken = `C:\tokens\progress.json`
			}
			q.Local, q.Say = tab, func(s string) { said = append(said, s) }
			q.Config.KnownHostsFile = filepath.Join(w.dir, "Application Support", "known_hosts")
			if err := target.Start(context.Background(), q); err != nil {
				t.Fatal(err)
			}
			if len(said) != 2 || !strings.Contains(said[0], "product gamma:. has no clone on the target acct") {
				t.Errorf("said %q", said)
			}
			var space struct{ Argv []string }
			json.Unmarshal([]byte(tab.argv[0][3]), &space)
			line := space.Argv[len(space.Argv)-1]
			if known := `UserKnownHostsFile="` + filepath.ToSlash(q.Config.KnownHostsFile) + `"`; !slices.Contains(space.Argv, known) {
				t.Errorf("the ssh arguments %q do not hold %s", space.Argv, known)
			}
			ac, bc := w.tgt.Products["alpha"], w.tgt.Products["beta"]
			wantLine := `'` + w.remote().Join("fomo-session") + `' claude --prompt-file '` + w.remote().Join("prompts", "abc-12.txt") + `' --product 'beta:.=` + bc + `' --product 'alpha:.=` + ac +
				`' --cwd '` + ac + `' --progress-token '/tokens/progress.json'`
			if w.windows() {
				wantLine = `pwsh -NoProfile -File "C:\fomo\fomo-session.ps1" claude -PromptFile "C:\fomo\prompts\abc-12.txt" -Products "beta:.=` + bc + `|alpha:.=` + ac + `" -Cwd "` + ac +
					`" -ProgressToken "C:\tokens\progress.json"`
			}
			if line != wantLine {
				t.Errorf("the launcher line is\n%s\nwant\n%s", line, wantLine)
			}
			up := w.uploads()
			prompt := up[w.remote().Join("prompts", "abc-12.txt")]
			if !strings.Contains(prompt, words) || !strings.HasSuffix(prompt, "The project's note.") {
				t.Errorf("the prompt file holds %q", prompt)
			}
			if launcher := up[w.remote().Join(map[bool]string{true: "fomo-session.ps1", false: "fomo-session"}[w.windows()])]; !strings.Contains(launcher, "FOMO_PLACE") {
				t.Errorf("no launcher was placed: %q", launcher)
			}
			for _, c := range w.srv.Commands() {
				if strings.Contains(c.Line, "Fix") || strings.Contains(script(c.Line), words) {
					t.Errorf("the owner's words are on a command line: %q", c.Line)
				}
			}
			for _, arg := range tab.argv[0] {
				if strings.Contains(arg, "Fix") {
					t.Errorf("the owner's words are in the tab's command: %q", arg)
				}
			}
			w.noCanary()
		})
	}
	for _, goos := range []string{config.Linux, config.Windows} {
		t.Run("a product the entry does not list starts in the target folder on "+goos, func(t *testing.T) {
			w := newWorld(t, goos, modellogin.Answer{V: 1, Token: chatgptCanary})
			delete(w.tgt.Products, "gamma")
			dir := w.tgt.Folder + map[bool]string{true: `\`, false: "/"}[w.windows()] + "gamma"
			w.exists[dir] = true
			task, _ := session.ForQuickFix("ABC-12", words)
			g := target.Product{Repo: "gamma", Root: "."}
			tab := &openTab{}
			q := w.request(task, "claude", []target.Product{g}, &g, "", "")
			q.Local = tab
			if err := target.Start(context.Background(), q); err != nil {
				t.Fatal(err)
			}
			var space struct{ Argv []string }
			json.Unmarshal([]byte(tab.argv[0][3]), &space)
			if line := space.Argv[len(space.Argv)-1]; !strings.Contains(line, "gamma:.="+dir) {
				t.Errorf("the launcher line %q does not name gamma's default clone %s", line, dir)
			}
		})
	}
	t.Run("the plan's product has no clone", func(t *testing.T) {
		w := newWorld(t, config.Linux, modellogin.Answer{V: 1, Token: chatgptCanary})
		task, _ := session.ForPlan("p1")
		gone, b := target.Product{Repo: "gamma", Root: "."}, target.Product{Repo: "beta", Root: "."}
		err := target.Start(context.Background(), w.request(task, "claude", []target.Product{b, gone}, &gone, "", ""))
		if err == nil || !strings.Contains(err.Error(), "plan's product gamma:. has no clone") {
			t.Errorf("the plan's product with no clone: %v", err)
		}
		if n := len(w.uploads()); n != 0 {
			t.Errorf("%d files were put on the target before the refusal", n)
		}
	})
}

// Claim 1: a root other than "." or a malformed product is refused with its words, and a product is written with both parts.
func TestAProductWithARootOtherThanTheRepositoryRootIsRefused(t *testing.T) {
	for _, s := range []string{"repo:sub", "repo:sub/dir", "repo:..", "repo:./x"} {
		if _, err := target.ParseProduct(s); err == nil || !strings.Contains(err.Error(), "roots other than \".\" wait for monorepo support") {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", ":.", "repo:", "re po", "-x"} {
		if _, err := target.ParseProduct(s); err == nil || strings.Contains(err.Error(), "monorepo") {
			t.Errorf("%q: %v", s, err)
		}
	}
	for s, want := range map[string]string{"repo": "repo:.", "repo:.": "repo:.", "my.repo-2": "my.repo-2:."} {
		if p, err := target.ParseProduct(s); err != nil || p.String() != want {
			t.Errorf("%q: %v, %v", s, p, err)
		}
	}
}

// Claim 2: with no --product the plan's product is the repository the plan's worktree belongs to, not the worktree's folder.
func TestTheDefaultProductIsTheRepositoryAWorktreeBelongsTo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	repo, tree := filepath.Join(dir, "my-repo"), filepath.Join(dir, "worktrees", "a-plan")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	for _, at := range []string{repo, tree} {
		if p, err := target.ProductOf(context.Background(), at); err != nil || p.String() != "my-repo:." {
			t.Errorf("%s: %v, %v", at, p, err)
		}
	}
	if _, err := target.ProductOf(context.Background(), dir); err == nil {
		t.Error("a folder in no repository has a product")
	}
}

// The product is named by the origin remote when there is one, whatever the clone's folder is called.
func TestTheDefaultProductIsNamedByTheOriginRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for _, url := range []string{"https://example.com/owner/my-repo.git", "git@example.com:owner/my-repo.git", "https://example.com/owner/my-repo"} {
		clone := filepath.Join(t.TempDir(), "checkout-3")
		for _, args := range [][]string{{"init", "-q", clone}, {"-C", clone, "remote", "add", "origin", url}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		if p, err := target.ProductOf(context.Background(), clone); err != nil || p.String() != "my-repo:." {
			t.Errorf("%s: %v, %v", url, p, err)
		}
	}
}

// Claim 8: the file a Windows target's user is sent (the model file holds Claude's token) is readable by that user alone: the
// upload's own script is run for real, and the file's access list is one entry for this user with inheritance cut.
func TestAWindowsTargetsUploadIsReadableByItsUserAlone(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("access lists are Windows'")
	}
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell 7 is not installed here")
	}
	w := newWorld(t, config.Windows, modellogin.Answer{V: 1, Token: chatgptCanary})
	file := filepath.Join(t.TempDir(), "sub", "model.env")
	if err := w.remote().Upload(context.Background(), file, []byte("CLAUDE_CODE_OAUTH_TOKEN="+claudeCanary+"\n")); err != nil {
		t.Fatal(err)
	}
	cmds := w.srv.Commands()
	args := strings.Fields(cmds[len(cmds)-1].Line)[1:] // the recorded command, run by this machine's PowerShell
	// The second run replaces the file the first made, as every later session's upload does.
	for range 2 {
		run := exec.Command(pwsh, args...)
		run.Stdin = strings.NewReader(cmds[len(cmds)-1].Stdin)
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if data, _ := os.ReadFile(file); string(data) != cmds[len(cmds)-1].Stdin {
		t.Errorf("the file holds %q", data)
	}
	probe := `$a = Get-Acl -LiteralPath $args[0]; "protected=$($a.AreAccessRulesProtected)"; "rules=$(@($a.Access).Count)"; "who=$(@($a.Access)[0].IdentityReference.Value)"; "me=$([Security.Principal.WindowsIdentity]::GetCurrent().Name)"`
	script := filepath.Join(t.TempDir(), "probe.ps1")
	os.WriteFile(script, []byte(probe), 0o644)
	var out bytes.Buffer
	cmd := exec.Command(pwsh, "-NoProfile", "-File", script, file)
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(out.String(), "\r", ""), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			got[k] = v
		}
	}
	if got["protected"] != "True" || got["rules"] != "1" || !strings.EqualFold(got["who"], got["me"]) {
		t.Errorf("the access list is %v", got)
	}
}

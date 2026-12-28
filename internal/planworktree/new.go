// Package planworktree makes a plan's worktree: the branch wip/<plan> as a git worktree beside the main checkout, with
// the files and .env the project's [plan] table names and a push identity of its own. A failed run undoes what it made.
package planworktree

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// planName is the only form of a plan name.
var planName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Pointers are the keys that name the secrets and settings files, and the identity (a name, never a secret) that
// picks the Factory's per-identity file: always kept in a worktree's .env.
var Pointers = []string{"SECRETS_FILES", "SETTINGS_FILE", "FOMO_IDENTITY"}

// Options is one `new`.
type Options struct {
	Main         string // the main checkout, absolute
	Plan         string
	Config       planconf.Plan
	SettingsFrom string    // the checkout supplying the launcher and the App; "" takes the table's, else Main
	GOOS         string    // the system whose copy entries apply; "" is this one
	Stderr       io.Writer // notes ("carrying on from ...")

	Fetched    func()       // called once origin's base is fetched, so the caller can check the main checkout against it
	BeforeAdd  func() error // the caller's last refusal, after every check and before anything is made
	afterCheck func()       // a test's hook: another run's work between the checks and `git worktree add`
}

// Binary is the push helper a settings checkout holds: <checkout>/.fomo-bin/fomo, fomo.exe on Windows.
func Binary(settingsCheckout, goos string) string {
	name := "fomo"
	if goos == "windows" {
		name += ".exe"
	}
	return filepath.Join(settingsCheckout, ".fomo-bin", name)
}

func git(repo string, args ...string) (string, error) {
	out, err := command.New("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("git %s: %s", args[0], text)
	}
	return text, nil
}

// New makes the worktree and returns its path. Every refusal comes before anything is made; a failure after that
// removes the worktree folder and the local branch this run made, and only those.
func New(o Options) (made string, err error) {
	goos := o.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	p, plan, branch := o.Config, o.Plan, "wip/"+o.Plan
	tree := filepath.Join(planconf.Under(o.Main, p.Worktrees), plan)
	settings, sourceEnv, classes, err := o.check(goos, tree, branch)
	if err != nil {
		return "", err
	}
	start, err := startPoint(o.Main, branch, p.Base)
	if err != nil {
		return "", err
	}
	if o.Fetched != nil {
		o.Fetched()
	}
	if o.BeforeAdd != nil {
		if err := o.BeforeAdd(); err != nil {
			return "", err
		}
	}
	if strings.HasPrefix(start, "origin/wip/") {
		fmt.Fprintf(o.stderr(), "carrying on from %s\n", start)
	}
	if o.afterCheck != nil {
		o.afterCheck()
	}
	_, lstatErr := os.Lstat(tree)
	// --no-track: wip/<plan> is not a branch of origin's base, whichever it starts from.
	if _, err := git(o.Main, "worktree", "add", "--no-track", "-b", branch, tree, start); err != nil {
		undoFailedAdd(o.Main, tree, branch, start, lstatErr == nil)
		return "", fmt.Errorf("git worktree add failed: %w", err)
	}
	// The add succeeded, so the folder and the branch under these names are this run's.
	defer func() {
		if err != nil {
			undo(o.Main, tree, branch)
		}
	}()
	for _, c := range p.Copy {
		if appliesTo(c, goos) {
			if err = copyPath(filepath.Join(o.Main, filepath.FromSlash(c.Path)), filepath.Join(tree, filepath.FromSlash(c.Path))); err != nil {
				return "", err
			}
		}
	}
	if sourceEnv != nil {
		if err = writeEnv(tree, p, plan, classes, sourceEnv, o.Main); err != nil {
			return "", err
		}
	}
	if err = setPushIdentity(o.Main, tree, Binary(settings, goos), settings); err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Join(tree, "logs"), 0o755); err != nil {
		return "", err
	}
	return tree, nil
}

func (o Options) stderr() io.Writer {
	if o.Stderr == nil {
		return io.Discard
	}
	return o.Stderr
}

// check refuses what would make `new` fail or half-succeed, before anything is made: a bad name, an existing branch or
// folder, a missing .env (only when the table names keys), a missing required file, a settings checkout that is no
// folder. It returns the settings checkout, the source .env's pairs (without a key table, only when it holds a pointer) and the key classes.
func (o Options) check(goos, tree, branch string) (settings string, sourceEnv map[string]string, classes map[string]string, err error) {
	if !planName.MatchString(o.Plan) {
		return "", nil, nil, fmt.Errorf("plan name %q: use lower-case letters, digits and hyphens", o.Plan)
	}
	if _, e := git(o.Main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); e == nil {
		return "", nil, nil, fmt.Errorf("branch %s already exists", branch)
	}
	if _, e := os.Lstat(tree); e == nil {
		return "", nil, nil, fmt.Errorf("%s already exists", tree)
	}
	settings = o.SettingsFrom
	if settings == "" && o.Config.SettingsCheckout != "" {
		settings = planconf.Under(o.Main, o.Config.SettingsCheckout)
	}
	if settings == "" {
		settings = o.Main
	}
	if st, e := os.Stat(settings); e != nil || !st.IsDir() {
		return "", nil, nil, fmt.Errorf("the settings checkout %s is not a folder", settings)
	}
	if st, e := os.Stat(Binary(settings, goos)); e != nil || st.IsDir() {
		return "", nil, nil, fmt.Errorf("%s is missing: run fomo-agents install in %s", Binary(settings, goos), settings)
	}
	if o.Config.KeyTable != "" {
		if classes, err = o.Config.KeyClasses(o.Main); err != nil {
			return "", nil, nil, err
		}
		file := filepath.Join(o.Main, ".env")
		data, e := os.ReadFile(file)
		if e != nil {
			return "", nil, nil, fmt.Errorf("%s is missing", file)
		}
		if sourceEnv, err = secretfile.Parse(string(data), file); err != nil {
			return "", nil, nil, err
		}
	} else if sourceEnv, err = pointersOf(o.Main); err != nil {
		return "", nil, nil, err
	}
	for _, c := range o.Config.Copy {
		if !c.Required || !appliesTo(c, goos) {
			continue
		}
		if _, e := os.Stat(filepath.Join(o.Main, filepath.FromSlash(c.Path))); e != nil {
			return "", nil, nil, fmt.Errorf("%s is missing (required by [plan] copy)", filepath.Join(o.Main, filepath.FromSlash(c.Path)))
		}
	}
	return settings, sourceEnv, classes, nil
}

// pointersOf is the pointers of the main checkout's .env, for a project with no key table: nil when the file is not there or
// holds none, so no .env is made for nothing.
func pointersOf(main string) (map[string]string, error) {
	file := filepath.Join(main, ".env")
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil
	}
	pairs, err := secretfile.Parse(string(data), file)
	if err != nil {
		return nil, err
	}
	for k := range pairs {
		if slices.Contains(Pointers, k) && pairs[k] != "" {
			return pairs, nil
		}
	}
	return nil, nil
}

func appliesTo(c planconf.CopyFile, goos string) bool {
	return len(c.OS) == 0 || slices.Contains(c.OS, goos)
}

// startPoint is where the new branch starts: "origin/<branch>" when origin has that branch with work not yet on its
// base (a plan whose pod is gone, or whose landing failed, carries on from what was pushed, never rebased), else
// "origin/<base>", fetched now so an old clone does not start the plan from a stale base. A refusal when origin cannot
// be asked or fetched from.
func startPoint(main, branch, base string) (string, error) {
	listed, err := git(main, "ls-remote", "origin", "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("origin could not be asked whether it has %s: %s", branch, listed)
	}
	spec := func(b string) string { return fmt.Sprintf("+refs/heads/%s:refs/remotes/origin/%s", b, b) }
	specs := []string{spec(base)}
	if listed != "" {
		specs = append(specs, spec(branch))
	}
	if out, err := git(main, append([]string{"fetch", "origin"}, specs...)...); err != nil {
		return "", fmt.Errorf("origin's %s could not be fetched: %s", base, out)
	}
	if listed != "" {
		if _, err := git(main, "merge-base", "--is-ancestor", "origin/"+branch, "origin/"+base); err != nil {
			return "origin/" + branch, nil
		}
	}
	return "origin/" + base, nil
}

// undo removes the worktree folder and the local branch of a worktree this run made.
func undo(main, tree, branch string) {
	_, _ = git(main, "worktree", "remove", "--force", tree)
	_ = os.RemoveAll(tree)
	_, _ = git(main, "worktree", "prune")
	_, _ = git(main, "branch", "-D", branch)
}

// undoFailedAdd cleans up after a `git worktree add` that failed, removing only what this run made: nothing when a
// worktree already uses the path or the branch (another run made them), else the branch if it points at start, and the
// folder if this run created it and it is empty. It never force-removes a worktree.
func undoFailedAdd(main, tree, branch, start string, folderExisted bool) {
	if used, err := worktreeUses(main, tree, branch); err != nil || used {
		return
	}
	if at, err := git(main, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if want, err := git(main, "rev-parse", "--verify", "--quiet", start+"^{commit}"); err == nil && at == want {
			_, _ = git(main, "branch", "-D", branch)
		}
	}
	if !folderExisted {
		_ = os.Remove(tree)
	}
}

// worktreeUses is whether a worktree of main is at path or has branch checked out.
func worktreeUses(main, path, branch string) (bool, error) {
	out, err := git(main, "worktree", "list", "--porcelain")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "branch refs/heads/"+branch {
			return true, nil
		}
		if p, ok := strings.CutPrefix(line, "worktree "); ok && samePath(p, path) {
			return true, nil
		}
	}
	return false, nil
}

func samePath(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// setPushIdentity makes the tree's `git push` go over https as the App, in the tree's own config (extensions.worktreeConfig),
// so the main checkout and its own pushes stay as they are. The empty helper resets the machine's list; fetches keep
// origin's url.
func setPushIdentity(main, tree, binary, settings string) error {
	if _, err := git(main, "config", "extensions.worktreeConfig", "true"); err != nil {
		return err
	}
	origin, err := git(main, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	for _, args := range [][]string{
		{"config", "--worktree", "remote.origin.pushurl", httpsURL(origin)},
		{"config", "--worktree", githubapp.CredentialKey, ""},
		{"config", "--worktree", "--add", githubapp.CredentialKey, githubapp.HelperCommand(binary, settings)},
	} {
		if _, err := git(tree, args...); err != nil {
			return err
		}
	}
	return nil
}

var sshForm = regexp.MustCompile(`^(?:ssh://)?git@github\.com[:/](.+)$`)

// httpsURL is url as https: GitHub's ssh forms become https://github.com/<owner>/<name>.git; any other url is kept.
func httpsURL(url string) string {
	if m := sshForm.FindStringSubmatch(url); m != nil {
		return "https://github.com/" + m[1]
	}
	return url
}

// writeEnv writes the tree's .env as a new file (a copy of a hidden source on Windows cannot be reopened for writing):
// the per-place keys of the source, the secrets-file pointers and the data key; then compares it with the source by key
// names only.
func writeEnv(tree string, p planconf.Plan, plan string, classes, source map[string]string, main string) error {
	kept := keep(p, classes, source)
	if p.DataKey != "" {
		kept[p.DataKey] = filepath.Join(planconf.Under(main, p.Data), plan)
	}
	text, err := dump(kept)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tree, ".env"), []byte(text), 0o600); err != nil {
		return err
	}
	written, err := secretfile.Parse(text, "the new .env")
	if err != nil {
		return err
	}
	want := keep(p, classes, source)
	var changed []string
	for k := range kept {
		if k != p.DataKey && written[k] != want[k] {
			changed = append(changed, k)
		}
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return fmt.Errorf("%s: the .env copy differs from the original in: %s", tree, strings.Join(changed, ", "))
	}
	return nil
}

// keep is the pairs of source a worktree keeps: the keys of the project's class and the pointers.
func keep(p planconf.Plan, classes, source map[string]string) map[string]string {
	kept := map[string]string{}
	for k, v := range source {
		if (p.KeyTable != "" && classes[k] == p.KeyClass) || slices.Contains(Pointers, k) {
			kept[k] = v
		}
	}
	return kept
}

// dump is the text of a .env that secretfile.Parse reads back as values: a value is quoted only when the bare form
// would not survive.
func dump(values map[string]string) (string, error) {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := values[k]
		switch {
		case strings.ContainsAny(v, "\r\n"):
			return "", fmt.Errorf("%s: the value has a line break and cannot be written (the value is not shown)", k)
		case v == strings.TrimSpace(v) && !strings.HasPrefix(v, "'") && !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, "#") && !strings.Contains(v, " #") && !strings.Contains(v, "\t#"):
			fmt.Fprintf(&b, "%s=%s\n", k, v)
		case !strings.Contains(v, `"`):
			fmt.Fprintf(&b, "%s=\"%s\"\n", k, v)
		case !strings.Contains(v, "'"):
			fmt.Fprintf(&b, "%s='%s'\n", k, v)
		default:
			return "", fmt.Errorf("%s: the value has both quote marks and cannot be written (the value is not shown)", k)
		}
	}
	return b.String(), nil
}

// copyPath copies a file or a folder; a missing source is skipped (an optional entry).
func copyPath(src, dst string) error {
	info, err := os.Stat(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, info.Mode().Perm())
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

package target

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// Runner runs a script of its machine's own system with the given input and returns what it printed; a nonzero exit is an error.
// A Remote is one; a pod's work user can be another, so a pod's clone is made by the same code.
type Runner interface {
	Run(ctx context.Context, script string, stdin []byte) (string, error)
}

// GitHub is where a clone comes from unless a test says otherwise.
const GitHub = "https://github.com"

// CloneRequest is one repository to have on a machine.
type CloneRequest struct {
	Run Runner
	// Windows says the machine runs PowerShell 7 rather than sh.
	Windows bool
	// Repo is owner/name, Dir the clone's absolute path on the machine, BaseURL the host (GitHub when empty).
	Repo, Dir, BaseURL string
	// Token is a read-only token for that one repository, "" for an anonymous clone. It reaches git only as the script's input,
	// in the environment of the one process that needs it.
	Token string
}

// cloneToken is the environment variable the token is read into: git's helper reads it, and nothing writes it anywhere.
const cloneToken = "FOMO_CLONE_TOKEN"

// helper is a credential helper written for the one command: it answers with the token from the environment, so the token is in
// no git configuration and in no command line.
const helper = `!f() { echo username=x-access-token; echo password=$` + cloneToken + `; }; f`

// cloneRead is what the token for a first clone may do: read one repository's contents.
var cloneRead = githubapp.Permissions{"contents": "read", "metadata": "read"}

// MintCloneToken is a read-only token for the one repository ("owner/name"), made on the caller's side from the App's settings.
// With no settings it is "": the clone is anonymous. baseURL is GitHub's API unless a test sets it.
func MintCloneToken(ctx context.Context, s *githubapp.Settings, repo, baseURL string) (string, error) {
	if s == nil {
		return "", nil
	}
	c := &githubapp.Client{ClientID: s.ClientID, KeyFile: s.KeyFile, Repo: repo, Permissions: cloneRead, BaseURL: baseURL}
	token, err := c.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("a read-only token for %s could not be made (%v)", repo, err)
	}
	return token, nil
}

// Clone has the repository's full clone in Dir and returns one line saying what was done. A missing clone is cloned. An existing
// one is moved forward only when it is on the repository's default branch with no local change and nothing of its own to
// lose; otherwise it is left as it is and the line says why. The token is scrubbed from every error.
func Clone(ctx context.Context, q CloneRequest) (string, error) {
	line, _, err := CloneChange(ctx, q)
	return line, err
}

// CloneChange is Clone that also says whether it changed the machine: a clone made, or a clone moved forward.
func CloneChange(ctx context.Context, q CloneRequest) (line string, changed bool, err error) {
	line, changed, err = q.clone(ctx)
	if err != nil {
		return "", false, errors.New(scrub.Text(err.Error(), q.Token))
	}
	return line, changed, nil
}

func (q CloneRequest) clone(ctx context.Context) (string, bool, error) {
	url := strings.TrimSuffix(q.BaseURL, "/")
	if url == "" {
		url = GitHub
	}
	url += "/" + q.Repo + ".git"
	if ok, err := q.exists(ctx); err != nil {
		return "", false, err
	} else if !ok {
		args := []string{"clone", "--quiet", url, q.Dir}
		if q.Token == "" {
			args = append([]string{"-c", "credential.helper="}, args...) // an anonymous clone never asks the machine's helper (Git Credential Manager fails in an ssh session)
		}
		if _, err := q.git(ctx, "", args...); err != nil {
			return "", false, fmt.Errorf("%s could not be cloned (%v)", q.Repo, err)
		}
		return fmt.Sprintf("clone: %s cloned to %s", q.Repo, q.Dir), true, nil
	}
	dir := q.Dir
	left := func(why string) (string, bool, error) {
		return fmt.Sprintf("clone: %s left as it is: %s", q.Repo, why), false, nil
	}
	branch, err := q.git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return left("no branch is checked out")
	}
	if changed, err := q.git(ctx, dir, "status", "--porcelain"); err != nil || strings.TrimSpace(changed) != "" {
		return left("it has local changes")
	}
	def, err := q.defaultBranch(ctx)
	if err != nil {
		return left(err.Error())
	}
	if branch != def {
		return left(fmt.Sprintf("it is on %s, the default branch is %s", branch, def))
	}
	if q.Token != "" {
		// The token is the caller's, for this repository only: an origin elsewhere is never sent it.
		origin, err := q.git(ctx, dir, "remote", "get-url", "origin")
		if err != nil {
			return "", false, fmt.Errorf("%s: its origin could not be read (%v)", q.Repo, err)
		}
		if !q.isOrigin(origin) {
			return left(fmt.Sprintf("its origin is %s, not %s", origin, q.Repo))
		}
	}
	before, err := q.git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", false, err
	}
	if _, err := q.git(ctx, dir, "fetch", "--quiet", "origin"); err != nil {
		return "", false, fmt.Errorf("%s could not be fetched (%v)", q.Repo, err)
	}
	if _, mergeErr := q.git(ctx, dir, "merge", "--quiet", "--ff-only", "origin/"+def); mergeErr != nil {
		if ahead, err := q.git(ctx, dir, "rev-list", "--count", "origin/"+def+"..HEAD"); err == nil && ahead != "" && ahead != "0" {
			return left("it has commits origin does not")
		}
		return "", false, fmt.Errorf("%s could not be moved forward (%v)", q.Repo, mergeErr)
	}
	after, err := q.git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", false, err
	}
	if before == after {
		return fmt.Sprintf("clone: %s is up to date", q.Repo), false, nil
	}
	return fmt.Sprintf("clone: %s moved forward %s..%s", q.Repo, short7(before), short7(after)), true, nil
}

// isOrigin is whether origin, an https, ssh or scp-style address, names this request's repository on its host. A web address is
// compared with the host's port, an ssh one by host name only.
func (q CloneRequest) isOrigin(origin string) bool {
	base := q.BaseURL
	if base == "" {
		base = GitHub
	}
	bu, err := url.Parse(base)
	if err != nil {
		return false
	}
	var host, path string
	switch {
	case strings.Contains(origin, "://"):
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		host, path = u.Hostname(), u.Path
		if u.Scheme == "http" || u.Scheme == "https" {
			host = u.Host
		}
	default: // git@github.com:owner/name.git
		host, path, _ = strings.Cut(origin[strings.LastIndex(origin, "@")+1:], ":")
	}
	want := bu.Hostname()
	if strings.HasPrefix(origin, "http") {
		want = bu.Host
	}
	return strings.EqualFold(host, want) && strings.EqualFold(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), q.Repo)
}

func short7(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}

// defaultBranch is the branch origin's HEAD names, found from the clone's own record of it and, when it has none, from origin.
func (q CloneRequest) defaultBranch(ctx context.Context) (string, error) {
	head, err := q.git(ctx, q.Dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		if _, err := q.git(ctx, q.Dir, "remote", "set-head", "origin", "--auto"); err != nil {
			return "", errors.New("the default branch is not known")
		}
		if head, err = q.git(ctx, q.Dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err != nil {
			return "", errors.New("the default branch is not known")
		}
	}
	return strings.TrimPrefix(head, "origin/"), nil
}

// exists is whether Dir is a git clone.
func (q CloneRequest) exists(ctx context.Context) (bool, error) {
	script := "[ -d " + podssh.Quote(q.Dir+"/.git") + " ] && echo yes; true"
	if q.Windows {
		script = "if (Test-Path -LiteralPath " + psQuote(q.Dir+`\.git`) + " -PathType Container) { 'yes' }"
	}
	out, err := q.Run.Run(ctx, script, nil)
	if err != nil {
		return false, fmt.Errorf("%s could not be looked at (%v)", q.Dir, err)
	}
	return strings.TrimSpace(out) == "yes", nil
}

// git runs one git command, in dir when given, and returns what it printed with the end of the line cut. The token, when there is
// one, is the script's input and is read into the environment of that one command; its helper replaces every configured one.
// Without one, git uses the account's own helper.
func (q CloneRequest) git(ctx context.Context, dir string, args ...string) (string, error) {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	var stdin []byte
	if q.Token != "" {
		args = append([]string{"-c", "credential.helper=", "-c", "credential.helper=" + helper}, args...)
		stdin = []byte(q.Token + "\n")
	}
	out, err := q.Run.Run(ctx, gitScript(q.Windows, q.Token != "", args), stdin)
	return strings.TrimSpace(out), err
}

// gitScript is `git args` for the machine's shell with prompting off; with a token it first reads the token from the input.
func gitScript(windows, token bool, args []string) string {
	var b strings.Builder
	if windows {
		b.WriteString("$PSNativeCommandArgumentPassing = 'Standard'\n$env:GIT_TERMINAL_PROMPT = '0'\n")
		if token {
			b.WriteString("$env:" + cloneToken + " = [IO.StreamReader]::new([Console]::OpenStandardInput()).ReadLine()\n")
		}
		b.WriteString("& git")
		for _, a := range args {
			b.WriteString(" " + psQuote(a))
		}
		b.WriteString("\nexit $LASTEXITCODE")
		return b.String()
	}
	b.WriteString("GIT_TERMINAL_PROMPT=0; export GIT_TERMINAL_PROMPT\n")
	if token {
		b.WriteString("IFS= read -r " + cloneToken + "; export " + cloneToken + "\n")
	}
	b.WriteString("git")
	for _, a := range args {
		b.WriteString(" " + podssh.Quote(a))
	}
	return b.String()
}

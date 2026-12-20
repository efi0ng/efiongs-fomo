package target

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

const useHTTPPath = "credential.useHttpPath"

// SignInRequest is the account's git sign-in: its global git configuration.
type SignInRequest struct {
	Run     Runner
	Windows bool
	// Clones are the clone folders of every product of the account, in the products' fixed order, whichever of them a run names:
	// the sign-in is written the same every time.
	Clones []string
}

// SignIn writes the account's git sign-in into its global git configuration: an empty helper line that clears any helper the
// machine has, then the Factory's `plan credential` from the first clone that has .fomo-bin/fomo, and credential.useHttpPath, so
// that git asks for the repository and the helper asks GitHub for a token for that one. It never writes a commit identity. Only
// what differs is written; it returns a line saying what was done, or that nothing was.
//
// The helper answers once a product's hook has written the App's settings in that clone: a hook cannot use it before.
func SignIn(ctx context.Context, q SignInRequest) ([]string, error) {
	clone, err := q.firstWithFomo(ctx)
	if err != nil {
		return nil, err
	}
	want := []string{""}
	line := "git sign-in: no clone has .fomo-bin/fomo, so only the machine's helper is cleared and no Factory helper is set"
	if clone != "" {
		bin := strings.ReplaceAll(clone, `\`, "/") + "/.fomo-bin/fomo"
		want = append(want, githubapp.HelperCommand(bin, strings.ReplaceAll(clone, `\`, "/")))
		line = "git sign-in: the helper is plan credential from " + clone
	}
	have, err := q.config(ctx, "--get-all", githubapp.CredentialKey)
	if err != nil {
		return nil, err
	}
	httpPath, err := q.config(ctx, "--get", useHTTPPath)
	if err != nil {
		return nil, err
	}
	helperSet := strings.Join(have, "\n") == strings.Join(want, "\n") && len(have) == len(want)
	if helperSet && len(httpPath) == 1 && httpPath[0] == "true" {
		return []string{"git sign-in: nothing changed"}, nil
	}
	if !helperSet {
		if _, err := q.set(ctx, "--unset-all", githubapp.CredentialKey); err != nil && len(have) > 0 {
			return nil, err
		}
		for _, v := range want {
			if _, err := q.set(ctx, "--add", githubapp.CredentialKey, v); err != nil {
				return nil, fmt.Errorf("the git sign-in could not be written (%v)", err)
			}
		}
	}
	if _, err := q.set(ctx, useHTTPPath, "true"); err != nil {
		return nil, fmt.Errorf("the git sign-in could not be written (%v)", err)
	}
	return []string{line}, nil
}

// firstWithFomo is the first clone that holds the Factory's program at .fomo-bin/fomo, "" when none does.
func (q SignInRequest) firstWithFomo(ctx context.Context) (string, error) {
	for _, dir := range q.Clones {
		script := "[ -x " + podssh.Quote(dir+"/.fomo-bin/fomo") + " ] && echo yes; true"
		if q.Windows {
			script = "if ((Test-Path -LiteralPath " + psQuote(dir+`\.fomo-bin\fomo.exe`) + ") -or (Test-Path -LiteralPath " + psQuote(dir+`\.fomo-bin\fomo`) + ")) { 'yes' }"
		}
		out, err := q.Run.Run(ctx, script, nil)
		if err != nil {
			return "", fmt.Errorf("%s could not be looked at (%v)", dir, err)
		}
		if strings.TrimSpace(out) == "yes" {
			return dir, nil
		}
	}
	return "", nil
}

// config reads the global values of a key, each line marked with ">" so that an empty value is not lost; an unset key is no values.
func (q SignInRequest) config(ctx context.Context, flag, key string) ([]string, error) {
	script := gitScript(q.Windows, false, []string{"config", "--global", flag, key})
	if q.Windows {
		script = strings.TrimSuffix(script, "\nexit $LASTEXITCODE") + " | ForEach-Object { \">$_\" }\nexit 0"
	} else {
		script += " | sed 's/^/>/'"
	}
	out, err := q.Run.Run(ctx, script, nil)
	if err != nil {
		return nil, fmt.Errorf("the git configuration could not be read (%v)", err)
	}
	var values []string
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if v, ok := strings.CutPrefix(line, ">"); ok {
			values = append(values, v)
		}
	}
	return values, nil
}

// set runs `git config --global args`.
func (q SignInRequest) set(ctx context.Context, args ...string) (string, error) {
	return q.Run.Run(ctx, gitScript(q.Windows, false, append([]string{"config", "--global"}, args...)), nil)
}

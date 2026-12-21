package target_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

type gitRunner func(script string, input []byte) (string, error)

func (r gitRunner) Run(_ context.Context, script string, input []byte) (string, error) {
	return r(script, input)
}

// existingClone answers the questions about a clone on main; more handles what a test is about.
func existingClone(more func(script string, input []byte) (string, bool)) gitRunner {
	return func(script string, input []byte) (string, error) {
		if out, ok := more(script, input); ok {
			return out, nil
		}
		switch {
		case strings.Contains(script, "refs/remotes/origin/HEAD"):
			return "origin/main", nil
		case strings.Contains(script, "'symbolic-ref'"):
			return "main", nil
		case strings.Contains(script, "'rev-parse'"):
			return "abc123", nil
		case strings.Contains(script, "/.git"):
			return "yes", nil
		}
		return "", nil
	}
}

func TestAnExistingCloneWithoutATokenKeepsTheAccountsOwnHelper(t *testing.T) {
	var fetch string
	r := existingClone(func(script string, _ []byte) (string, bool) {
		if strings.Contains(script, "'fetch'") {
			fetch = script
		}
		return "", false
	})
	if _, err := target.Clone(context.Background(), target.CloneRequest{Run: r, Dir: "/work/alpha", Repo: "team/alpha"}); err != nil || fetch == "" {
		t.Fatalf("fetched %t, %v", fetch != "", err)
	}
	if strings.Contains(fetch, "credential.helper") {
		t.Errorf("the fetch overrides the account's helper:\n%s", fetch)
	}
}

func TestAnAnonymousNewCloneNeverAsksTheMachinesHelper(t *testing.T) {
	var clone string
	r := gitRunner(func(script string, _ []byte) (string, error) {
		if strings.Contains(script, "'clone'") {
			clone = script
		}
		return "", nil
	})
	if _, err := target.Clone(context.Background(), target.CloneRequest{Run: r, Dir: "/work/alpha", Repo: "team/alpha"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clone, "'credential.helper='") {
		t.Errorf("the anonymous clone may ask the helper:\n%s", clone)
	}
}

func TestTheCloneTokenGoesOnlyToAnOriginThatIsTheRepository(t *testing.T) {
	for origin, ok := range map[string]bool{
		"https://github.com/Team/Alpha.git":        true,
		"https://github.com/team/alpha":            true,
		"git@github.com:team/alpha.git":            true,
		"ssh://git@github.com/team/alpha.git":      true,
		"https://different.example/team/alpha.git": false,
		"https://github.com/other/alpha.git":       false,
		"git@elsewhere.example:team/alpha.git":     false,
	} {
		var sent bool
		r := existingClone(func(script string, input []byte) (string, bool) {
			switch {
			case strings.Contains(script, "'get-url'"):
				return origin, true
			case strings.Contains(script, "'fetch'") && len(input) > 0:
				sent = true
			}
			return "", false
		})
		line, err := target.Clone(context.Background(), target.CloneRequest{Run: r, Dir: "/work/alpha", Repo: "team/alpha", Token: "fixture-only"})
		if err != nil {
			t.Fatalf("%s: %v", origin, err)
		}
		if sent != ok {
			t.Errorf("%s: token sent = %t, want %t", origin, sent, ok)
		}
		if !ok && !strings.Contains(line, origin) {
			t.Errorf("%s: the line does not name the mismatch: %q", origin, line)
		}
	}
}

func TestAFailedMergeIsLocalWorkOnlyWhenTheCloneHasCommitsOfItsOwn(t *testing.T) {
	for count, wantLeft := range map[string]bool{"2": true, "0": false} {
		r := existingClone(func(script string, _ []byte) (string, bool) {
			switch {
			case strings.Contains(script, "'merge'"):
				return "", true
			case strings.Contains(script, "'rev-list'"):
				return count, true
			}
			return "", false
		})
		mergeFails := gitRunner(func(script string, in []byte) (string, error) {
			if strings.Contains(script, "'merge'") {
				return "", errors.New("Unable to create '.git/index.lock': Permission denied")
			}
			return r(script, in)
		})
		line, err := target.Clone(context.Background(), target.CloneRequest{Run: mergeFails, Dir: "/work/alpha", Repo: "team/alpha"})
		if wantLeft && (err != nil || !strings.Contains(line, "commits origin does not")) {
			t.Errorf("ahead by %s: %q, %v", count, line, err)
		}
		if !wantLeft && (err == nil || !strings.Contains(err.Error(), "Permission denied")) {
			t.Errorf("ahead by %s: want the merge failure, got %q, %v", count, line, err)
		}
	}
}

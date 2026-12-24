package preflight_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/preflight"
)

const noBotsConfig = `harness = "opencode"
model = "m"
ssh_key_file = "k"
model_key_env = "M"
deploy_key_env = "D"
wait_minutes = 1
renew_minutes = 1
model_cap_usd = 1
pod_cap_usd = 1
work_dir = "/work"
base_branch = "main"
record_dir = "records"
catch_dir = "c"
[git]
repo_url = "r"
%s
[commands]
setup = "s"
install = "i"
check = "c"
run = "r"
report = "p"
test = "t"
[limits]
setup_seconds = 1
install_seconds = 1
harness_seconds = 1
test_seconds = 1
triage_seconds = 1
`

// Claim: the author and the counted logins a review's settings leave out come from the default branch's factory.toml, never
// from the branch's own copy; settings that give them keep them.
func TestTheBotsComeFromTheDefaultBranchesFactoryTomlAndNotTheBranchs(t *testing.T) {
	work := clone(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("factory.toml", "dev_bot = \"base-dev[bot]\"\ndev_bot_id = 7\nlanding_bot = \"base-land[bot]\"\n\n[plan]\nbase = \"main\"\n")
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "factory")
	git(t, work, "push", "-q", "origin", "main")
	write("factory.toml", "dev_bot = \"branch-dev[bot]\"\ndev_bot_id = 8\nlanding_bot = \"branch-land[bot]\"\n")
	loadWith := func(git string) (config.Config, error) {
		write("review.toml", strings.Replace(noBotsConfig, "%s", git, 1))
		path := filepath.Join(work, "review.toml")
		return config.LoadWith(path, preflight.FactorySource(context.Background(), path, ""))
	}

	c, err := loadWith("[github]\nmarker = \"m-review\"")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"base-dev[bot]", "base-land[bot]"}; !slices.Equal(c.GitHub.Logins, want) {
		t.Errorf("logins %v, not the default branch's %v", c.GitHub.Logins, want)
	}
	if c.Git.AuthorName != "base-dev[bot]" || c.Git.AuthorEmail != "7+base-dev[bot]@users.noreply.github.com" {
		t.Errorf("author %q <%s>", c.Git.AuthorName, c.Git.AuthorEmail)
	}

	c, err = loadWith("author_name = \"mine\"\nauthor_email = \"mine@example.com\"\n[github]\nmarker = \"m-review\"\nlogins = [\"own[bot]\"]")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.GitHub.Logins, []string{"own[bot]"}) || c.Git.AuthorName != "mine" || c.Git.AuthorEmail != "mine@example.com" {
		t.Errorf("the settings' own bots were replaced: %v, %q <%s>", c.GitHub.Logins, c.Git.AuthorName, c.Git.AuthorEmail)
	}
}

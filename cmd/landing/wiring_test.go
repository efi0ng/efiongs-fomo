package main

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

const wiringTOML = `linear_team = "ACME"

[plan]
worktrees = "../trees"
base = "main"

[daemon]
owner = "o"
accept_label = "a"
result_marker = "r"
review_marker = "v"
head_result_marker = "h"
session_bot = "b"

[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "scope.sh"]
scope_user = "scoper"
floor_paths = ["rules/**"]
floor_tests = ["t/rules_test"]
card_paths = ["docs/map/*.md"]
deploy_key = "/keys/deploy"
deploy_key_proof = "/keys/deploy.proof"
bot_login = "acme-landing[bot]"
bot_name = "The Bot"
bot_email = "bot@example.invalid"
spend_ceiling = 10
spend_default = 0.67
suite_spend = 0.5
cards = ["Card A"]
prose_only = ["prose-only"]
spend_key = "MAX_SPEND_USD"

[landing.limits]
scope_seconds = 20
git_seconds = 20
clone_seconds = 20
command_seconds = 20
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 3600
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2

[[daemon.check]]
name = "watch"
command = ["the-program"]
priority = "low"
`

const wiringRelease = `
[[daemon.release]]
name = "shipped"
prefix = "v"
changes = "ship"
changelog = "SHIPPED.md"
touched_by = "app/"
when = "landing"
`

// A product-only move: the loop's next pass builds the scheduled checks and the release lines from the moved copy, with
// no restart, program swap or set-up; a copy whose settings cannot be built leaves the old wiring and says why once.
// Passes are noted and full runs served only while a line needs a full pass.
func TestTheLoopWiringFollowsTheMovedCopyAndKeepsTheOldOnAFailedBuild(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": wiringTOML}, nil)
	var said []string
	// The product box's checks come from the copy; the daemon's file holds their periods. A check named like the suite's
	// folder cannot be built.
	e := daemon.Entry{Repo: "o/r", Dir: t.TempDir(), Checkout: p.Main, Work: p.Main, Box: "example-product",
		Periods: map[string]int{"SWEEP_WATCH_DAYS": 1, "SWEEP_FULL_SUITE_DAYS": 1}}
	facts, settings, err := loadProject(e.Checkout)
	if err != nil {
		t.Fatal(err)
	}
	w := &projectWiring{e: e, review: &daemon.CardReview{}}
	w.loop = daemon.New(daemon.Project{Facts: facts, Box: &daemon.ProductBox{}}, nil, nil)
	w.loop.Say = func(s string) { said = append(said, s) }
	w.sched = schedule.New(e.Schedule, ".", t.TempDir(), nil, nil)
	if _, err := w.apply(facts, settings); err != nil {
		t.Fatal(err)
	}
	w.loop.Reload = w.reload
	first := w.sched.Tasks["watch"]
	if first == nil || w.loop.Hooks.Release != nil {
		t.Fatalf("start: task %v, release hook set %v", first, w.loop.Hooks.Release != nil)
	}
	passing := func() (bool, bool) { return w.loop.Box.Passes != nil, w.loop.Hooks.FullRun != nil }

	gitfixture.Write(t, p.Main, "factory.toml", wiringTOML+wiringRelease)
	gitfixture.Git(t, p.Main, "commit", "-am", "the product adds a release line")
	moved, err := w.loop.Reload()
	if err != nil || len(moved.Releases) != 1 || w.loop.Hooks.Release == nil || w.sched.Tasks["watch"] == first {
		t.Fatalf("after the move: %v, releases %d, release hook %v, task rebuilt %v", err, len(moved.Releases), w.loop.Hooks.Release != nil, w.sched.Tasks["watch"] != first)
	}
	if noted, served := passing(); noted || served {
		t.Fatalf("no line needs a full pass: passes %v, full runs %v", noted, served)
	}
	needsPass := strings.NewReplacer(`"SHIPPED.md"`, "\"SHIPPED.md\"\nfull_pass = true", `"landing"`, `"request"`).Replace(wiringRelease)
	gitfixture.Write(t, p.Main, "factory.toml", wiringTOML+needsPass)
	gitfixture.Git(t, p.Main, "commit", "-am", "the line now needs a full pass")
	if _, err := w.loop.Reload(); err != nil {
		t.Fatal(err)
	}
	if noted, served := passing(); !noted || !served {
		t.Fatalf("a line needs a full pass: passes %v, full runs %v", noted, served)
	}
	if log, ok := w.loop.Box.Passes.(passes.Log); !ok || log.Statuses == nil || log.Bot == "" || log.Bot != w.facts.Markers.LandingBot {
		t.Fatalf("a static-only retest's earlier result cannot be read: %+v", log)
	}
	built := w.sched.Tasks["watch"]

	gitfixture.Write(t, p.Main, "factory.toml", strings.Replace(wiringTOML, `name = "watch"`, `name = "full-suite"`, 1))
	gitfixture.Git(t, p.Main, "commit", "-am", "the product renames its check to a folder of the daemon")
	for range 2 {
		if _, err := w.loop.Reload(); err == nil || !strings.Contains(err.Error(), "full-suite") {
			t.Fatalf("a copy the schedule cannot be built from gave %v", err)
		}
	}
	noted, served := passing()
	if w.sched.Tasks["watch"] != built || w.loop.Hooks.ServeRequest == nil || len(w.facts.Releases) != 1 || !noted || !served {
		t.Fatalf("a failed rebuild changed the wiring: task kept %v, request hook %v, passes %v, full runs %v", w.sched.Tasks["watch"] == built, w.loop.Hooks.ServeRequest != nil, noted, served)
	}
}

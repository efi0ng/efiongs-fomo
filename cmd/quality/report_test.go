package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

func reportWith(args ...string) (code int, out, errs string) {
	var o, e bytes.Buffer
	code = runEnv(append([]string{"report"}, args...), &o, &e, nil) // no environment: no Linear login
	return code, o.String(), e.String()
}

// reportRepo is an invented project with one landed plan and a copy of ci-logs with that plan's run.
func reportRepo(t *testing.T) (root, ciLogs string) {
	t.Helper()
	p := gitfixture.New(t, map[string]string{"factory.toml": strings.Replace(settings, "[quality]", "[quality]\ndefect_label = \"bug\"", 1),
		"src/a.rs": "x\n", "tests/a.t": "test \"one\"\n"}, nil)
	gitfixture.Git(t, p.Main, "checkout", "-b", "feat")
	gitfixture.Write(t, p.Main, "tests/a.t", "test \"one\"\ntest \"two\"\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "branch")
	head := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "checkout", "main")
	gitfixture.Git(t, p.Main, "merge", "--no-ff", "-m", "Land feat", "feat")
	ciLogs = t.TempDir()
	gitfixture.Write(t, ciLogs, "runs/20261125-100000-x/result.json",
		`{"outcome":"tested","run_id":"20261125-100000-x","branch_head":"`+head+`","setup_s":60,"suite_s":120,"host":"h1","workers":4}`)
	return p.Main, ciLogs
}

func TestReportPrintsEveryMeasureAndSaysSoWhenThereIsNoLogin(t *testing.T) {
	home := t.TempDir() // the Factory's secrets folder is found under the home folder: a real one may hold a login
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root, ciLogs := reportRepo(t)
	code, out, errs := reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main")
	if code != 0 || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"Quality baseline\n1 runs read: 1 landing runs (tested 1) and 0 soak runs", "1 plans: +1 -0 = 1 net",
		"feat  ", "5. Defects found after landing\nnot measured: no Linear login", "4. Pod time per landing of scope full"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "have no Land merge") {
		t.Errorf("the run joined its plan through the plan's second parent:\n%s", out)
	}

	code, out, _ = reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main", "--json", "--until", "2099-01-01")
	v, err := linear.Decode(strings.NewReader(out))
	if obj, _ := v.(*linear.Object); code != 0 || err != nil || obj.Get("defects_after_landing") != "not measured: no Linear login" || obj.Get("until") != "2099-01-01" {
		t.Errorf("--json: exit %d, %v, %.200s", code, err, out)
	}
}

func TestReportRefusesHTMLWithJSONAndWritesThePageInPlace(t *testing.T) {
	root, ciLogs := reportRepo(t)
	page := filepath.Join(t.TempDir(), "report.html")
	code, out, errs := reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main", "--json", "--html", page)
	if _, err := os.Stat(page); code != 2 || out != "" || !strings.Contains(errs, "--html cannot be used with --json") || err == nil {
		t.Errorf("--html with --json: exit %d, %q, %q", code, out, errs)
	}
	if code, _, errs := reportWith("--root", root, "--target", "main"); code != 2 || !strings.Contains(errs, "--ci-logs is required") {
		t.Errorf("--ci-logs is required: exit %d, %q", code, errs)
	}
	if err := os.WriteFile(page, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs = reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main", "--html", page)
	text, _ := os.ReadFile(page)
	if code != 0 || errs != "" || !strings.HasPrefix(out, "Wrote ") || !strings.HasPrefix(string(text), "<!DOCTYPE html>") || strings.Contains(string(text), "<script") {
		t.Errorf("--html: exit %d, %q, %q, %.40s", code, out, errs, text)
	}
}

func TestReportReadsTheSettingsFileItIsGiven(t *testing.T) {
	root, ciLogs := reportRepo(t)
	elsewhere := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(elsewhere, []byte(strings.Replace(settings, "[quality]", "[quality]\ndefect_label = \"other\"", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "factory.toml")); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main"); code != 2 || !strings.Contains(errs, "factory.toml") {
		t.Errorf("without the file and without --config: exit %d: %s", code, errs)
	}
	if code, _, errs := reportWith("--root", root, "--ci-logs", ciLogs, "--target", "main", "--config", elsewhere); code != 0 {
		t.Errorf("--config: exit %d: %s", code, errs)
	}
}

func TestReportTargetDefaultsToOriginOfThePlanBaseElseIsRequired(t *testing.T) {
	root, ciLogs := reportRepo(t)
	if code, _, errs := reportWith("--root", root, "--ci-logs", ciLogs); code != 2 || !strings.Contains(errs, "--target is required") {
		t.Errorf("no [plan] base, no --target: exit %d: %s", code, errs)
	}
	with := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(with, []byte(settings+"\n[plan]\nbase = \"trunk\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The default is origin/trunk, which this repository lacks: the read fails (exit 1) naming it, not a usage error.
	if code, _, errs := reportWith("--root", root, "--ci-logs", ciLogs, "--config", with); code != 1 || !strings.Contains(errs, "origin/trunk") {
		t.Errorf("[plan] base = trunk: exit %d: %s", code, errs)
	}
}

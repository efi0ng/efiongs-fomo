package quality

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// result builds a run from a result.json's text; the folder is its id.
func result(t *testing.T, text string, log ...TestTime) *Run {
	t.Helper()
	obj, err := ParseResult(text)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := obj.Get("run_id").(string)
	return &Run{ID: id, Folder: id, Result: obj, Log: log}
}

func TestARunsDayIsItsIdsAndAPlansIsItsMerges(t *testing.T) {
	s := load(t, settingsText)
	runs := []*Run{
		result(t, `{"outcome":"landed","run_id":"20261110-235900-a","suite_s":100}`),
		result(t, `{"outcome":"suite_red","run_id":"20261112-010000-b"}`),
		result(t, `{"outcome":"soak_green","run_id":"20261112-020000-c"}`),
	}
	merges := []Landed{{Slug: "p", RunID: "20261110-235900-a", Date: "2026-11-11", Diff: s.PlanDiff("", "+test \"x\"\n+test \"y\"\n-test \"z\"\n")}}
	r := s.Build(Inputs{Runs: runs, Merges: merges, Touched: map[string]map[string]bool{}, Until: "", Scope: "full", Today: "2026-11-12",
		MasterTests: map[string]int{"2026-11-10": 5, "2026-11-12": 8, "2026-11-15": 8}})
	// The run's day is the 10th, the plan's the 11th; the day with a plan and no run is there too, the soak run is no landing run.
	keys := []string{}
	for _, d := range r.Days {
		keys = append(keys, d.Key)
	}
	if strings.Join(keys, " ") != "2026-11-10 2026-11-11 2026-11-12" {
		t.Fatalf("days %v", keys)
	}
	d10, d11, d12 := r.Days[0], r.Days[1], r.Days[2]
	if d10.LandingRuns != 1 || d10.Landed != 1 || d10.Plans != 0 || d11.Plans != 1 || d11.Added != 2 || d11.Removed != 1 || d11.Net != 1 || d11.LandingRuns != 0 {
		t.Errorf("a run counts on its id's day, a plan on its merge's: %+v %+v", d10, d11)
	}
	if d12.LandingRuns != 1 || d12.Red != 1 || d12.TestsOnMaster == nil || *d12.TestsOnMaster != 8 || d10.TestsOnMaster == nil || *d10.TestsOnMaster != 5 || d11.TestsOnMaster != nil {
		t.Errorf("a soak run is not a landing run; master counts come from the day's own end: %+v", d12)
	}
	if len(r.Weeks) != 1 || r.Weeks[0].Key != "2026-11-09" || r.Weeks[0].Plans != 1 || r.Weeks[0].LandingRuns != 2 || *r.Weeks[0].TestsOnMaster != 8 {
		t.Errorf("one week from its Monday, its master count at its Sunday: %+v", r.Weeks)
	}
	if got := PeriodEnds([]string{"2026-11-10", "2026-10-01"}, "2026-11-12"); strings.Join(got, " ") != "2026-10-04 2026-11-10 2026-11-15" {
		t.Errorf("period ends: a day inside the window, a week's Sunday outside: %v", got)
	}
}

func TestPodTimesUseTheScopeFamilyAndEveryOtherMeasureEveryScope(t *testing.T) {
	s := load(t, settingsText)
	log := []TestTime{{"a", 1, 2, 1}}
	runs := []*Run{
		result(t, `{"outcome":"landed","run_id":"20261110-100000-a","scope":"full","suite_s":10}`, log...),
		result(t, `{"outcome":"landed","run_id":"20261110-110000-b","scope":"picked+x","suite_s":20}`, log...),
		result(t, `{"outcome":"suite_red","run_id":"20261110-120000-c","scope":"picked+y","suite_s":30}`),
		result(t, `{"outcome":"suite_red","run_id":"20261110-130000-d","scope":"other","failed_tests":["tests/a.t::one"]}`),
	}
	touched := map[string]map[string]bool{}
	r := s.Build(Inputs{Runs: runs, Touched: touched, Scope: "picked", Today: "2026-11-10", Flaky: map[string]string{}, Labels: map[string]string{}})
	if len(r.Pods) != 2 || r.Pods[0].RunID != "20261110-110000-b" || r.Pods[1].RunID != "20261110-120000-c" {
		t.Errorf("pod times: the family, not full or other: %+v", r.Pods)
	}
	if r.Days[0].Red != 2 || len(r.Reds) != 2 || r.Days[0].LandingRuns != 4 {
		t.Errorf("reds and landing runs count every scope: %+v", r.Days[0])
	}
	if r.Days[0].GreenRuns != 1 || r.Days[0].GreenSuite.F != 20 {
		t.Errorf("the day's green figures are the scope's: %+v", r.Days[0])
	}
}

func TestMediansKeepPythonsKinds(t *testing.T) {
	whole := median([]*Num{IntNum(7), IntNum(3), IntNum(5)})
	if !whole.Int || whole.F != 5 || cell(whole) != "5" {
		t.Errorf("an odd count of whole numbers is whole: %+v", whole)
	}
	frac := median([]*Num{IntNum(2), IntNum(4)})
	if frac.Int || cell(frac) != "3.0" || linear.Encode(frac.JSON()) != "3.0" {
		t.Errorf("an even count is a fraction: %+v %s", frac, cell(frac))
	}
	if median(nil) != nil {
		t.Error("no values, no median")
	}
	row := PodTimeRow(result(t, `{"outcome":"landed","run_id":"20261110-100000-a","setup_s":70,"suite_s":200.5,"host":"h","workers":4}`,
		TestTime{"a", 0.25, 1.5, 0.25}, TestTime{"b", 0.5, 2.25, 0}))
	if cell(row.BringUp) != "70" || cell(row.Suite) != "200.5" || cell(row.Tests) != "2" || cell(row.MsPerTest) != "2375.0" ||
		cell(row.Call) != "3.8" || cell(percent(row.FixtureShare)) != "21%" {
		t.Errorf("number forms: %v", []string{cell(row.BringUp), cell(row.Suite), cell(row.Tests), cell(row.MsPerTest), cell(row.Call), cell(percent(row.FixtureShare))})
	}
	if pyG(0.1) != "0.1" || pyG(3) != "3" || pyG(1234567) != "1.23457e+06" {
		t.Error(`{:g} is six significant digits`)
	}
}

func TestMeasureFiveWithoutALoginSaysSoAndTheRestStillPrints(t *testing.T) {
	s := load(t, settingsText)
	empty := linear.NewEnv(nil, t.TempDir(), t.TempDir())
	d := s.FetchDefects(empty, "")
	if d.Note != "not measured: no defect_label in the settings" {
		t.Errorf("no defect label: %q", d.Note)
	}
	s.DefectLabel = "bug"
	if d = s.FetchDefects(empty, ""); d.Note != NoLogin {
		t.Errorf("no login: %q", d.Note)
	}
	r := s.Build(Inputs{Runs: []*Run{result(t, `{"outcome":"landed","run_id":"20261110-100000-a"}`)}, Touched: map[string]map[string]bool{},
		Defects: d, Scope: "full", Today: "2026-11-10"})
	text := r.Text()
	if !strings.Contains(text, "5. Defects found after landing\nnot measured: no Linear login") || !strings.Contains(text, "1. Net tests per plan") ||
		!strings.Contains(text, "4. Pod time per landing of scope full") {
		t.Errorf("the other measures print beside the line:\n%s", text)
	}
	if got := linear.Encode(r.JSON().Get("defects_after_landing")); got != `"not measured: no Linear login"` {
		t.Errorf("json: %s", got)
	}

	issue := func(created string) any {
		o := linear.NewObject()
		o.Set("createdAt", created)
		return o
	}
	found := DefectsByMonth([]any{issue("2026-10-31T23:00:00Z"), issue("2026-11-02T10:00:00Z"), issue("2026-11-05T10:00:00Z"), issue("2026-12-01T00:00:00Z")}, "2026-11-30")
	if found.Total != 3 || len(found.Months) != 2 || found.Months[1] != (NameCount{"2026-11", 2}) {
		t.Errorf("per month, up to the day: %+v", found)
	}
}

func TestPageHasNoScriptAndShowsTheFirstFortyUntouchedFailures(t *testing.T) {
	s := load(t, settingsText)
	var runs []*Run
	failed := ""
	for i := 0; i < 45; i++ {
		failed += `"tests/f` + string(rune('a'+i/26)) + string(rune('a'+i%26)) + `.t::x",`
	}
	runs = append(runs, result(t, `{"outcome":"suite_red","run_id":"20261110-100000-a","failed_tests":[`+strings.TrimSuffix(failed, ",")+`]}`),
		result(t, `{"outcome":"landed","run_id":"20261111-100000-b","suite_s":9}`))
	r := s.Build(Inputs{Runs: runs, Touched: map[string]map[string]bool{runs[0].Folder: {}, runs[1].Folder: {}}, Scope: "full",
		Today: "2026-11-11", MasterTests: map[string]int{"2026-11-10": 3, "2026-11-11": 4}, Flaky: map[string]string{}, Labels: map[string]string{}})
	if len(r.Untouched) != 45 {
		t.Fatalf("untouched %d", len(r.Untouched))
	}
	page := r.Page("2026-12-01")
	if strings.Contains(page, "<script") || strings.Contains(page, "http") || !strings.Contains(page, "made 2026-12-01") ||
		!strings.Contains(page, "prefers-color-scheme: dark") || strings.Count(page, "<figure>") != 3 || strings.Count(page, "<svg") != 3 {
		t.Error("the page is one self-contained document with three charts, no script, light and dark")
	}
	if strings.Count(page, "<td>tests/f") != 40 || !strings.Contains(page, "45 tests failed at least once; the first 40 are shown, the rest are in --json") {
		t.Errorf("the untouched table is capped at 40 rows: %d", strings.Count(page, "<td>tests/f"))
	}
	if strings.Count(r.Text(), "\ntests/f") != 40 || len(r.JSON().Get("untouched_failures").(*linear.Object).Get("tests").([]any)) != 45 {
		t.Error("the text shows 40 rows and --json all 45")
	}
}

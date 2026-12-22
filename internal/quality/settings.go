// Package quality reads a project's landing records and computes the quality figures of its landings: what a branch
// changed, how long its pod took and, for a red landing, why it was red. Nothing about any project is in the Factory:
// every name, pattern and path comes from the [quality] table of the project's factory.toml. The cause names and the
// order of the rules that choose one are the Factory's, fixed in causes.go.
package quality

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Settings is the [quality] table of a project's factory.toml with the file's top-level linear_team and linear_label.
type Settings struct {
	LinearTeam  string
	LinearLabel string // absent: the team alone filters
	// PlanBase is the file's [plan] base, the branch plans land on; absent: "". Only the report's default target.
	PlanBase string

	// TestDir is the project's test folder, without a trailing slash; a file under it ending in TestSuffix is a test
	// file. A file outside it ending in one of CodeSuffixes is code.
	TestDir      string
	TestSuffix   string
	CodeSuffixes []string

	// SuiteOutput is the file in a run's folder that says why a suite run was red; StaticOutput the one for a run the
	// static checks stopped.
	SuiteOutput  string
	StaticOutput string

	// FailedTest finds the failed test ids in the suite's output (group 1); ErrorLine finds the lines that say what
	// went wrong; StaticFailed matches the start of a static check's failed line (group 1 is the check's name).
	FailedTest *regexp.Regexp
	// TestFile finds the test file a failed test id names (group 1); an id it does not match is its own file.
	TestFile     *regexp.Regexp
	ErrorLine    *regexp.Regexp
	StaticFailed *regexp.Regexp

	// Downloads name the failed lines of checks that could not fetch their program, and what the line under each must
	// say for the failure to be a download (pod trouble, not the branch's).
	Downloads []Download
	// ErrorRules are tried in order on the text of the output's error lines.
	ErrorRules []ErrorRule

	// MergeTitles match a landing merge's whole title; group "slug" is the plan, the optional group "run" a run id.
	MergeTitles []*regexp.Regexp

	// CausesLabels and KnownFlaky are paths inside the checkout; ScopeFamily is the token that puts runs of different
	// landing scopes in one family.
	CausesLabels string
	KnownFlaky   string
	ScopeFamily  string

	// TimeBudgets (the call-time budgets), SlowApproved (the owner's approved slow tests) and TimingDir (where a
	// project's runner writes its timing logs) are paths inside the checkout; each is empty when not set, and the commands
	// that need one refuse by its key. TestsFailedStatus is the runner's exit status for "some tests failed" (1 unless set).
	TimeBudgets, SlowApproved, TimingDir string
	TestsFailedStatus                    int

	// DefectLabel is the Linear label of an issue that records a defect found after landing (measure 5); absent: the
	// measure is not made. TestDefinition is the test-definition pattern as written, for the narrowing `git grep`.
	DefectLabel    string
	TestDefinition string

	testLine  *regexp.Regexp // a test definition at the start of a line of a file
	patchLine *regexp.Regexp // the same in a patch, after its + or -
}

// Download is one group of static-check failed lines that mean "the program could not be downloaded".
type Download struct {
	Lines []string
	Then  *regexp.Regexp
}

// ErrorRule sends output whose error lines match Pattern to Cause, for Reason.
type ErrorRule struct {
	Pattern *regexp.Regexp
	Cause   string
	Reason  string
}

// table is the [quality] table as written.
type table struct {
	TestDir        string   `toml:"test_dir"`
	TestSuffix     string   `toml:"test_suffix"`
	CodeSuffixes   []string `toml:"code_suffixes"`
	TestDefinition string   `toml:"test_definition"`
	SuiteOutput    string   `toml:"suite_output"`
	StaticOutput   string   `toml:"static_output"`
	FailedTest     string   `toml:"failed_test"`
	TestFile       string   `toml:"test_file"`
	ErrorLine      string   `toml:"error_line"`
	StaticFailed   string   `toml:"static_failed"`
	Downloads      []struct {
		Lines []string `toml:"lines"`
		Then  string   `toml:"then"`
	} `toml:"downloads"`
	ErrorRules []struct {
		Pattern string `toml:"pattern"`
		Cause   string `toml:"cause"`
		Reason  string `toml:"reason"`
	} `toml:"error_rules"`
	MergeTitles  []string `toml:"merge_titles"`
	CausesLabels string   `toml:"causes_labels"`
	KnownFlaky   string   `toml:"known_flaky"`
	ScopeFamily  string   `toml:"scope_family"`
	DefectLabel  string   `toml:"defect_label"`

	TimeBudgets       string `toml:"time_budgets"`
	SlowApproved      string `toml:"slow_approved"`
	TimingDir         string `toml:"timing_dir"`
	TestsFailedStatus *int   `toml:"tests_failed_status"`
}

// Load reads and checks the [quality] table and the linear_team and linear_label keys of the file (the project's
// factory.toml under root when file is empty). A refusal names the file and the key it is about.
func Load(root, file string) (*Settings, error) {
	if file == "" {
		file = filepath.Join(root, "factory.toml")
	}
	var doc struct {
		LinearTeam  string `toml:"linear_team"`
		LinearLabel string `toml:"linear_label"`
		Quality     *table `toml:"quality"`
		Plan        struct {
			Base string `toml:"base"`
		} `toml:"plan"`
	}
	md, err := toml.DecodeFile(file, &doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if doc.Quality == nil {
		return nil, fmt.Errorf("%s has no [quality] table", file)
	}
	for _, k := range md.Undecoded() {
		if len(k) > 0 && k[0] == "quality" {
			return nil, fmt.Errorf("%s: [quality] has an unknown key %s", file, k)
		}
	}
	if doc.LinearTeam == "" {
		return nil, fmt.Errorf("%s: linear_team is missing", file)
	}
	s, err := doc.Quality.settings()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	s.LinearTeam, s.LinearLabel, s.PlanBase = doc.LinearTeam, doc.LinearLabel, doc.Plan.Base
	return s, nil
}

func (t *table) settings() (*Settings, error) {
	s := &Settings{TestsFailedStatus: 1, TestSuffix: t.TestSuffix, CodeSuffixes: t.CodeSuffixes, SuiteOutput: t.SuiteOutput,
		StaticOutput: t.StaticOutput, CausesLabels: t.CausesLabels, KnownFlaky: t.KnownFlaky, ScopeFamily: t.ScopeFamily,
		DefectLabel: t.DefectLabel, TestDefinition: t.TestDefinition}
	for _, need := range [][2]string{{"test_suffix", t.TestSuffix}, {"suite_output", t.SuiteOutput},
		{"static_output", t.StaticOutput}, {"test_definition", t.TestDefinition}, {"failed_test", t.FailedTest}, {"test_file", t.TestFile},
		{"error_line", t.ErrorLine}, {"static_failed", t.StaticFailed}} {
		if need[1] == "" {
			return nil, fmt.Errorf("[quality] %s is missing", need[0])
		}
	}
	if len(t.CodeSuffixes) == 0 {
		return nil, fmt.Errorf("[quality] code_suffixes is missing")
	}
	if len(t.MergeTitles) == 0 {
		return nil, fmt.Errorf("[quality] merge_titles is missing")
	}
	var err error
	if s.TestDir, err = inside("test_dir", t.TestDir); err != nil {
		return nil, err
	}
	if s.CausesLabels, err = inside("causes_labels", t.CausesLabels); err != nil {
		return nil, err
	}
	if s.KnownFlaky, err = inside("known_flaky", t.KnownFlaky); err != nil {
		return nil, err
	}
	for _, p := range []struct {
		key  string
		from string
		to   *string
	}{{"time_budgets", t.TimeBudgets, &s.TimeBudgets}, {"slow_approved", t.SlowApproved, &s.SlowApproved}, {"timing_dir", t.TimingDir, &s.TimingDir}} {
		if p.from == "" {
			continue
		}
		if *p.to, err = inside(p.key, p.from); err != nil {
			return nil, err
		}
	}
	if t.TestsFailedStatus != nil {
		if *t.TestsFailedStatus < 1 {
			return nil, fmt.Errorf("[quality] tests_failed_status %d must be 1 or more", *t.TestsFailedStatus)
		}
		s.TestsFailedStatus = *t.TestsFailedStatus
	}
	if s.testLine, err = compile("test_definition", "^(?:"+t.TestDefinition+")"); err != nil {
		return nil, err
	}
	if s.patchLine, err = compile("test_definition", "^[+-](?:"+t.TestDefinition+")"); err != nil {
		return nil, err
	}
	if s.FailedTest, err = compileGroup("failed_test", "(?m)"+t.FailedTest); err != nil {
		return nil, err
	}
	if s.TestFile, err = compileGroup("test_file", t.TestFile); err != nil {
		return nil, err
	}
	if s.StaticFailed, err = compileGroup("static_failed", "(?m)"+t.StaticFailed); err != nil {
		return nil, err
	}
	if s.ErrorLine, err = compile("error_line", "(?m)"+t.ErrorLine); err != nil {
		return nil, err
	}
	for i, d := range t.Downloads {
		then, err := compile(fmt.Sprintf("downloads[%d].then", i), d.Then)
		if err != nil {
			return nil, err
		}
		if len(d.Lines) == 0 {
			return nil, fmt.Errorf("[quality] downloads[%d].lines is missing", i)
		}
		s.Downloads = append(s.Downloads, Download{Lines: d.Lines, Then: then})
	}
	for i, r := range t.ErrorRules {
		key := fmt.Sprintf("error_rules[%d]", i)
		if !slices.Contains(Causes, r.Cause) {
			return nil, fmt.Errorf("[quality] %s.cause %q is not one of %s", key, r.Cause, strings.Join(Causes, ", "))
		}
		if r.Reason == "" {
			return nil, fmt.Errorf("[quality] %s.reason is missing", key)
		}
		pattern, err := compile(key+".pattern", r.Pattern)
		if err != nil {
			return nil, err
		}
		s.ErrorRules = append(s.ErrorRules, ErrorRule{Pattern: pattern, Cause: r.Cause, Reason: r.Reason})
	}
	for i, title := range t.MergeTitles {
		re, err := compile(fmt.Sprintf("merge_titles[%d]", i), "^(?:"+title+")$")
		if err != nil {
			return nil, err
		}
		if !slices.Contains(re.SubexpNames(), "slug") {
			return nil, fmt.Errorf("[quality] merge_titles[%d] has no (?P<slug>...) group", i)
		}
		s.MergeTitles = append(s.MergeTitles, re)
	}
	return s, nil
}

func compile(key, pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, fmt.Errorf("[quality] %s is missing", key)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("[quality] %s is not a pattern: %v", key, err)
	}
	return re, nil
}

// compileGroup is compile for a pattern whose group 1 is read.
func compileGroup(key, pattern string) (*regexp.Regexp, error) {
	re, err := compile(key, pattern)
	if err == nil && re.NumSubexp() < 1 {
		return nil, fmt.Errorf("[quality] %s needs a group (...) around what is read", key)
	}
	return re, err
}

// inside refuses an empty, absolute or escaping path and returns it clean, slash-separated, with no trailing slash.
func inside(key, path string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	switch {
	case path == "":
		return "", fmt.Errorf("[quality] %s is missing", key)
	case filepath.IsAbs(filepath.FromSlash(path)) || strings.HasPrefix(path, "/"), clean == "..", strings.HasPrefix(clean, "../"), clean == ".":
		return "", fmt.Errorf("[quality] %s %q must be a path inside the checkout", key, path)
	}
	return clean, nil
}

// FileOf is the test file a failed test id names, and whether the id names a test inside it: an id the TestFile
// pattern does not match is itself a file.
func (s *Settings) FileOf(test string) (file string, isTest bool) {
	if m := s.TestFile.FindStringSubmatch(test); m != nil {
		return m[1], true
	}
	return test, false
}

// IsTestFile reports whether path is one of the project's test files.
func (s *Settings) IsTestFile(path string) bool {
	return strings.HasPrefix(path, s.TestDir+"/") && strings.HasSuffix(path, s.TestSuffix)
}

// IsCodeFile reports whether path is project code: outside the test folder, with a code suffix.
func (s *Settings) IsCodeFile(path string) bool {
	if strings.HasPrefix(path, s.TestDir+"/") {
		return false
	}
	return slices.ContainsFunc(s.CodeSuffixes, func(suffix string) bool { return strings.HasSuffix(path, suffix) })
}

// SameScope reports whether a run made under landing scope key is compared with scope: the same key, or both in the
// family ScopeFamily names (tests picked per file: the key changes with every diff, and each test is judged on its own).
func (s *Settings) SameScope(key, scope string) bool {
	if s.ScopeFamily != "" && slices.Contains(strings.Split(scope, "+"), s.ScopeFamily) {
		return slices.Contains(strings.Split(key, "+"), s.ScopeFamily)
	}
	return key == scope
}

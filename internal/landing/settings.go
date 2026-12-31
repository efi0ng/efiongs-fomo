// Package landing tests a pull request before it merges: it pins the head and base, builds the trial merge, works out
// what the diff needs tested and the most the run may spend. Every project fact is in the [landing] table of the
// factory.toml of the installed release; nothing here names a project, and nothing a pull request changes can alter a
// setting, the spend ceiling or the commit author.
package landing

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
)

// Settings is the [landing] table. Every key is required except those marked optional; an unknown key or a missing
// one is refused by name. Paths in the diff are slash-separated globs: * stays inside a folder, ** crosses folders.
type Settings struct {
	// StartScript is the path, in the merged commit, of the one file a pod is given.
	StartScript string `toml:"start_script"`
	// ScopeCommand is the merged commit's own scope code, run in the trial merge with the base and the merge
	// commit appended as arguments. It prints {"key", "tests", "uncovered", "static"} as JSON, and may name the pod
	// to rent in "pod": "gpu" or "cpu". ScopeUser is the
	// separate user it runs as where the host has one.
	ScopeCommand []string `toml:"scope_command"`
	ScopeUser    string   `toml:"scope_user"`
	// FloorPaths are the scope's own rules: a diff touching one is never `none` and always runs FloorTests.
	FloorPaths []string `toml:"floor_paths"`
	FloorTests []string `toml:"floor_tests"`
	// CardPaths are the cards: a diff that only modifies them (not CardExcept) needs no pod. AuditBranchPrefix
	// (optional) names the branches whose empty diff counts the same.
	CardPaths         []string `toml:"card_paths"`
	CardExcept        []string `toml:"card_except"`         // optional
	AuditBranchPrefix string   `toml:"audit_branch_prefix"` // optional

	// DeployKey is the read-only deploy key; DeployKeyProof holds the hex sha-256 of the key a verified host has
	// installed. A job runs only when they agree.
	DeployKey      string `toml:"deploy_key"`
	DeployKeyProof string `toml:"deploy_key_proof"`
	// The bot that tests: its login is the only author whose statuses are trusted; its name and email are the
	// committer of the job's clone.
	BotLogin string `toml:"bot_login"`
	BotName  string `toml:"bot_name"`
	BotEmail string `toml:"bot_email"`

	// SpendKey names the setting (environment or one-run) that may lower or set the cap; SpendDefault is its
	// default and SpendCeiling its highest value. SuiteSpend is the whole-suite run's cap, which no setting changes.
	SpendKey     string  `toml:"spend_key"`
	SpendDefault float64 `toml:"spend_default"`
	SpendCeiling float64 `toml:"spend_ceiling"`
	SuiteSpend   float64 `toml:"suite_spend"`

	// Cards are the pod cards to try first; ExcludeProviders (optional) are left out; PodEnv (optional) is extra
	// environment for the start script.
	Cards            []string          `toml:"cards"`
	ExcludeProviders []string          `toml:"exclude_providers"` // optional
	PodEnv           map[string]string `toml:"pod_env"`           // optional

	// ReadingCommand (optional) is what is run on a pod to read how busy its host is: it prints {"free", "slowdown"} as JSON
	// on its last line; without it the release's pinned pod-check is put on the pod and read (reading.go). ReadyKey
	// (optional) names the setting that may set the ready time, in seconds from 30 to 900. SuiteWorkers (optional) is the
	// suite's worker count: the pinned pod-check loads at most that many CPUs when it reads a pod (0: every usable CPU).
	ReadingCommand string `toml:"reading_command"` // optional
	ReadyKey       string `toml:"ready_key"`       // optional
	SuiteWorkers   int    `toml:"suite_workers"`   // optional
	// FullRunPod (optional) is the pod a full run asked for on a commit rents: "cpu" or "gpu"; "" is a card pod.
	FullRunPod string `toml:"full_run_pod"` // optional

	// Project commands (argument lists, run in the installed release, never in the pull request's tree); each optional.
	// BeforePod exits 0 to go on, 1 to stop the run with its output as the reason; any other end is only said.
	// PodCheck is the check of a pod, run by the lease. ProseOnly gets the changed paths on stdin, NUL-separated,
	// and exits 0 when every one is prose. AfterPass runs after a passed pull request test and only reports.
	BeforePod []string `toml:"before_pod"` // optional
	PodCheck  []string `toml:"pod_check"`  // optional
	ProseOnly []string `toml:"prose_only"` // optional
	AfterPass []string `toml:"after_pass"` // optional

	Limits Limits `toml:"limits"`
}

// Limits are the host's: seconds unless a name says otherwise. None has a default.
type Limits struct {
	Scope     int `toml:"scope_seconds"`   // the scope command
	Git       int `toml:"git_seconds"`     // one git call
	Clone     int `toml:"clone_seconds"`   // the one clone
	Command   int `toml:"command_seconds"` // one project command
	Ready     int `toml:"ready_seconds"`   // a pod must be fit this long after it began to run
	Renting   int `toml:"renting_seconds"`
	PodCap    int `toml:"pod_cap_seconds"`
	Renew     int `toml:"renew_seconds"`
	Poll      int `toml:"poll_seconds"`
	Grace     int `toml:"grace_seconds"`
	FailedMax int `toml:"max_failed_starts"`
	Removed   int `toml:"removed_before_use"`

	MinFreeCPUs float64 `toml:"min_free_cpus"`
	MaxSlowdown float64 `toml:"max_slowdown"`
}

// SpendFloor is the lowest cap a setting may give, whatever the table says.
const SpendFloor = 0.10

// Load reads and checks the [landing] table of folder's factory.toml; other tools' tables are ignored. A refusal
// names the key it is about.
func Load(folder string) (Settings, error) {
	file := filepath.Join(folder, "factory.toml")
	text, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", file, err)
	}
	return Parse(string(text), file)
}

// Parse is Load of the text of a factory.toml, which file names in a refusal.
func Parse(text, file string) (Settings, error) {
	var doc struct {
		Landing *Settings `toml:"landing"`
	}
	md, err := toml.Decode(text, &doc)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", file, err)
	}
	if doc.Landing == nil {
		return Settings{}, fmt.Errorf("%s has no [landing] table", file)
	}
	for _, k := range md.Undecoded() {
		if len(k) > 0 && k[0] == "landing" {
			return Settings{}, fmt.Errorf("%s: [landing] has an unknown key %s", file, k)
		}
	}
	if name := missingKey(md, []string{"landing"}, reflect.TypeOf(Settings{})); name != "" {
		return Settings{}, fmt.Errorf("%s: [landing] %s is missing", file, name)
	}
	if err := doc.Landing.validate(); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", file, err)
	}
	return *doc.Landing, nil
}

// missingKey is the first required key of typ not defined under path, as the table spells it; "" when none is.
func missingKey(md toml.MetaData, path []string, typ reflect.Type) string {
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		if field.Type.Kind() == reflect.Struct {
			sub := append(append([]string{}, path...), name)
			if !md.IsDefined(sub...) {
				return name + " (a table)"
			}
			if inner := missingKey(md, sub, field.Type); inner != "" {
				return name + "." + inner
			}
			continue
		}
		if !optional[name] && !md.IsDefined(append(append([]string{}, path...), name)...) {
			return name
		}
	}
	return ""
}

var optional = map[string]bool{"card_except": true, "audit_branch_prefix": true, "exclude_providers": true, "pod_env": true, "reading_command": true, "ready_key": true,
	"suite_workers": true, "full_run_pod": true, "before_pod": true, "pod_check": true, "prose_only": true, "after_pass": true}

func (s Settings) validate() error {
	for _, field := range []struct{ key, value string }{{"start_script", s.StartScript}, {"scope_user", s.ScopeUser}, {"bot_login", s.BotLogin},
		{"bot_name", s.BotName}, {"bot_email", s.BotEmail}, {"spend_key", s.SpendKey}} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("[landing] %s is empty", field.key)
		}
	}
	if filepath.IsAbs(s.StartScript) || strings.HasPrefix(s.StartScript, "/") || strings.Contains(s.StartScript, "..") {
		return fmt.Errorf("[landing] start_script %q must be a path inside the repository", s.StartScript)
	}
	// The keys are paths on the host that lands, which need not be the machine reading this (a watch on Windows of a
	// project that lands on Linux): absolute there or here is enough.
	for key, p := range map[string]string{"deploy_key": s.DeployKey, "deploy_key_proof": s.DeployKeyProof} {
		if !path.IsAbs(p) && !filepath.IsAbs(p) {
			return fmt.Errorf("[landing] %s must be an absolute path", key)
		}
	}
	if len(s.ScopeCommand) == 0 || s.ScopeCommand[0] == "" {
		return fmt.Errorf("[landing] scope_command is empty")
	}
	if len(s.Cards) == 0 {
		return fmt.Errorf("[landing] cards is empty")
	}
	for key, argv := range map[string][]string{"before_pod": s.BeforePod, "pod_check": s.PodCheck, "prose_only": s.ProseOnly, "after_pass": s.AfterPass} {
		if argv != nil && (len(argv) == 0 || argv[0] == "") {
			return fmt.Errorf("[landing] %s is empty", key)
		}
	}
	if !(SpendFloor <= s.SpendDefault && s.SpendDefault <= s.SpendCeiling) || math.IsNaN(s.SpendCeiling) {
		return fmt.Errorf("[landing] spend_default must be from %.2f up to spend_ceiling", SpendFloor)
	}
	if s.FullRunPod != "" && s.FullRunPod != PodCPU && s.FullRunPod != PodGPU {
		return fmt.Errorf("[landing] full_run_pod must be %q or %q", PodCPU, PodGPU)
	}
	if s.SuiteWorkers < 0 {
		return fmt.Errorf("[landing] suite_workers must not be negative")
	}
	if s.SuiteSpend < SpendFloor {
		return fmt.Errorf("[landing] suite_spend must be at least %.2f", SpendFloor)
	}
	l := reflect.ValueOf(s.Limits)
	for i := 0; i < l.NumField(); i++ {
		if value := l.Field(i); value.CanInt() && value.Int() <= 0 || value.CanFloat() && value.Float() <= 0 {
			name, _, _ := strings.Cut(l.Type().Field(i).Tag.Get("toml"), ",")
			return fmt.Errorf("[landing.limits] %s must be above 0", name)
		}
	}
	return nil
}

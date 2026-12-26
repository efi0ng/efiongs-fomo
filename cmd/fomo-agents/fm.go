package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// fmSkill is the Floor manager's skill (named for the PM until its rename), placed as an optional skill of the place.
const fmSkill = "efiongs-fomo-pm"

// fmModels are the Factory's orchestrator models per harness, as the Factory's own factory.toml has them: the place's
// factory.toml carries them so the Floor manager does not start on a harness's default model. A test keeps them equal.
var fmModels = map[string]string{"claude": "claude-opus-5-5", "opencode": "openai/gpt-6.2-sol"}

// fmFactoryToml is the place's factory.toml: the Factory's file, written on every run, so a later change of what it must
// hold reaches every machine.
func fmFactoryToml(rng string) string {
	var b strings.Builder
	b.WriteString("# Written by fomo-agents fm and fm setup on every run: the Factory's range and models. Edit nothing here.\n")
	fmt.Fprintf(&b, "[agents]\npackage = %q\noptional = [%q]\n", rng, fmSkill)
	for _, h := range agentconf.Harnesses {
		fmt.Fprintf(&b, "\n[agents.%s]\nmodel = %q\n", h, fmModels[h])
	}
	return b.String()
}

// fmCommand is `fomo-agents fm setup` and `fomo-agents fm HARNESS [flags] [-- hints...]`: the Floor manager's place on this
// machine, and a session started in it.
func fmCommand(args []string, out, errs io.Writer, e env) int {
	own, hints := args, []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		own, hints = args[:i], args[i+1:]
	}
	setup := len(own) > 0 && own[0] == "setup"
	if len(own) == 0 || (!setup && !slices.Contains(agentconf.Harnesses, own[0])) || (setup && len(hints) > 0) {
		fmt.Fprintf(errs, "fomo-agents: fm needs setup or a harness: %s\n%s\n", strings.Join(agentconf.Harnesses, ", "), usage)
		return exitUsage
	}
	flags := flag.NewFlagSet("fm", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	o := &options{}
	flags.StringVar(&o.repo, "repo", agentpkg.DefaultRepo, "the package repository")
	cacheFlag(flags, o, e)
	var exe string
	var exeArgs stringList
	if !setup {
		flags.StringVar(&exe, "exe", "", "the harness program to start (default: the one on the PATH)")
		flags.Var(&exeArgs, "exe-arg", "an argument for --exe's program, before the others (repeatable)")
	}
	if err := flags.Parse(own[1:]); err != nil || flags.NArg() != 0 {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	var code int
	var err error
	if setup {
		err = fmSetup(*o, out, e)
	} else {
		code, err = fmStart(*o, own[0], exe, exeArgs, hints, errs, e)
	}
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		return exitFailed
	}
	return code
}

func fmPlace(e env) (string, error) {
	if e.home == "" {
		return "", errors.New("this user has no home folder, so there is no place for the Floor manager")
	}
	return fmplace.Dir(e.home), nil
}

// fmSetup makes the place if missing and brings it to the Factory's range: its factory.toml, .fomo and .fomo-bin/fomo.
// It never writes pm.toml, page.md, notes.md or .env: they are the developer's.
func fmSetup(o options, out io.Writer, e env) error {
	place, err := fmPlace(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(place, 0o755); err != nil {
		return err
	}
	if err := fmRefresh(o, place, "", true, out, e); err != nil {
		return err
	}
	fmt.Fprintf(out, "the Floor manager's place: %s\nleft for you:\n", place)
	if _, err := os.Stat(filepath.Join(place, "pm.toml")); err != nil {
		fmt.Fprintf(out, "  write %s: the keys `pm-check` prints when it is missing\n", filepath.Join(place, "pm.toml"))
	}
	if fmIdentity(place) == "" {
		fmt.Fprintf(out, "  write %s with one line, FOMO_IDENTITY=<name>: the Floor manager's own Linear identity\n", filepath.Join(place, ".env"))
	}
	fmt.Fprintln(out, "  run fomo-agents settings --clone DIR (every clone on this machine) if it has not run since this place was made: it trusts the place")
	if _, err := os.Stat(fmLauncher(place, e)); err != nil {
		fmt.Fprintf(out, "the launcher %s is not placed (see the note above), so there is no start line yet: run fomo-agents fm setup again once the release has it\n", fmLauncher(place, e))
		return nil
	}
	fmt.Fprintf(out, "start it from any folder with: %s fomo-agents fm claude\n", fmLauncher(place, e))
	return nil
}

func fmLauncher(place string, e env) string {
	return filepath.Join(place, launcher.BinDir, launcher.Name(e.launcher.goos))
}

// fmRefresh writes the place's factory.toml (the Factory's range and models) and places the highest release in the range,
// with the launcher. When strict is false, a range or release that cannot be got leaves the place as it is, with a warning,
// if it has a whole .fomo: a Floor manager with no network still starts.
func fmRefresh(o options, place, harness string, strict bool, out io.Writer, e env) error {
	rng, err := agentpkg.FactoryRange(o.repo)
	if err != nil {
		if _, whole := agentproject.Current(place, e.foldCase); strict || !whole {
			return err
		}
		fmt.Fprintf(out, "warning: %v; starting on the %s the place has\n", err, agentproject.Dir)
		return nil
	}
	saveRange(o, rng)
	text := fmFactoryToml(rng)
	path := filepath.Join(place, "factory.toml")
	if err := writeIfChanged(path, text); err != nil {
		return err
	}
	// OpenCode finds the placed skills and the plugin that sets its model through these pointers, as a project tracks them.
	if err := writeIfChanged(filepath.Join(place, "opencode.json"), fmOpenCodeJSON); err != nil {
		return err
	}
	cfg, err := agentconf.Load(path)
	if err != nil {
		return err
	}
	e.cwd, e.noRepo = place, true
	e.lister = agentcheck.Memo(e.lister)
	if err := placeInto(o, place, cfg, harness, false, out, e); err != nil {
		return err
	}
	if err := placeLauncher(place, out, e); err != nil {
		if strict {
			return err
		}
		fmt.Fprintf(out, "warning: %v\n", err)
	}
	return nil
}

// fmOpenCodeJSON is the place's opencode.json, the Factory's file like factory.toml: the pointers `check` asks a project to track.
const fmOpenCodeJSON = `{
  "$schema": "https://opencode.ai/config.json",
  "skills": ["./.fomo/skills"],
  "plugins": ["./.fomo/opencode/plugin"]
}
`

func writeIfChanged(path, text string) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == text {
		return nil
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// fmIdentity is the FOMO_IDENTITY the place's own .env sets, "" when none: the base folder's settings are not the place's
// identity. An unreadable file is as good as none, and its reading error names a file and a line, never a value.
func fmIdentity(place string) string {
	values, err := secretfile.Load([]string{filepath.Join(place, ".env")})
	if err != nil {
		return ""
	}
	for k, v := range values {
		if strings.EqualFold(k, secretfile.IdentityKey) {
			return v
		}
	}
	return ""
}

// withoutIdentity is environ with FOMO_IDENTITY gone in every spelling Windows matches (names there are not case-sensitive).
func withoutIdentity(environ []string) []string {
	var kept []string
	for _, kv := range environ {
		if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, secretfile.IdentityKey) {
			continue
		}
		kept = append(kept, kv)
	}
	return kept
}

// fmPrompt is what makes the harness invoke the Floor manager's skill, with the hints after it. OpenCode has no slash
// command for a placed skill, so its prompt asks for the skill by name.
func fmPrompt(harness string, hints []string) []string {
	text := strings.Join(hints, " ")
	if harness == "claude" {
		return []string{strings.TrimSpace("/fomo:" + fmSkill + " " + text)}
	}
	return []string{"--prompt", strings.TrimSpace("Load the skill " + fmSkill + " and follow it. " + text)}
}

// fmStart brings the place to the newest release in the Factory's range, then starts harness in it with the manager's skill
// invoked and no FOMO_IDENTITY in its environment: the place's .env is the Floor manager's identity, and one in the shell
// would beat it and reach every command the session runs.
func fmStart(o options, harness, exe string, exeArgs, hints []string, errs io.Writer, e env) (int, error) {
	place, err := fmPlace(e)
	if err != nil {
		return 0, err
	}
	if _, err := os.Stat(filepath.Join(place, "factory.toml")); err != nil {
		return 0, fmt.Errorf("the Floor manager has no place at %s: run fomo-agents fm setup", place)
	}
	if err := fmRefresh(o, place, harness, false, errs, e); err != nil {
		return 0, err
	}
	if fmIdentity(place) == "" {
		fmt.Fprintf(errs, "warning: %s sets no FOMO_IDENTITY: the Floor manager's Linear writes have no identity of their own; write FOMO_IDENTITY=<name> in it\n", filepath.Join(place, ".env"))
	}
	l := e.launch
	exe, exeArgs, err = findHarness(l, harness, exe, exeArgs)
	if err != nil {
		return 0, err
	}
	if exe, err = filepath.Abs(exe); err != nil { // the folder changes before the start
		return 0, err
	}
	cfg, err := agentconf.Load(filepath.Join(place, "factory.toml"))
	if err != nil {
		return 0, err
	}
	args := harnessArgs(harness, place, cfg.Harness[harness].Model, fmPrompt(harness, hints))
	chdir := l.chdir
	if chdir == nil {
		chdir = os.Chdir
	}
	if err := chdir(place); err != nil {
		return 0, err
	}
	code, err := l.start(exe, append(slices.Clone(exeArgs), args...), withoutIdentity(l.environ))
	if err != nil {
		return 0, fmt.Errorf("cannot start %s: %v", exe, err)
	}
	return code, nil
}

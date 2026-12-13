package main

import (
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// thinkingLevels are the ":level" suffixes a model may carry (agentcheck accepts any suffix; these are the levels the
// harnesses name).
var thinkingLevels = map[string]bool{"off": true, "none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// openCodeSubcommands are the OpenCode commands that take --model: OpenCode 2's root command has no such flag and
// refuses it ("Unrecognized flag: --model in command opencode"), so the flag goes after the subcommand.
var openCodeSubcommands = map[string]bool{"run": true, "mini": true}

// harnessArgs is the argument list that starts harness with the Factory loaded: Claude Code gets --plugin-dir for the
// placed .fomo, and each harness gets the orchestrator model unless passed already names one. passed follows
// unchanged. note is a line for the user when the model could not be given.
func harnessArgs(harness, root, model string, passed []string) (args []string, note string) {
	if harness == "claude" {
		args = append(args, "--plugin-dir", filepath.Join(root, agentproject.Dir))
	}
	if model == "" || passesModel(harness, passed) {
		return append(args, passed...), ""
	}
	switch harness {
	case "opencode":
		if len(passed) == 0 || !openCodeSubcommands[passed[0]] {
			return append(args, passed...), "note: opencode: the model " + model + " is not passed: OpenCode takes --model on its run and mini commands only"
		}
		args = append(args, passed[0], "--model", openCodeModel(model))
		return append(args, passed[1:]...), ""
	default:
		return append(append(args, "--model", model), passed...), ""
	}
}

// passesModel reports whether args choose a model: --model X, --model=X or (OpenCode) -m X, -m=X.
func passesModel(harness string, args []string) bool {
	for _, a := range args {
		if a == "--model" || strings.HasPrefix(a, "--model=") {
			return true
		}
		if harness == "opencode" && (a == "-m" || strings.HasPrefix(a, "-m=")) {
			return true
		}
	}
	return false
}

// openCodeModel writes a model's thinking level as OpenCode takes it: provider/model#variant. A ":level" suffix is
// refused there as an unknown model; PI and Claude Code take the model as written.
func openCodeModel(model string) string {
	if i := strings.LastIndex(model, ":"); i >= 0 && thinkingLevels[model[i+1:]] {
		return model[:i] + "#" + model[i+1:]
	}
	return model
}

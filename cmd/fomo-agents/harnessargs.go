package main

import (
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// harnessArgs is the argument list that starts harness with the Factory loaded: Claude Code gets --plugin-dir for the
// placed .fomo, and Claude Code and PI get the orchestrator model unless passed already names one. OpenCode gets none:
// its root command takes no --model, and the placed plugin sets it on build and plan. passed follows unchanged.
func harnessArgs(harness, root, model string, passed []string) []string {
	var args []string
	if harness == "claude" {
		args = append(args, "--plugin-dir", filepath.Join(root, agentproject.Dir))
	}
	if harness == "opencode" || model == "" || passesModel(harness, passed) {
		return append(args, passed...)
	}
	return append(append(args, "--model", model), passed...)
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

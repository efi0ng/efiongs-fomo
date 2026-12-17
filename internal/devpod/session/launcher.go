package session

import (
	_ "embed"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Where the launcher and its files are on a pod.
const (
	LauncherPath = "/usr/local/bin/fomo-session"
	// ToolsDir is where the agent image keeps the pinned harnesses; its bin folder goes first on the launcher's path.
	ToolsDir = "/opt/agent-tools"
	// PromptName is the first prompt's file under the work user's ~/.fomo; the launcher writes session-harness beside it.
	PromptName = "session-prompt.txt"
)

// Where a session runs, as FOMO_PLACE tells a hook.
const (
	PlacePod    = "pod"
	PlaceTarget = "target"
)

//go:embed fomosession.sh
var launcherScript string

//go:embed fomosession.ps1
var windowsLauncherScript string

// LauncherSettings are what the launcher is given: the clone it starts in when it is given no product (a pod's), the model
// file (a path on the machine; "" when the project has none) and the pinned harnesses' folder. Place is PlacePod when empty;
// PathFirst are folders put first on the path after ToolsDir's bin.
type LauncherSettings struct {
	Clone, ModelFile, ToolsDir, Place string
	PathFirst                         []string
}

// LauncherScript is the sh launcher with its settings in place, quoted for sh.
func LauncherScript(s LauncherSettings) string {
	place := s.Place
	if place == "" {
		place = PlacePod
	}
	return strings.NewReplacer("__CLONE__", podssh.Quote(s.Clone), "__MODEL_FILE__", podssh.Quote(s.ModelFile), "__TOOLS_DIR__", podssh.Quote(s.ToolsDir),
		"__PLACE__", podssh.Quote(place), "__PATH_FIRST__", podssh.Quote(strings.Join(s.PathFirst, "\n"))).Replace(launcherScript)
}

// WindowsSettings are what the PowerShell launcher is given: the model file, the folder TEMP and TMP point at, and the folders
// put first on the path (the target's pinned harnesses).
type WindowsSettings struct {
	ModelFile, Temp string
	PathFirst       []string
}

// WindowsLauncherScript is the PowerShell launcher with its settings in place, each a single-quoted PowerShell string.
func WindowsLauncherScript(s WindowsSettings) string {
	quoted := make([]string, len(s.PathFirst))
	for i, p := range s.PathFirst {
		quoted[i] = psQuote(p)
	}
	return strings.NewReplacer("__MODEL_FILE__", psQuote(s.ModelFile), "__TEMP__", psQuote(s.Temp), "__PATH_FIRST__", strings.Join(quoted, ", ")).Replace(windowsLauncherScript)
}

// psQuote is s as one single-quoted PowerShell string.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

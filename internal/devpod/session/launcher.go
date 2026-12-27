package session

import (
	_ "embed"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Where the launcher and its files are on a pod.
const (
	LauncherPath = "/usr/local/bin/fomo-session"
	// ToolsDir is where the agent image keeps the pinned harnesses; its bin folder goes first on the launcher's path.
	ToolsDir = devpod.ToolsDir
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

// The lines that put the pinned folders and path_first on the path, in the launcher and in the check that runs a harness as
// the launcher would find it: one text, so the two cannot differ.
//
//go:embed path.sh
var pathScript string

//go:embed path.ps1
var windowsPathScript string

// LauncherSettings are what the launcher is given: the clone it starts in when it is given no product (a pod's), the model
// file (a path on the machine; "" when the project has none) and the pinned harnesses' folder. Place is PlacePod when empty;
// ReportDir is the folder the model-use reporter keeps its log and the account's cache in (a target's folder); "" (a pod's) means
// the launcher never starts a reporter. PathFirst are folders put first on the path after ToolsDir's bin, and ToolsFirst (an account's own tools folders, the first
// listed first) before every one of them.
type LauncherSettings struct {
	Clone, ModelFile, ToolsDir, Place, ReportDir string
	PathFirst, ToolsFirst                        []string
}

// LauncherScript is the sh launcher with its settings in place, quoted for sh.
func LauncherScript(s LauncherSettings) string {
	place := s.Place
	if place == "" {
		place = PlacePod
	}
	text := strings.Replace(launcherScript, "__PATH_SETUP__", pathScript, 1)
	return strings.NewReplacer("__CLONE__", podssh.Quote(s.Clone), "__MODEL_FILE__", podssh.Quote(s.ModelFile), "__TOOLS_DIR__", podssh.Quote(s.ToolsDir),
		"__PLACE__", podssh.Quote(place), "__REPORT_DIR__", podssh.Quote(s.ReportDir), "__PATH_FIRST__", podssh.Quote(strings.Join(s.PathFirst, "\n")),
		"__TOOLS_FIRST__", podssh.Quote(strings.Join(s.ToolsFirst, "\n"))).Replace(text)
}

// PathLines are the sh lines of the launcher that set the path, with the settings in place: what a check that runs a program as the
// launcher would find it starts with.
func PathLines(s LauncherSettings) string {
	return strings.NewReplacer("__TOOLS_DIR__", podssh.Quote(s.ToolsDir), "__PATH_FIRST__", podssh.Quote(strings.Join(s.PathFirst, "\n")),
		"__TOOLS_FIRST__", podssh.Quote(strings.Join(s.ToolsFirst, "\n"))).Replace(pathScript)
}

// WindowsSettings are what the PowerShell launcher is given: the model file, the folder TEMP and TMP point at, the reporter's
// folder (as in LauncherSettings), and the folders
// put first on the path (the target's pinned harnesses): ToolsFirst before PathFirst, each list's first folder first.
type WindowsSettings struct {
	ModelFile, Temp, ReportDir string
	PathFirst, ToolsFirst      []string
}

// WindowsLauncherScript is the PowerShell launcher with its settings in place, each a single-quoted PowerShell string.
func WindowsLauncherScript(s WindowsSettings) string {
	text := strings.Replace(windowsLauncherScript, "__PATH_SETUP__", windowsPathScript, 1)
	return strings.NewReplacer("__MODEL_FILE__", psQuote(s.ModelFile), "__TEMP__", psQuote(s.Temp), "__REPORT_DIR__", psQuote(s.ReportDir), "__PATH_FIRST__", psList(s.PathFirst),
		"__TOOLS_FIRST__", psList(s.ToolsFirst)).Replace(text)
}

// WindowsPathLines are the PowerShell lines of the launcher that set the path, the way PathLines are sh's.
func WindowsPathLines(s WindowsSettings) string {
	return strings.NewReplacer("__PATH_FIRST__", psList(s.PathFirst), "__TOOLS_FIRST__", psList(s.ToolsFirst)).Replace(windowsPathScript)
}

func psList(items []string) string {
	quoted := make([]string, len(items))
	for i, p := range items {
		quoted[i] = psQuote(p)
	}
	return strings.Join(quoted, ", ")
}

// psQuote is s as one single-quoted PowerShell string.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

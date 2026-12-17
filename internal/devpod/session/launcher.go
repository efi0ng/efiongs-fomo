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

//go:embed fomosession.sh
var launcherScript string

// LauncherSettings are what the launcher is given: the clone it starts in and reads factory.toml from, the model file
// (a path on the pod; "" when the project has none) and the pinned harnesses' folder.
type LauncherSettings struct{ Clone, ModelFile, ToolsDir string }

// LauncherScript is the launcher with its settings in place, quoted for sh.
func LauncherScript(s LauncherSettings) string {
	return strings.NewReplacer("__CLONE__", podssh.Quote(s.Clone), "__MODEL_FILE__", podssh.Quote(s.ModelFile), "__TOOLS_DIR__", podssh.Quote(s.ToolsDir)).Replace(launcherScript)
}

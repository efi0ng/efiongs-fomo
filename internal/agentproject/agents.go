package agentproject

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
)

// Agent is one agent file of the package: its file name, its frontmatter name and its text.
type Agent struct{ File, Name, Text string }

// ReadAgents reads the agent files of the package's agent folders, in file order.
func ReadAgents(pkg string, l agentpkg.Layout) ([]Agent, error) {
	var agents []Agent
	for _, dir := range l.AgentDirs {
		files, err := filepath.Glob(filepath.Join(pkg, dir, "*.md"))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			name, err := agentrender.Name(string(data))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
			}
			agents = append(agents, Agent{filepath.Base(f), name, string(data)})
		}
	}
	return agents, nil
}

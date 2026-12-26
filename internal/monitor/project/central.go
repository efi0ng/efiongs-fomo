package project

import (
	"fmt"
	"os"
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// Queue is one product's landing queue on a central Droplet: the daemon's note of the test it holds.
type Queue struct {
	Repository string // owner/name
	Project    string // the listed project of that repository, "" when none is
	Note       string
}

// Central is the central Droplet of this computer's box file, the one its ci-box machine file names, and nil on a
// computer whose machine file names none. It says where the daemon's notes are, one for each product; its landings are
// read from those, since their tests run on other boxes. It also says how its pool's pods begin.
func Central() (*Box, error) {
	file, err := cibox.BoxFilePath("", "")
	if err != nil || file == "" {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the box file %s cannot be read: %w", file, err)
	}
	box, err := cibox.CentralBox(string(data), file, ".")
	if err != nil {
		return nil, err
	}
	central := &Box{Name: box.Droplet.Name, ToolsFile: box.ToolsFile(), MemoryUnit: box.Services.Memory, Pods: CentralPods(box)}
	for _, p := range box.Central.Products {
		central.Queues = append(central.Queues, Queue{Repository: p.Repo, Note: path.Join(box.ProductFolders(p).Queue, landing.RequestName)})
		central.ProductBoxes = append(central.ProductBoxes, p.Box)
	}
	return central, nil
}

// CentralPods are the beginnings of the names of a central Droplet's pods and its trials', which are the Factory's own
// and no project's.
func CentralPods(box *cibox.Box) []Pod { return podsOf(box.CentralPool(), box.Trial) }

package project

import (
	"fmt"
	"os"
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// Product is one product of the box file: its landing queue on the central Droplet and its place in the log store.
type Product struct {
	Repository string // owner/name
	Project    string // the listed project of that repository, "" when none is
	Note       string // the daemon's note of the test its queue holds
	LogPrefix  string // "." is the log store's root
}

// Box is what a box file says of its central Droplet: its name and what the Monitor reads of it. Paths are the box's own (Linux).
type Box struct {
	Name         string // the Droplet's name: its tailnet host name and its DigitalOcean tag
	ToolsFile    string // the daemon's note of the tooling it runs (tools.json)
	Products     []Product
	ProductBoxes []string // the product boxes, by name, in the box file's order
	Pods         []Pod    // how the names of the pool's pods and its trials' begin
	StoreKeys    string   // the log store's [keys] table: names, never a value
}

// Central is the central Droplet of this computer's box file, the one its ci-box machine file names, and nil on a
// computer whose machine file names none. It says where the daemon's notes are, one for each product; its landings are
// read from those, since their tests run on other boxes. It also says how its pool's pods begin and how the log store is read.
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
	keys, err := box.StoreKeys()
	if err != nil {
		return nil, err
	}
	central := &Box{Name: box.Droplet.Name, ToolsFile: box.ToolsFile(), Pods: CentralPods(box), StoreKeys: keys}
	for _, p := range box.Central.Products {
		central.Products = append(central.Products, Product{Repository: p.Repo, Note: path.Join(box.ProductFolders(p).Queue, landing.RequestName), LogPrefix: p.LogPrefix})
		central.ProductBoxes = append(central.ProductBoxes, p.Box)
	}
	return central, nil
}

// CentralPods are the beginnings of the names of a central Droplet's pods and its trials', which are the Factory's own
// and no project's.
func CentralPods(box *cibox.Box) []Pod { return podsOf(box.CentralPool(), box.Trial) }

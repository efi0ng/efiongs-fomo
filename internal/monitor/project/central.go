package project

import (
	"fmt"
	"os"
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Pod is a pod kind and the beginning of the names of its machines.
type Pod struct {
	Kind  string // "review", "session", "landing", or the same with "trial " before it
	Begin string
}

// Product is one product of the box file: its landing queue on the central Droplet and its place in the log store.
type Product struct {
	Repository string // owner/name
	Box        string // the product box its tests run on
	Project    string // the listed project of that repository, "" when none is
	Note       string // the daemon's note of the test its queue holds
	LogPrefix  string // "." is the log store's root
}

// Box is what a box file says of its central Droplet: its name and what the Monitor reads of it. Paths are the box's own (Linux), File
// apart.
type Box struct {
	Name         string // the Droplet's name: its tailnet host name and its DigitalOcean tag
	File         string // the box file on this computer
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
	file, err := cibox.BoxFilePath("")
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
	central := &Box{Name: box.Droplet.Name, File: file, ToolsFile: box.ToolsFile(), Pods: CentralPods(box), StoreKeys: box.StoreKeys()}
	for _, p := range box.Central.Products {
		central.Products = append(central.Products, Product{Repository: p.Repo, Box: p.Box, Note: path.Join(box.ProductFolders(p).Queue, landing.RequestName), LogPrefix: p.LogPrefix})
		central.ProductBoxes = append(central.ProductBoxes, p.Box)
	}
	return central, nil
}

// CentralPods are the beginnings of the names of a central Droplet's pods and its trials', which are the Factory's own
// and no project's.
func CentralPods(box *cibox.Box) []Pod { return podsOf(box.CentralPool(), box.Trial) }

// podsOf are the beginnings a pool's settings and a box's trials give, in the order review, session, landing, then the
// trials'.
func podsOf(p pool.Config, trial cibox.Trial) []Pod {
	pods := []Pod{{"review", p.Prefix}}
	if p.Dev != nil {
		pods = append(pods, Pod{"session", p.Dev.NamePrefix})
	}
	if p.Landing != nil {
		pods = append(pods, Pod{"landing", p.Landing.NamePrefix})
	}
	return append(pods, Pod{"trial review", trial.PodPrefix}, Pod{"trial session", trial.DevPrefix}, Pod{"trial landing", trial.LandingPrefix})
}

package sources

import (
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

// boxLogs is the log store as the box file gives it: opened once for the central Droplet, with its key names and the Monitor's
// own secrets. With a box file that cannot be read, every reading of it fails: no one knows which repositories are products.
type boxLogs struct {
	root     Store  // nil on a computer with no box file
	repo     string // the product's repository when the box file has one product: a pod's record names none
	products []project.Product
	broken   bool
}

func (d Deps) boxLogs() boxLogs {
	if err := d.CentralErr; err != nil {
		return boxLogs{broken: true, root: func(...string) (int, string) { return 1, err.Error() }}
	}
	if d.Central == nil {
		return boxLogs{}
	}
	l := boxLogs{root: d.Store, products: d.Central.Products}
	if l.root == nil {
		l.root = RealStore(d.Central.StoreKeys, d.Secrets)
	}
	if len(l.products) == 1 {
		l.repo = l.products[0].Repository
	}
	return l
}

// of is the store as the product of this repository sees it; nil when the repository is no product's.
func (l boxLogs) of(repository string) Store {
	if l.broken {
		return l.root
	}
	for _, p := range l.products {
		if strings.EqualFold(p.Repository, repository) {
			return below(l.root, p.LogPrefix)
		}
	}
	return nil
}

// below is the store as a product's place in it: ci-logs/<rest> is read as ci-logs/<place>/<rest>, and listed keys are given back
// without the place, so a reader can tell its own records from those of a place nested below it.
func below(store Store, place string) Store {
	place = path.Clean(place)
	if place == "." {
		return store
	}
	root := ciLogsPrefix + place + "/"
	return func(args ...string) (int, string) {
		if len(args) != 2 {
			return store(args...)
		}
		code, out := store(args[0], root+strings.TrimPrefix(args[1], ciLogsPrefix))
		if code != 0 || args[0] != "list" {
			return code, out
		}
		lines := strings.Split(out, "\n")
		for i, line := range lines {
			if rest, ok := strings.CutPrefix(line, root); ok {
				lines[i] = ciLogsPrefix + rest
			}
		}
		return code, strings.Join(lines, "\n")
	}
}

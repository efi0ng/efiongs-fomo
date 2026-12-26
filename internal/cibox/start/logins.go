package start

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// A product box's logins are the central Droplet's to make (its broker is the one they open) and the product box's to
// hold: its start reads them over ssh and writes them on the new box. This computer keeps none of them and says none.

// login is one file of a product box's logins: where the central Droplet holds it and where the box does.
type login struct{ from, to string }

// loginFiles are box's: its own broker logins, which the central Droplet made for it alone, and the two files of the
// central daemon's user that every holder of a pool lease has, the pool's address and the pods' key.
func loginFiles(box *cibox.Box) []login {
	made := path.Join(cibox.ProductLogins, box.Product.Box)
	places := map[string]string{
		brokerconf.JobsCred: path.Join(box.Pool.Dir, brokerconf.JobsCred), brokerconf.CallerCred: box.JobCaller(),
		brokerconf.AgentCred: path.Join(box.CredsDir(), brokerconf.AgentCred), brokerconf.DriverCred: path.Join(box.Pool.Dir, brokerconf.DriverCred),
	}
	var files []login
	for _, name := range brokerconf.BoxFiles {
		files = append(files, login{path.Join(made, name), places[name]})
	}
	for _, name := range []string{cibox.PoolConfigName, cibox.AgentKeyName} {
		file := path.Join(box.CredsDir(), name)
		files = append(files, login{file, file})
	}
	return files
}

// readLogins reads them from the central Droplet at ip, in the order of loginFiles, or says why the start cannot.
func (r *run) readLogins(ctx context.Context, box *cibox.Box, central, ip string) (logins [][]byte, refusal string) {
	for _, f := range loginFiles(box) {
		data, err := remote.Get(ctx, r.d.SSH, ip, f.from)
		if err != nil {
			return nil, fmt.Sprintf("the central Droplet %s gave no logins for the product box %s (%v): it makes them when it starts, so one added to the box file since needs that Droplet stopped and started again",
				central, box.Product.Box, err)
		}
		logins = append(logins, data)
	}
	return logins, ""
}

// putLogins writes them on the product box, with the log store's settings in client mode: the broker and the driver
// login, and no key of the bucket.
func (r *run) putLogins(ctx context.Context, p plan) error {
	box := r.d.Box
	for i, f := range loginFiles(box) {
		if err := r.put(ctx, f.to, p.logins[i], 0o600); err != nil {
			return err
		}
	}
	store := strings.TrimLeft(cistoreConfig(box, "", box.Product.Broker, path.Join(box.Pool.Dir, brokerconf.DriverCred), false), "\n") // no [keys] table
	return r.put(ctx, path.Join(box.Pool.Dir, "cistore.toml"), []byte(store), 0o644)
}

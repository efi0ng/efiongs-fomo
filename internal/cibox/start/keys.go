package start

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// With broker keys chosen, a program of an older release reads no login. So a start is refused while the release it
// would install, or the one a product box runs, is such a release. The words brokerlogin.BadSeed tell them apart: only a
// program that reads a key from a credentials file holds them.

// pinnedRefusal is why the release this computer pins, which a new box takes, cannot use keys.
func (r *run) pinnedRefusal() string {
	program, err := r.d.PoolProgram()
	switch {
	case err != nil:
		return err.Error()
	case !bytes.Contains(program, []byte(brokerlogin.BadSeed)):
		return "the box's logins are to be keys (droplet.broker_keys) and the release this computer pins cannot read one: pin a newer release (`fomo pin`), or take broker_keys out of the box file"
	}
	return ""
}

// keysRefusal is why a central Droplet's start cannot give keys, "" when the box file chooses none or every program that
// would sign in can read one. A live start also asks each product box that is up, which it would give the new logins.
func (r *run) keysRefusal(ctx context.Context) (string, error) {
	box := r.d.Box
	if !box.Central.Droplet.BrokerKeys {
		return "", nil
	}
	if why := r.pinnedRefusal(); why != "" || r.trial {
		return why, nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range box.Central.Products {
		peer, up := st.Find(p.Box)
		if !up && len(st.Online(p.Box)) == 0 {
			continue // off: it is built anew from the pin
		}
		if !up {
			return fmt.Sprintf("cannot tell which machine on the tailnet is the product box %s (%s), so whether it can read a key: remove the old one in Tailscale's console", p.Box, strings.Join(st.Online(p.Box), ", ")), nil
		}
		reads, err := r.readsKeys(ctx, box.ProductBoxOf(p), peer.IP)
		if err != nil {
			return err.Error(), nil
		}
		if !reads {
			// A box updates itself from the central Droplet and is asked about its jobs through it, and a start may find that
			// Droplet gone: only --force ends the box then.
			return fmt.Sprintf("the product box %[1]s is up on a release that cannot read a key: end it with `ci-box stop --product %[1]s --force` (which ends any job on it), then run this start again, then `ci-box start --product %[1]s`", p.Box), nil
		}
	}
	return "", nil
}

// readsKeys is whether the product box at ip runs a job service that reads a key from a credentials file.
func (r *run) readsKeys(ctx context.Context, box *cibox.Box, ip string) (bool, error) {
	name, program := box.Droplet.Name, box.Program("job-runner")
	res, err := r.d.SSH.Run(ctx, ip, "grep -q -F -e "+remote.Quote(brokerlogin.BadSeed)+" "+remote.Quote(program), nil, sshLimit)
	if err != nil || (res.Code != 0 && res.Code != 1) {
		return false, fmt.Errorf("cannot tell whether the product box %s can read a key (exit %d): %v", name, res.Code, err)
	}
	return res.Code == 0, nil
}

// holdKeys is whether any of the login files is a key's.
func holdKeys(logins [][]byte) bool {
	return slices.ContainsFunc(logins, func(data []byte) bool { return bytes.Contains(data, []byte(`"seed"`)) })
}

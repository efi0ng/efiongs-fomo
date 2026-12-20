package stop

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
)

// loginsAreTheBoxs is the prefixes to sweep and "" when this computer's saved logins are the box's own, else why not: they name another box's address, or
// their pod prefixes are not the ones this box's pods have. The pool's providers' keys reach every pod of the account, the live landings' too, so a sweep
// takes only prefixes the box's own settings give (a trial's: only its name), never an empty one. A saved file from before the project had a landing
// table has no landing prefix: it is the live box's, and the sweep names the box's own; a trial's saved logins always have one.
func (r *run) loginsAreTheBoxs(login Pool, host, ip string) (poolfile.Prefixes, string) {
	if ip != "" && host != "" && host != ip {
		return poolfile.Prefixes{}, fmt.Sprintf("this PC's logins are for the box at %s, not %s's at %s", host, r.o.Name, ip)
	}
	pod, landing, err := login.Prefixes()
	if err != nil {
		return poolfile.Prefixes{}, "this PC's logins cannot be read"
	}
	want, err := r.wantedPrefixes()
	if err != nil {
		return want, err.Error()
	}
	if pod != want.Pod || ((landing != "" || r.trial) && landing != want.Landing) {
		return want, fmt.Sprintf("this PC's logins (pod prefix %q, landing prefix %q) are not %s's", pod, landing, r.o.Name)
	}
	return want, ""
}

// wantedPrefixes are the pod prefixes of the box being stopped: a trial's come from its name alone, the live box's from the project's pool settings,
// which may not reach a trial's pods or the dev pods.
func (r *run) wantedPrefixes() (poolfile.Prefixes, error) {
	t := r.d.Box.Trial
	if r.trial {
		return refuseEmpty(poolfile.Prefixes{Pod: t.PodPrefixOf(r.o.Name), Dev: t.DevPrefixOf(r.o.Name), Landing: t.LandingPrefixOf(r.o.Name)})
	}
	text, err := r.d.Template()
	if err != nil {
		return poolfile.Prefixes{}, fmt.Errorf("the project's pool settings cannot be read")
	}
	want, err := poolfile.PrefixesOf(text)
	if err != nil {
		return want, err
	}
	if want, err = refuseEmpty(want); err != nil {
		return want, err
	}
	for _, other := range []string{t.PodPrefix, t.LandingPrefix, want.Dev} {
		for _, mine := range []string{want.Pod, want.Landing} {
			if other != "" && (strings.HasPrefix(other, mine) || strings.HasPrefix(mine, other)) {
				return want, fmt.Errorf("the project's pod prefix %q reaches pods that are not the box's", mine)
			}
		}
	}
	return want, nil
}

// refuseEmpty refuses an empty prefix: it would match every pod of the account.
func refuseEmpty(p poolfile.Prefixes) (poolfile.Prefixes, error) {
	if p.Pod == "" || p.Landing == "" {
		return p, fmt.Errorf("a pod prefix is empty, which would match every pod of the account")
	}
	return p, nil
}

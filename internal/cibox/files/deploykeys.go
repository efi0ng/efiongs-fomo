package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// deployKeys reads every repository's deploy key on this computer, in the order of the box's RepoKeys: all of them
// before anything is sent.
func (r *run) deployKeys() ([][]byte, error) {
	keys := r.d.Box.RepoKeys()
	data := make([][]byte, len(keys))
	var missing []string
	for i, k := range keys {
		file := filepath.Join(r.d.Home, filepath.FromSlash(k.File))
		text, err := os.ReadFile(file)
		if err != nil {
			missing = append(missing, file)
			continue
		}
		data[i] = []byte(cibox.LF(string(text)))
	}
	if len(missing) > 0 {
		return nil, failf("not sent, missing here: %s", strings.Join(missing, ", "))
	}
	return data, nil
}

// pushDeployKeys sends the central Droplet at ip each repository's deploy key (its products', then the review desk's own), and
// with products each product box that is up its own. sent names what had arrived, whether or not it ends in an error.
func (r *run) pushDeployKeys(ctx context.Context, ip string, products bool, data [][]byte) (sent []string, err error) {
	box := r.d.Box
	keys := box.RepoKeys()
	for i, k := range keys {
		if err := r.putKey(ctx, ip, k.Key, k.Proof, data[i]); err != nil {
			return sent, err
		}
		sent = append(sent, k.Key)
	}
	r.say("deploy keys sent to %s: %d", r.name, len(keys))
	if !products {
		r.say("a trial product box gets its deploy key at its start: none is sent here")
		return sent, nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return sent, failf("could not ask Tailscale about the product boxes")
	}
	for i, p := range box.Central.Products {
		peer, up := st.Find(p.Box)
		if !up {
			r.say("%s is not on the tailnet: its deploy key is not sent; its start sends it", p.Box)
			continue
		}
		text, there, err := r.readIfThere(ctx, peer.IP, cibox.ProductCopy)
		if err != nil {
			return sent, err
		}
		note, err := cibox.ParseProductNote(text)
		if !there || err != nil || !strings.EqualFold(note.Repo, p.Repo) {
			r.say("%s is not %s's product box: no key was sent to it", p.Box, p.Repo)
			continue
		}
		if err := r.putKey(ctx, peer.IP, note.DeployKey, note.DeployKeyProof, data[i]); err != nil {
			return sent, err
		}
		sent = append(sent, "the deploy key of "+p.Box)
		r.say("deploy key sent to %s", p.Box)
	}
	return sent, nil
}

// putKey writes a deploy key on the box, the daemon user's, and its proof, in folders it makes when they are not there.
func (r *run) putKey(ctx context.Context, ip, key, proof string, data []byte) error {
	res, err := r.d.SSH.Run(ctx, ip, "mkdir -p "+remote.Quote(path.Dir(key))+" "+remote.Quote(path.Dir(proof)), nil, callLimit)
	if err != nil || res.Code != 0 {
		return failf("could not make the folders of %s on the box", key)
	}
	if err := r.write(ctx, ip, key, r.d.Box.Users.Daemon, data, nil); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if err := remote.Put(ctx, r.d.SSH, ip, proof, []byte(hex.EncodeToString(sum[:])+"\n"), "root", "root", 0o644, nil); err != nil {
		return failf("the write of %s failed; run it again", proof)
	}
	return nil
}

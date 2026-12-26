package cibox

import "path"

// RepoKey is one repository's read-only deploy key: this computer's file (below the user's home), and its place on a
// box with the place of its proof, the key's sha-256, which says a start put that key there.
type RepoKey struct{ File, Key, Proof string }

// RepoKey is p's key on a central Droplet: a place of its own, by the repository's name.
func (b *Box) RepoKey(p Product) RepoKey {
	return RepoKey{File: p.DeployKey, Key: path.Join(b.Folders.Home, ".ssh", "repos", p.Repo), Proof: path.Join("/etc/efiongs-fomo/deploy", p.Repo+".sha256")}
}

// RepoKeys are the deploy keys a start puts on the box: one for each product of a central Droplet, the first of them the
// box's own, else the one the box's [landing] table places.
func (b *Box) RepoKeys() []RepoKey {
	if b.Central == nil {
		return []RepoKey{{File: b.PC.DeployKeyFile, Key: b.Landing.DeployKey, Proof: b.Landing.DeployKeyProof}}
	}
	keys := make([]RepoKey, len(b.Central.Products))
	for i, p := range b.Central.Products {
		keys[i] = b.RepoKey(p)
	}
	return keys
}

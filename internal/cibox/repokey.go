package cibox

import (
	"path"
	"strings"
)

// RepoKey is one repository's read-only deploy key: this computer's file (below the user's home), and its place on a
// box with the place of its proof, the key's sha-256, which says a start put that key there.
type RepoKey struct{ File, Key, Proof string }

// RepoKey is p's key on a central Droplet.
func (b *Box) RepoKey(p Product) RepoKey { return b.repoKey(p.Repo, p.DeployKey) }

// repoKey is a repository's key on a central Droplet: a place of its own, by the repository's name.
func (b *Box) repoKey(repo, file string) RepoKey {
	return RepoKey{File: file, Key: path.Join(b.Folders.Home, ".ssh", "repos", repo), Proof: path.Join("/etc/efiongs-fomo/deploy", repo+".sha256")}
}

// ReviewKey is the deploy key the review desk's repository r is cloned with: a product's repository has the product's,
// another the one the box file names for it; false for one with none, which is public.
func (b *Box) ReviewKey(r BoxReviewRepo) (RepoKey, bool) {
	for _, p := range b.Central.Products {
		if strings.EqualFold(p.Repo, r.Name) {
			return b.RepoKey(p), true
		}
	}
	if r.DeployKey == "" {
		return RepoKey{}, false
	}
	return b.repoKey(r.Name, r.DeployKey), true
}

// RepoKeys are the deploy keys a start puts on the box: on a central Droplet one for each product, the first of them the
// box's own, then those of the review desk's other repositories; on a product box the one its [landing] table places.
func (b *Box) RepoKeys() []RepoKey {
	if b.Central == nil {
		return []RepoKey{{File: b.PC.DeployKeyFile, Key: b.Landing.DeployKey, Proof: b.Landing.DeployKeyProof}}
	}
	keys := make([]RepoKey, len(b.Central.Products))
	for i, p := range b.Central.Products {
		keys[i] = b.RepoKey(p)
	}
	for _, r := range b.Central.Review.Repos {
		if r.DeployKey != "" {
			keys = append(keys, b.repoKey(r.Name, r.DeployKey))
		}
	}
	return keys
}

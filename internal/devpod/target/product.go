// Package target is dev-pod's work on an ssh machine that is no pool pod (a machine file's [[targets]] entry, Linux or
// Windows): the logins a pod is given, and a session started in the account with each product's hooks. A target has no lease,
// no guard and no idle removal: it is not rented and nothing here ends it.
package target

import (
	"fmt"
	"regexp"
	"strings"
)

// Product is a root folder in a repository, written repo[:root]. Only the repository root, ".", is taken for now.
type Product struct{ Repo, Root string }

var repoRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// RootDir is the root a product has when none is written.
const RootDir = "."

// ParseProduct reads repo[:root]. A root other than "." is refused, whatever it is, with the reason: the refusal comes before
// anything is sent.
func ParseProduct(s string) (Product, error) {
	repo, root, hasRoot := strings.Cut(s, ":")
	if !repoRe.MatchString(repo) || hasRoot && root == "" {
		return Product{}, fmt.Errorf("the product %q is not repo or repo:root (the repository's name, then its root folder)", s)
	}
	if !hasRoot {
		root = RootDir
	}
	if root != RootDir {
		return Product{}, fmt.Errorf("the product %q has the root %q: roots other than %q wait for monorepo support", s, root, RootDir)
	}
	return Product{repo, root}, nil
}

// String is both parts, as every file and command that names a product writes it.
func (p Product) String() string { return p.Repo + ":" + p.Root }

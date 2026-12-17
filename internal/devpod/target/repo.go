package target

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ProductOf is the product (the repository's root) the folder is in: the plan's own product when the folder is the plan's
// worktree. A worktree is named by the repository it belongs to, not by its own folder.
func ProductOf(ctx context.Context, dir string) (Product, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return Product{}, fmt.Errorf("%s is not in a git repository, so the plan's product is not known: give --product", dir)
	}
	common := filepath.Clean(strings.TrimSpace(string(out)))
	name := filepath.Base(common)
	if name == ".git" {
		name = filepath.Base(filepath.Dir(common))
	}
	return ParseProduct(strings.TrimSuffix(name, ".git"))
}

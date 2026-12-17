package target

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// originName is the repository's name by its origin remote (the last part of the URL, without .git), "" when there is no
// origin: a folder may be named anything, the repository's name is what the targets' machine file lists.
func originName(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	url := strings.TrimRight(strings.TrimSpace(string(out)), "/\\")
	if i := strings.LastIndexAny(url, `/\:`); i >= 0 {
		url = url[i+1:]
	}
	return strings.TrimSuffix(url, ".git")
}

// ProductOf is the product (the repository's root) the folder is in: the plan's own product when the folder is the plan's
// worktree. A worktree is named by the repository it belongs to, not by its own folder.
func ProductOf(ctx context.Context, dir string) (Product, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return Product{}, fmt.Errorf("%s is not in a git repository, so the plan's product is not known: give --product", dir)
	}
	if name := originName(ctx, dir); name != "" {
		return ParseProduct(name)
	}
	common := filepath.Clean(strings.TrimSpace(string(out)))
	name := filepath.Base(common)
	if name == ".git" {
		name = filepath.Base(filepath.Dir(common))
	}
	return ParseProduct(strings.TrimSuffix(name, ".git"))
}

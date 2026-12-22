package target

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// originName is the repository's name by its origin remote (the last part of the URL, without .git), "" when there is no
// origin: a folder may be named anything, the repository's name is what the targets' machine file lists.
func originName(ctx context.Context, dir string) string {
	out, err := command.Context(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	url := strings.TrimRight(strings.TrimSpace(string(out)), "/\\")
	if i := strings.LastIndexAny(url, `/\:`); i >= 0 {
		url = url[i+1:]
	}
	return strings.TrimSuffix(url, ".git")
}

// OriginAddress is the GitHub address ("owner/name") of the origin of the repository dir is in, when that repository is named
// repo; "" when it has no origin on GitHub or is another repository.
func OriginAddress(ctx context.Context, dir, repo string) string {
	out, err := command.Context(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	url := strings.TrimRight(strings.TrimSpace(string(out)), "/\\")
	var tail string
	switch {
	case strings.HasPrefix(url, "git@github.com:"):
		tail = strings.TrimPrefix(url, "git@github.com:")
	case strings.HasPrefix(url, "https://github.com/"):
		tail = strings.TrimPrefix(url, "https://github.com/")
	default:
		return ""
	}
	owner, name, ok := strings.Cut(strings.TrimSuffix(tail, ".git"), "/")
	if !ok || owner == "" || name != repo || strings.Contains(name, "/") {
		return ""
	}
	return owner + "/" + name
}

// ProductOf is the product (the repository's root) the folder is in: the plan's own product when the folder is the plan's
// worktree. A worktree is named by the repository it belongs to, not by its own folder.
func ProductOf(ctx context.Context, dir string) (Product, error) {
	cmd := command.Context(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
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

package pmcheck

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Product is one project the PM watches, as far as its own files say. Only the parts of factory.toml the check
// needs are read; the rest of the file is not looked at.
type Product struct {
	Dir  string
	File string // its factory.toml
	// Repo is owner/name from `git remote get-url origin`; "" with RepoErr set when it could not be read.
	Repo    string
	RepoErr string
	// Err is why the product cannot be read at all: its folder or factory.toml.
	Err   string
	Team  string // linear_team; "" when missing
	Label string // linear_label; "" when absent
	Base  string // [plan] base; "" when missing
	// HasDevPod is whether factory.toml has a [dev_pod] table.
	HasDevPod bool
}

// Name is how headings call the product: owner/name, else its folder.
func (p Product) Name() string {
	if p.Repo != "" {
		return p.Repo
	}
	return p.Dir
}

type factoryFile struct {
	LinearTeam  string `toml:"linear_team"`
	LinearLabel string `toml:"linear_label"`
	Plan        struct {
		Base string `toml:"base"`
	} `toml:"plan"`
}

// readProduct reads one product's folder.
func readProduct(ctx context.Context, run Runner, dir string) Product {
	p := Product{Dir: dir, File: filepath.Join(dir, "factory.toml")}
	data, err := os.ReadFile(p.File)
	if err != nil {
		p.Err = err.Error()
		return p
	}
	var f factoryFile
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		p.Err = fmt.Sprintf("%s: %v", p.File, err)
		return p
	}
	p.Team, p.Label, p.Base = f.LinearTeam, f.LinearLabel, f.Plan.Base
	p.HasDevPod = md.Type("dev_pod") == "Hash"
	r := run.Run(ctx, Call{Argv: []string{"git", "remote", "get-url", "origin"}, Dir: dir, Timeout: gitLimit})
	if why := r.reason("git remote get-url"); why != "" {
		p.RepoErr = why
		return p
	}
	if p.Repo = repoOf(strings.TrimSpace(r.Stdout)); p.Repo == "" {
		p.RepoErr = "git remote get-url: the address of origin is not owner/name"
	}
	return p
}

// repoOf is owner/name from a remote's address: https://host/owner/name.git, git@host:owner/name.git or ssh://.
func repoOf(url string) string {
	url = strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	parts := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == ':' })
	if len(parts) < 2 || strings.Contains(parts[len(parts)-1], "@") {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

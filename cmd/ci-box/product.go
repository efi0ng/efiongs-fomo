package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

// productReadLimit is all a read of a product's repository may take.
const productReadLimit = 5 * time.Minute

// productBoxAtTarget is p's box with what the product's files say at the branch it lands on, which is what its jobs
// read: the settings the box takes and their spend ceiling.
func productBoxAtTarget(ctx context.Context, central *cibox.Box, p cibox.Product, home string) (*cibox.Box, error) {
	for ref := ""; ; {
		box := central.ProductBoxOf(p)
		keyFile := filepath.Join(home, filepath.FromSlash(box.PC.DeployKeyFile))
		source, err := readProduct(ctx, start.ProductQuery{Repo: p.Repo, URL: box.Droplet.Repo, KeyFile: keyFile, HostKey: box.Droplet.HostKey, Ref: ref, Settings: p.Settings})
		if err != nil {
			return nil, fmt.Errorf("%s could not be read with %s: %w", p.Repo, keyFile, err)
		}
		if err := box.ReadProduct(source.FactoryToml, source.Settings); err != nil {
			return nil, err
		}
		if ref != "" || source.Ref == box.Product.Target {
			return box, nil
		}
		ref = box.Product.Target
	}
}

// productSSH is the ssh line git runs through a shell to read a product: its deploy key only, the host key held to the file known.
func productSSH(keyFile, known string) string {
	return "ssh -i " + remote.Quote(filepath.ToSlash(keyFile)) + " -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o " +
		remote.Quote(sshopt.KnownHosts(filepath.ToSlash(known)))
}

// readProduct fetches the tip of a product's branch or tag with its deploy key into a bare repository of its own, and
// takes the files from git's objects: nothing of the product is checked out here, so none of its symlinks reaches a file
// of this computer's, and nothing of it runs.
func readProduct(ctx context.Context, q start.ProductQuery) (start.ProductSource, error) {
	var none start.ProductSource
	ctx, cancel := context.WithTimeout(ctx, productReadLimit)
	defer cancel()
	dir, err := os.MkdirTemp("", "ci-box-product-")
	if err != nil {
		return none, err
	}
	defer os.RemoveAll(dir)
	known := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(known, []byte(q.HostKey+"\n"), 0o600); err != nil {
		return none, err
	}
	ssh := productSSH(q.KeyFile, known)
	git := func(args ...string) ([]byte, error) {
		cmd := starter.Context(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_SSH_COMMAND="+ssh, "GIT_TERMINAL_PROMPT=0")
		var said bytes.Buffer
		cmd.Stderr = &said
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.Join(strings.Fields(said.String()), " "))
		}
		return out, nil
	}
	if _, err := git("init", "-q", "--bare", "."); err != nil {
		return none, err
	}
	source := start.ProductSource{Ref: q.Ref}
	if source.Ref == "" {
		out, err := git("ls-remote", "--symref", q.URL, "HEAD")
		if err != nil {
			return none, err
		}
		if source.Ref = headBranch(string(out)); source.Ref == "" {
			return none, errors.New("the repository reports no default branch")
		}
	}
	if _, err := git("fetch", "-q", "--depth", "1", "--no-tags", q.URL, source.Ref); err != nil {
		return none, err
	}
	for _, f := range []struct {
		path string
		into *string
	}{{"factory.toml", &source.FactoryToml}, {q.Settings, &source.Settings}} {
		out, err := git("show", "FETCH_HEAD:"+f.path)
		if err != nil {
			return none, fmt.Errorf("%s at %s: %w", f.path, source.Ref, err)
		}
		*f.into = cibox.LF(string(out))
	}
	if q.Tree {
		if source.Tree, err = git("archive", "--format=tar", "FETCH_HEAD"); err != nil {
			return none, err
		}
	}
	return source, nil
}

// headBranch is the branch `git ls-remote --symref` says HEAD is, "" when it names none.
func headBranch(lsRemote string) string {
	for _, l := range strings.Split(lsRemote, "\n") {
		if rest, ok := strings.CutPrefix(l, "ref: refs/heads/"); ok {
			if name, _, ok := strings.Cut(rest, "\t"); ok {
				return name
			}
		}
	}
	return ""
}

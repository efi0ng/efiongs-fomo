package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

// upstream is what the default branch of the repository around dir has on GitHub, asked now: how far the checkout is
// behind it, and its list of computers beside the box file. Whatever branch is checked out here, and whatever it follows,
// is not asked.
func upstream(dir string) func(context.Context) (files.Upstream, error) {
	return func(ctx context.Context) (files.Upstream, error) {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		git := func(args ...string) (string, error) {
			cmd := starter.Context(ctx, "git", args...)
			cmd.Dir = dir
			out, err := cmd.Output()
			return string(out), err
		}
		var up files.Upstream
		// HEAD on the remote is its default branch.
		if _, err := git("fetch", "--quiet", "origin", "HEAD"); err != nil {
			return up, errors.New("git fetch from origin failed there")
		}
		count, err := git("rev-list", "--count", "HEAD..FETCH_HEAD")
		if err == nil {
			up.Behind, err = strconv.Atoi(strings.TrimSpace(count))
		}
		if err != nil {
			return up, errors.New("git could not compare the checkout with it")
		}
		found, err := git("ls-tree", "--name-only", "FETCH_HEAD", "--", computers.FileName)
		if err != nil {
			return up, errors.New("git could not read the default branch")
		}
		if strings.TrimSpace(found) == "" {
			return up, nil
		}
		if up.List, err = git("show", "FETCH_HEAD:./"+computers.FileName); err != nil {
			return up, errors.New("git could not read the list on the default branch")
		}
		up.Listed = true
		return up, nil
	}
}

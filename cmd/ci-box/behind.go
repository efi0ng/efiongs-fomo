package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
)

// behindUpstream is how many commits the checkout at dir is behind its branch on GitHub, asked of GitHub now.
func behindUpstream(dir string) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		git := func(args ...string) (string, error) {
			cmd := starter.Context(ctx, "git", args...)
			cmd.Dir = dir
			out, err := cmd.Output()
			return strings.TrimSpace(string(out)), err
		}
		if _, err := git("fetch", "--quiet"); err != nil {
			return 0, errors.New("git fetch failed there")
		}
		count, err := git("rev-list", "--count", "HEAD..@{upstream}")
		if err != nil {
			return 0, errors.New("its branch follows none")
		}
		return strconv.Atoi(count)
	}
}

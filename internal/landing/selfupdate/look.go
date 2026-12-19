package selfupdate

import (
	"context"
	"slices"
	"strings"
)

// findMove looks for the first project release worth moving to: a tag of the project's line that is newer than the one
// its copy is at, has not failed, and contains the commit the copy is at.
func (u *Updater) findMove(ctx context.Context) *move {
	for _, p := range u.Projects {
		if p.Line == nil {
			continue
		}
		if mv := u.look(ctx, p); mv != nil {
			return mv
		}
	}
	return nil
}

func (u *Updater) look(ctx context.Context, p Project) *move {
	glob := p.Line.Prefix + "*"
	code, text := u.git(ctx, p.Checkout, "ls-remote", "--tags", "origin", glob)
	if code != 0 {
		u.say("could not read the release tags of %s: %s", p.Repo, why(text))
		return nil
	}
	current := u.currentTag(ctx, p)
	failed := u.failedTags()
	rec := u.readRecord()
	if rec.PackageFailure != nil && rec.PackageFailure.Package == placedPackage(p.Checkout) {
		for _, tag := range rec.PackageFailure.Tags {
			failed[tag] = true // it failed under the package the copy holds: not tried until another package is placed
		}
	}
	var candidates []string
	for _, tag := range annotated(text) {
		if p.Line.Pattern().MatchString(tag) && !failed[tag] && !u.skipped[p.Repo+" "+tag] && (current == "" || p.Line.Newer(tag, current)) {
			candidates = append(candidates, tag)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	slices.SortFunc(candidates, func(a, b string) int {
		switch {
		case p.Line.Newer(a, b):
			return -1
		case p.Line.Newer(b, a):
			return 1
		}
		return 0
	})
	if code, text := u.git(ctx, p.Checkout, "fetch", "-q", "--no-tags", "origin", "+refs/tags/"+glob+":refs/tags/"+glob); code != 0 {
		u.say("could not fetch the release tags of %s: %s", p.Repo, why(text))
		return nil
	}
	for _, tag := range candidates {
		if code, _ := u.git(ctx, p.Checkout, "merge-base", "--is-ancestor", "HEAD", tag); code == 0 {
			return &move{project: p, tag: tag, old: u.head(ctx, p), oldTag: current}
		}
		if u.skipped == nil {
			u.skipped = map[string]bool{}
		}
		u.skipped[p.Repo+" "+tag] = true // it does not contain the running commit, now or later
	}
	return nil
}

// annotated is the tags of `git ls-remote --tags` that are annotated (they have a peeled ^{} line).
func annotated(listing string) []string {
	var out []string
	for _, line := range strings.Split(listing, "\n") {
		_, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if name, peeled := strings.CutSuffix(ref, "^{}"); peeled {
			out = append(out, strings.TrimPrefix(name, "refs/tags/"))
		}
	}
	return out
}

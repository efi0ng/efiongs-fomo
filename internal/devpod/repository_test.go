package devpod_test

import (
	"context"
	"strings"
	"testing"
)

// Claims: `up` names the first clone's repository on both set-up routes (clone_from, else the caller's origin; none when
// neither says), and a grant that does not name it gives one line while the pod comes up.
func TestUpNamesTheFirstClonesRepositoryAndSaysWhenThePodHasTheDefaultImage(t *testing.T) {
	for name, c := range map[string]struct {
		hooked                   bool
		origin, granted, request string
		lines                    int
	}{
		"hook route, no image":   {hooked: true, request: "acme/first", lines: 1},
		"hook route, its image":  {hooked: true, granted: "acme/first", request: "acme/first"},
		"own set-up, the origin": {origin: "Acme/Project", granted: "acme/project", request: "Acme/Project"},
		"own set-up, older pool": {origin: "acme/project", request: "acme/project", lines: 1},
		"own set-up, no address": {},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := hookRig(t)
			if !c.hooked {
				r.cfg.Commands.Setup, r.cfg.Repos, r.cfg.CloneFrom = "setup-cmd", []string{"/home/agent/project"}, nil
				d.PodSetup.Origin = func(_ context.Context, repo string) string {
					if repo != "project" {
						t.Errorf("the origin was asked for %q", repo)
					}
					return c.origin
				}
			}
			r.pool.grant.Repository = c.granted
			up, err := bringHooked(r, d)
			if err != nil || r.pool.requests[0].Repository != c.request {
				t.Fatalf("err %v, asked for %q, want %q", err, r.pool.requests[0].Repository, c.request)
			}
			if got := strings.Count(strings.Join(up.Warnings, "\n"), "the pod has the pool's default image"); got != c.lines {
				t.Errorf("%d lines, want %d: %q", got, c.lines, up.Warnings)
			}
		})
	}
}

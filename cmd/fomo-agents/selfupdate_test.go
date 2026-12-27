package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

type noJobs struct{}

func (noJobs) Running(context.Context) ([]daemon.Job, error) { return nil, nil }

// A box's self-update runs this install in the folder that holds the release: a central Droplet's and a product box's
// is no git repository, a project's own copy is one. Both take the newer release.
func TestTheSelfUpdateInstallsInAFolderThatIsNoRepositoryAndInAProjectsCopy(t *testing.T) {
	for _, repository := range []bool{false, true} {
		name := "a release folder that is no repository"
		if repository {
			name = "a project's copy"
		}
		t.Run(name, func(t *testing.T) {
			s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n",
				agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)}, agentpkgtest.Commit{Tag: "v1.1.0", Files: release(nil)})
			if repository {
				gitProject(t, s)
			}
			// install runs the tool as the launcher does, in dir with the arguments given; the test's own flag goes before a folder.
			install := func(dir string, args ...string) (int, string) {
				e := s.e
				e.cwd = dir
				var out bytes.Buffer
				code := run(append([]string{args[0], "--repo", s.repo}, args[1:]...), &out, &out, e)
				return code, out.String()
			}
			if code, out := install(s.project, "install", s.project); code != 0 || s.placedTag(t) != "v1.0.0" {
				t.Fatalf("the first install: exit %d\n%s", code, out)
			}
			if err := os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \"^1.0.0\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			var said []string
			setUps := 0
			up := &selfupdate.Updater{Dir: t.TempDir(), Setup: []string{"set-up"}, Jobs: noJobs{}, Git: landing.ExecGit, Now: time.Now, Limits: selfupdate.DefaultLimits,
				Newest:     func(context.Context) (string, error) { return "v1.1.0", nil },
				RunningNow: func() []string { return nil },
				Say:        func(line string) { said = append(said, line) },
				Exec: func(_ context.Context, dir string, argv ...string) (int, string) {
					if argv[0] == "set-up" {
						setUps++
						return 0, ""
					}
					return install(dir, argv[2:]...)
				}}
			if repository {
				up.Projects = []selfupdate.Project{{Repo: "acme/p", Checkout: s.project, Target: "main"}}
			} else {
				up.Release = s.project
			}
			if err := up.Begin(t.Context()); err != nil {
				t.Fatal(err)
			}
			if swapped, err := up.Update(t.Context(), false); err != nil || !swapped || setUps != 1 || s.placedTag(t) != "v1.1.0" {
				t.Fatalf("updated %v, %v; %d set-ups; the folder holds %s\n%s", swapped, err, setUps, s.placedTag(t), strings.Join(said, "\n"))
			}
		})
	}
}

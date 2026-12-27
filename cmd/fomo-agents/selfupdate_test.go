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
	tools "github.com/efi0ng/efiongs-fomo/internal/manifest"
)

type noJobs struct{}

func (noJobs) Running(context.Context) ([]daemon.Job, error) { return nil, nil }

// pinned is a package release whose tools pin names the suite and no tool: the install places it with no launcher.
func pinned(suite string) map[string]string {
	return release(map[string]string{
		"package.json":                                        strings.Replace(manifest, "s-map", "efiongs-fomo-map", 1),
		"skills/s-map/SKILL.md":                               "",
		"skills/s-map/scripts/tools.py":                       "",
		"skills/efiongs-fomo-map/SKILL.md":                    "map",
		"skills/efiongs-fomo-map/scripts/tools-manifest.json": `{"suite":"` + suite + `","tools":{}}`,
	})
}

// The self-update runs this install in the folder that holds the release. A product box's (no daemon program) and a
// central Droplet's (the program is replaced by the installed pin's) is no git repository; a project's own copy is one.
func TestTheSelfUpdateInstallsInAFolderThatIsNoRepositoryAndInAProjectsCopy(t *testing.T) {
	for _, c := range []struct {
		name                string
		repository, program bool
	}{{"a product box's release folder", false, false}, {"a central Droplet's release folder", false, true}, {"a project's copy", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n",
				agentpkgtest.Commit{Tag: "v1.0.0", Files: pinned("v0.1.0")}, agentpkgtest.Commit{Tag: "v1.1.0", Files: pinned("v0.2.0")})
			if c.repository {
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
			if c.program {
				up.Program = filepath.Join(up.Dir, "landing")
				up.Fill = func(_ context.Context, pin *tools.Manifest) (string, error) {
					path := filepath.Join(t.TempDir(), "landing")
					return path, os.WriteFile(path, []byte("landing of "+pin.Suite), 0o755)
				}
			}
			if c.repository {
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
			if c.program {
				if got, err := os.ReadFile(up.Program); err != nil || string(got) != "landing of v0.2.0" {
					t.Fatalf("the daemon's program is %q, %v, want the one of the installed pin", got, err)
				}
			}
		})
	}
}

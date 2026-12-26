package sources

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

// With a box file, the running landing is read from the central daemon's note of each product, in one ssh call to the
// central Droplet and with no pgrep; a computer whose machine file names no box file reads as before.
func TestWithABoxFileTheLandingIsReadFromTheCentralDaemonsNotes(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	if central, err := project.Central(); err != nil || central != nil {
		t.Fatalf("with no machine file: %+v %v", central, err)
	}
	two := strings.Replace(boxtest.CentralText, "[[review.repo]]", "[[product]]\nrepo = \"acme/other\"\nbox = \"example-other\"\ntag = \"tag:example-other\"\n"+
		"settings = \"box.toml\"\nlog_prefix = \"other\"\ndeploy_key = \".ssh/example-other-deploy\"\n\n[[review.repo]]", 1)
	boxFile := filepath.Join(dir, "central.toml")
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{boxFile: two, machine: "box_file = '" + boxFile + "'\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(path, err)
		}
	}
	central, err := project.Central()
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{Droplet: central.Name, Central: central, Secrets: secretsOf(nil), Projects: []Project{{Project: settings.Project{Name: "other", Repository: "acme/other", Landing: new(bool)}}}}
	if names := names(Sources(deps)); !slices.Contains(names, "droplet_merge") || !slices.Contains(names, "droplet_tools") {
		t.Errorf("no listed project names the central Droplet, and it is still read: %v", names)
	}

	var note bytes.Buffer // the daemon writes its note on one line
	if err := json.Compact(&note, []byte(formats.Sample(t, "landing-testing.json"))); err != nil {
		t.Fatal(err)
	}
	last := "products/acme/other/queue/landing.json 2>/dev/null; echo"
	f := &fakeBox{answers: map[string][2]string{
		"status --json": {"0", `{"Peer": {"a": {"HostName": "` + central.Name + `", "Online": true, "TailscaleIPs": ["100.64.0.5"]}}}`},
		last:            {"0", "0 \n1 " + note.String()},
	}}
	box := Box{Tailnet: f, SSH: f, Facts: *centralOf(*central, deps.Projects)}
	expected := formats.Load(t)
	merge, err := ReadDropletMerge(box, expected.NowTime(t), &MergeWatch{})
	if err != nil {
		t.Fatal(err)
	}
	if !merge.Merging || merge.PullRequest == nil || merge.Step != expected.StepWords["landing-testing.json"] || merge.Project != "other" {
		t.Errorf("merge %+v", merge)
	}
	if calls := strings.Join(f.calls, "\n"); strings.Contains(calls, "pgrep") || strings.Count(calls, "ssh root@") != 1 {
		t.Errorf("one ssh call and no pgrep: %q", f.calls)
	}
	f.answers[last] = [2]string{"0", "0 \n1"}
	if idle, err := ReadDropletMerge(box, expected.NowTime(t), &MergeWatch{}); err != nil || !idle.Up || idle.Merging || idle.Step != "" {
		t.Errorf("no note: %+v %v", idle, err)
	}
	f.answers[last] = [2]string{"0", "0 {cut\n1"}
	if cut, err := ReadDropletMerge(box, expected.NowTime(t), &MergeWatch{}); err != nil || !cut.Merging {
		t.Errorf("a note that cannot be read is never idle: %+v %v", cut, err)
	}
}

func names(all []Scheduled) []string {
	var out []string
	for _, s := range all {
		out = append(out, s.Source.Name())
	}
	return out
}

// With a box file the central pool's pods are the Factory's, so they are named and can be removed, though no listed
// project's settings name them.
func TestWithABoxFileTheCentralPoolsPodsAreTheFactorys(t *testing.T) {
	box := boxtest.Central(t)
	central := &project.Box{Name: box.Droplet.Name, Pods: project.CentralPods(box)}
	page := `{"pods": [` + strings.Join([]string{pod("p-ci", "factory-ci-4", "RUNNING", 0.5), pod("p-dev", "factory-dev-plan", "RUNNING", 0.3),
		pod("p-trial", "factory-trialci-t1-9", "RUNNING", 0.2), pod("p-mine", "something-of-my-own", "RUNNING", 0.4)}, ",") + `], "pagination": {"hasNextPage": false}}`
	h := &fakeHTTP{routes: map[string]recorded{"GET https://api.runpod.io/v2/pods?limit=100": okReply(page)}}
	deps := Deps{Central: central, HTTP: h.client(), Now: providerNow, Secrets: secretsOf(map[string]string{"RUNPOD_KEY": "k"})}
	kinds := map[string]string{}
	for _, s := range Sources(deps) {
		if s.Source.Name() == "machines_runpod" {
			got, _ := ReadSafely(s.Source).Value.(Machines)
			for _, m := range got.Machines {
				kinds[m.ID] = m.Kind
			}
		}
	}
	if want := map[string]string{"p-ci": "landing", "p-dev": "session", "p-trial": "trial landing"}; !maps.Equal(kinds, want) {
		t.Errorf("the Factory's machines are %v, want %v", kinds, want)
	}
}

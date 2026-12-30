package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
)

const boxedAuditTOML = wiringTOML + `
[[daemon.caretaker]]
name = "map"
settings = "audit.toml"
priority = "low"
`

const boxedAuditSettings = "protected = [\"q.md\"]\nbranch_prefix = \"wip/map-caretaker-\"\ncard_dir = \"docs/map\"\nprinciples_card = \"principles.md\"\n" +
	"map_prompt = \"a\"\ninvariant_prompt = \"b\"\nword_limit_command = \"c\"\n[[checks]]\nname = \"map\"\ncommand = \"d\"\n"

// Two projects of one daemon, each with its own product box: each one's audit schedule, and its loop, ask that box only.
func TestEachProjectsAuditAsksItsOwnProductBox(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": boxedAuditTOML, "audit.toml": boxedAuditSettings}, nil)
	facts, settings, err := loadProject(p.Main)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"alpha-product", "beta-product"}
	host := daemon.Host{LogStore: &daemon.LogStore{}}
	for _, name := range names {
		host.Projects = append(host.Projects, daemon.Entry{Repo: "o/" + name, Dir: t.TempDir(), Checkout: p.Main, Work: p.Main, Box: name,
			Schedule: []daemon.Schedule{{Name: "map-caretaker", Kind: "map-caretaker-" + name, Days: 1, Task: daemon.TaskAudit}}})
	}
	boxes := boxJobs(host)
	var asked []string
	for name, box := range boxes {
		box.Dial = func() (*nats.Conn, error) {
			asked = append(asked, name)
			return nil, errors.New("off")
		}
	}
	for i, e := range host.Projects {
		w := &projectWiring{e: e, host: host, review: &daemon.CardReview{}}
		w.loop = daemon.New(daemon.Project{Facts: facts, Box: remoteBox(host, e, boxes, &githubapp.Client{})}, nil, nil)
		w.sched = schedule.New(e.Schedule, ".", t.TempDir(), nil, nil)
		if _, err := w.apply(facts, settings); err != nil {
			t.Fatal(err)
		}
		asked = nil
		why := w.sched.Tasks["map-caretaker"].(*audit.Task).Blocked(context.Background(), time.Now())
		if why != daemon.BoxSilent || !slices.Equal(asked, []string{names[i]}) {
			t.Errorf("%s's audit: %q, asked %v", names[i], why, asked)
		}
		asked = nil
		if _, err := w.loop.Jobs.Running(context.Background()); err == nil || !slices.Equal(asked, []string{names[i]}) {
			t.Errorf("%s's loop, which gates the merge: %v, asked %v", names[i], err, asked)
		}
	}
}

package sources

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

// What the Droplet's daemon says about itself is read over the tailnet and this computer's own ssh (the tailnet's rules decide who may; no
// key of ours): the landing notes (boxnotes.go) and the tooling it runs (tools.json), each its own call with its own time limit. Its
// landing tests run on their products' boxes, which are not asked. Reading only: no command here writes anything on the box.
const (
	sshCallTimeout  = 60 * time.Second
	dropletSSHEvery = 60 * time.Second
)

// Box reaches the Droplet: the tailnet finds it and ssh runs one reading at a time.
type Box struct {
	Tailnet tailnet.Reader
	SSH     remote.Runner
	Facts   project.Box // its name and the places on it, from the box file
}

// Peer is the box on the tailnet.
type Peer struct{ Name, IP string }

// FindPeer is the online peer named like the box (a stale node of the same name makes Tailscale add "-1"); nil when it is not there or
// not online.
func (b Box) FindPeer() (*Peer, error) {
	status, err := b.Tailnet.Status(context.Background())
	if err != nil {
		return nil, unavailableBecause(err.Error(), "Tailscale didn't answer")
	}
	found, ok := status.Find(b.Facts.Name)
	if !ok {
		return nil, nil
	}
	return &Peer{found.Name, found.IP}, nil
}

func (b Box) ssh(ip, command string) (int, string) {
	res, err := b.SSH.Run(context.Background(), ip, command, nil, sshCallTimeout)
	if err != nil {
		return -1, err.Error()
	}
	return res.Code, strings.TrimSpace(res.Output)
}

// read is the JSON a note on the box holds, nil when there is none or it cannot be read.
func (b Box) read(ip, file string) []byte {
	code, out := b.ssh(ip, "cat "+remote.Quote(file))
	if code != 0 || !json.Valid([]byte(out)) {
		return nil
	}
	return []byte(out)
}

// DropletMerge is whether the Droplet's daemon is in a merge run. Up is false while the box is not on Tailscale.
type DropletMerge struct {
	Up          bool
	Merging     bool
	PullRequest *int // the one it is merging; nil when the box's note of it could not be read
	Step        string
	LastMerge   *ObservedMerge
	Project     string // whose pull request it is, where a central Droplet's note says; "" when not known
	Box         string // the product box the noted test is for
	Waits       bool   // the noted test runs nowhere yet: it is asked of its box again later
}

// ReadDropletMerge is one ssh call, the daemon's notes.
func ReadDropletMerge(b Box, now time.Time, watch *MergeWatch) (DropletMerge, error) {
	peer, err := b.FindPeer()
	if err != nil {
		return DropletMerge{}, err
	}
	if peer == nil {
		return DropletMerge{LastMerge: watch.last}, nil
	}
	running, record, product, known := b.noted(peer.IP)
	if !known {
		return DropletMerge{}, unavailable("the Droplet didn't answer")
	}
	m := DropletMerge{Up: true, Merging: running, Step: landingstage.StepWords(record, now), LastMerge: watch.Observe(running, record, now),
		Project: product.Project, Box: product.Box, Waits: record["retry_at"] != nil}
	if n, ok := record["pr"].(json.Number); ok {
		if v, err := n.Int64(); err == nil {
			number := int(v)
			m.PullRequest = &number
		}
	}
	return m, nil
}

// DropletMergeSource asks every 60 s.
func DropletMergeSource(b Box, now func() time.Time) Source {
	watch := &MergeWatch{}
	return Named{N: "droplet_merge", L: "Droplet merge run", Do: func() (any, error) { return ReadDropletMerge(b, now(), watch) }}
}

// DropletTools is the tooling the Droplet's daemon says it runs (its tools.json). Record is nil when the box is on Tailscale but the note
// could not be read; Up is false while the box is not on Tailscale.
type DropletTools struct {
	Up     bool
	Record *selfupdate.Record
}

// ParseToolsRecord is a tools.json text's record, nil when it is not a record.
func ParseToolsRecord(data []byte) *selfupdate.Record {
	var raw map[string]any
	var r selfupdate.Record
	if json.Unmarshal(data, &raw) != nil || raw == nil || json.Unmarshal(data, &r) != nil {
		return nil
	}
	return &r
}

// ReadDropletTools is its own question, so an unreadable note never changes what the merge state or readiness says.
func ReadDropletTools(b Box) (DropletTools, error) {
	peer, err := b.FindPeer()
	if err != nil {
		return DropletTools{}, err
	}
	if peer == nil {
		return DropletTools{}, nil
	}
	return DropletTools{Up: true, Record: ParseToolsRecord(b.read(peer.IP, b.Facts.ToolsFile))}, nil
}

// DropletToolsSource asks every 60 s.
func DropletToolsSource(b Box) Source {
	return Named{N: "droplet_tools", L: "Droplet tooling", Do: func() (any, error) { return ReadDropletTools(b) }}
}

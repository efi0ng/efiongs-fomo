// Package tailnet is who is on this computer's tailnet: the local `tailscale status`, and the one peer that is the box.
// The tailnet says who is at an address, so the box's ssh needs no key of ours and remembers no host key.
package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// StatusLimit is how long the local client has: it answers from its own service in well under a second.
const StatusLimit = 30 * time.Second

// Peer is one machine on the tailnet.
type Peer struct {
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	Online       bool     `json:"Online"`
	TailscaleIPs []string `json:"TailscaleIPs"`
}

// Status is `tailscale status --json`, as far as the box's commands read it.
type Status struct {
	Peer map[string]Peer `json:"Peer"`
}

// Reader reads the tailnet's status.
type Reader interface {
	Status(ctx context.Context) (Status, error)
}

// Box is the machine the box's commands act on.
type Box struct {
	Name string // its host name
	DNS  string // its whole tailnet name
	IP   string
}

func hostPattern(name string) *regexp.Regexp {
	// A stale node of the same name makes Tailscale add "-1" to the new one's.
	return regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `(-[0-9]+)?$`)
}

// Shadows is whether a machine named other is also found as name, so the two could not be told apart.
func Shadows(name, other string) bool { return hostPattern(name).MatchString(other) }

// Is is whether host is this peer: one of its addresses, or its whole tailnet name.
func (p Peer) Is(host string) bool {
	return slices.Contains(p.TailscaleIPs, host) || strings.EqualFold(strings.TrimRight(p.DNSName, "."), strings.TrimRight(host, "."))
}

// Same is whether host, an address or a tailnet name, is the machine at the address ip.
func (s Status) Same(host, ip string) bool {
	if host == ip {
		return true
	}
	for _, p := range s.Peer {
		if p.Is(ip) && p.Is(host) {
			return true
		}
	}
	return false
}

// Holder is the peer that holds the machine name name on the tailnet, online or not: a new machine of that name is then
// given "<name>-1", and its own name reaches the old one.
func (s Status) Holder(name string) (Peer, bool) {
	for _, p := range s.Peer {
		held, _, _ := strings.Cut(p.DNSName, ".")
		if held == "" {
			held = p.HostName
		}
		if strings.EqualFold(held, name) {
			return p, true
		}
	}
	return Peer{}, false
}

// Find is the box in the status: an online peer named like the box that has an address. Another machine's name, and an
// offline twin of the box, are never it. Two online matches are no one box (the exact name may be the stale twin of the
// "-1" one): ok is false, and the caller names the peers with Named.
func (s Status) Find(name string) (box Box, ok bool) {
	host := hostPattern(name)
	var found []Peer
	for _, p := range s.Peer {
		if host.MatchString(p.HostName) && p.Online && len(p.TailscaleIPs) > 0 {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return Box{}, false
	}
	p := found[0]
	return Box{Name: p.HostName, DNS: strings.TrimRight(p.DNSName, "."), IP: p.TailscaleIPs[0]}, true
}

// Online are the host names of the online peers named like the box: where Find gives none, some of these may still be it.
func (s Status) Online(name string) []string {
	host := hostPattern(name)
	var found []string
	for _, p := range s.Peer {
		if host.MatchString(p.HostName) && p.Online {
			found = append(found, p.HostName)
		}
	}
	slices.Sort(found)
	return found
}

// Named are the host names of every peer named like the box, online or not: the proof that it is gone is that there are none.
func (s Status) Named(name string) []string {
	host := hostPattern(name)
	var found []string
	for _, p := range s.Peer {
		if host.MatchString(p.HostName) {
			found = append(found, p.HostName)
		}
	}
	return found
}

// Local runs this computer's own `tailscale`.
type Local struct {
	// Program is the tailscale program; empty finds it (Find).
	Program string
}

// Status asks the local client.
func (l Local) Status(ctx context.Context) (Status, error) {
	program := l.Program
	if program == "" {
		var err error
		if program, err = Find(os.Getenv, execLookPath, fileExists); err != nil {
			return Status{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, StatusLimit)
	defer cancel()
	out, err := command.Context(ctx, program, "status", "--json").Output()
	if err != nil {
		return Status{}, errors.New("tailscale status did not answer")
	}
	var s Status
	if err := json.Unmarshal(out, &s); err != nil {
		return Status{}, errors.New("tailscale status is not readable")
	}
	return s, nil
}

func execLookPath(name string) (string, error) { return exec.LookPath(name) }

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Find is where this computer's `tailscale` is: on the path, else where each system's installer puts it (the Mac app's
// program is not on the path).
func Find(getenv func(string) string, lookPath func(string) (string, error), exists func(string) bool) (string, error) {
	if p, err := lookPath("tailscale"); err == nil {
		return p, nil
	}
	var places []string
	if programs := getenv("ProgramFiles"); programs != "" {
		places = append(places, filepath.Join(programs, "Tailscale", "tailscale.exe"))
	}
	places = append(places, "/Applications/Tailscale.app/Contents/MacOS/Tailscale")
	for _, p := range places {
		if exists(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("tailscale is not on the path or where its installers put it")
}

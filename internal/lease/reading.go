package lease

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Reading is the part of `pod-check reading` the busy-host rule uses (the host's free CPUs, and how much slower CPU work
// runs on the workers at once than on one) and reports: the host's CPUs, its load and the workers.
type Reading struct {
	HostCPUs int     `json:"host_cpus"`
	Load     float64 `json:"load"`
	Free     float64 `json:"free"`
	Workers  int     `json:"workers"`
	Slowdown float64 `json:"slowdown"`
}

// String is the whole reading, as a refusal reports it.
func (rd Reading) String() string {
	return fmt.Sprintf("%d host CPUs, load %.2f, %.1f free CPUs, %d workers, slowdown %.2f", rd.HostCPUs, rd.Load, rd.Free, rd.Workers, rd.Slowdown)
}

// Reader reads how busy a pod's host is. An error means the pod could not be read (yet), which is not a busy host.
type Reader func(ctx context.Context, access pool.PodAccess) (Reading, error)

// SSHReader runs command on the pod over SSH (it prints a reading as `pod-check reading` does), logging in with key.
func SSHReader(key []byte, command string, timeout time.Duration) (Reader, error) {
	client, err := podssh.NewClient(key)
	if err != nil {
		return nil, err
	}
	client.Timeout = timeout
	return func(ctx context.Context, a pool.PodAccess) (Reading, error) {
		out, err := client.Run(ctx, podssh.Target{Address: a.Address, Port: a.Port, User: a.User}, a.HostKey, command, nil)
		if err != nil {
			return Reading{}, err
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		var rd Reading
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &rd); err != nil {
			return Reading{}, fmt.Errorf("the pod's reading is not JSON: %w", err)
		}
		return rd, nil
	}, nil
}

// busy is why a reading shows a host too busy to land on, with the whole reading, or "".
func busy(rd Reading, s Settings) string {
	var why string
	switch {
	case rd.Free < s.MinFreeCPUs:
		why = fmt.Sprintf("the host has %.1f free CPUs, under %.1f", rd.Free, s.MinFreeCPUs)
	case rd.Slowdown > s.MaxSlowdown:
		why = fmt.Sprintf("the host slows CPU work %.2f times, over %.2f", rd.Slowdown, s.MaxSlowdown)
	default:
		return ""
	}
	return why + " (" + rd.String() + ")"
}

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

// Reading is the part of `pod-check reading` the busy-host rule uses: the host's free CPUs, and how much slower CPU work
// runs on every usable CPU at once than on one.
type Reading struct {
	Free     float64 `json:"free"`
	Slowdown float64 `json:"slowdown"`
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

// busy is why a reading shows a host too busy to land on, or "".
func busy(rd Reading, s Settings) string {
	switch {
	case rd.Free < s.MinFreeCPUs:
		return fmt.Sprintf("the host has %.1f free CPUs, under %.1f", rd.Free, s.MinFreeCPUs)
	case rd.Slowdown > s.MaxSlowdown:
		return fmt.Sprintf("the host slows CPU work %.2f times, over %.2f", rd.Slowdown, s.MaxSlowdown)
	}
	return ""
}

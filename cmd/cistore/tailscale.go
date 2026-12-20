package main

import (
	"context"
	"time"
)

// authKeyMaker makes one Tailscale auth key for one job (internal/tsauth).
type authKeyMaker interface {
	NewKey(ctx context.Context, tag, description string, life time.Duration) (string, error)
}

// Package live is the real side of `ci-box`'s outside calls that are not a program of their own: this computer's pool
// login, the log store's records through the pinned `cistore`, and the broker's port. Each is behind an interface in
// the package that uses it, so its tests build their inputs.
package live

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

const (
	listLimit = 30 * time.Second
	dialLimit = 3 * time.Second
)

// TCP says whether something answers on ip:port within a few seconds.
func TCP(ctx context.Context, ip string, port int) bool {
	dialer := net.Dialer{Timeout: dialLimit}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// PoolLogin is this computer's login to a box's pool: its settings file in the credentials folder, which names the
// broker and the login to it.
type PoolLogin struct {
	Folder string
	File   string
}

// Login is the tailnet address of the box the settings belong to; ok is false when there is no settings file here. A
// file that does not say a box has the address "".
func (p PoolLogin) Login() (host string, ok bool) {
	if _, err := os.Stat(filepath.Join(p.Folder, p.File)); err != nil {
		return "", false
	}
	cfg, err := pool.LoadConfig(filepath.Join(p.Folder, p.File))
	if err != nil {
		return "", true
	}
	_, after, _ := strings.Cut(cfg.Broker.URL, "//")
	host, _, _ = net.SplitHostPort(after)
	return host, true
}

// List asks the pool for its pods.
func (p PoolLogin) List(ctx context.Context) (pool.ListReply, error) {
	cfg, err := pool.LoadConfig(filepath.Join(p.Folder, p.File))
	if err != nil {
		return pool.ListReply{}, fmt.Errorf("the pool settings cannot be read")
	}
	conn, err := client.ConnectConfig(cfg, "", "ci-box")
	if err != nil {
		return pool.ListReply{}, fmt.Errorf("the broker did not answer")
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	reply, err := client.NATS{Conn: conn}.List(ctx, pool.ListIn{V: pool.ProtocolVersion})
	if err != nil {
		return pool.ListReply{}, err
	}
	if reply.Error != "" {
		return pool.ListReply{}, fmt.Errorf("the pool refused the listing")
	}
	return reply, nil
}

// Syncer brings a folder of the log store down: landing.Cistore is one.
type Syncer interface {
	Sync(ctx context.Context, prefix, folder, only string) error
}

// Sweeps reads a schedule's records from the log store into a cache folder of this computer's.
type Sweeps struct {
	Store Syncer
	Cache string
}

// Records are the schedule's newest records, newest first. The cache is brought up to date first, and a store that
// cannot be read is an error: an old copy must not say a schedule has not run.
func (s Sweeps) Records(ctx context.Context, name string) ([]schedule.Record, error) {
	folder := filepath.Join(s.Cache, "sweeps", name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	if err := s.Store.Sync(ctx, "sweeps/"+name, folder, "*.json"); err != nil {
		return nil, err
	}
	return schedule.ReadRecords(s.Cache, name, 30), nil
}

// Program is where a pinned program of the Factory's suite is on this computer: fetched into the cache and checked
// against the project's pin on every use, for this computer's platform.
func Program(root, tool string) (string, error) {
	cache, err := launcher.CacheRoot(os.Getenv, runtime.GOOS, os.UserHomeDir)
	if err != nil {
		return "", err
	}
	pin, err := launcher.LoadPin(filepath.Join(root, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return "", err
	}
	key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", fmt.Errorf("the suite is not built for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return launcher.Default().Ensure(pin, tool, cache, key)
}

// LogStore is the log store as this computer reads it: the pinned cistore with the project's key names and the computer's secrets files.
func LogStore(box *cibox.Box, c *cibox.Computer) (landing.Cistore, error) {
	program, err := Program(box.Root, "cistore")
	if err != nil {
		return landing.Cistore{}, err
	}
	return landing.Cistore{Program: program, Config: box.CistoreConfigPath(), Secrets: c.SecretsFiles(), Run: landing.ExecRunner}, nil
}

// LazyStore is a Syncer that is built when first used, so a command that never reads the log store never fetches its program.
type LazyStore struct {
	Build func() (Syncer, error)
}

// Sync builds the store and syncs through it.
func (l LazyStore) Sync(ctx context.Context, prefix, folder, only string) error {
	s, err := l.Build()
	if err != nil {
		return err
	}
	return s.Sync(ctx, prefix, folder, only)
}

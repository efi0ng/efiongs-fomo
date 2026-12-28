// Package live is the real side of `ci-box`'s outside calls that are not a program of their own: this computer's pool
// login, the log store's records through the pinned `cistore`, and the broker's port. Each is behind an interface in
// the package that uses it, so its tests build their inputs.
package live

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

const (
	listLimit  = 30 * time.Second
	dialLimit  = 3 * time.Second
	sweepLimit = 3 * time.Minute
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
	// Sweep's needs, unused by a status: the computer's value by name, the pinned pod-pool program and how it is run (Exec runs it when nil).
	Values  func(name string) string
	Program func() (string, error)
	Exec    Exec
}

// Exec runs a program with extra environment entries; the exit code is -1 when it could not be started.
type Exec func(ctx context.Context, program string, args, env []string) (output string, code int)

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

// Records are the schedule's newest records below a project's place in the log store, newest first. The cache is brought
// up to date first, and a store that cannot be read is an error: an old copy must not say a schedule has not run.
func (s Sweeps) Records(ctx context.Context, place, name string) ([]schedule.Record, error) {
	cache := filepath.Join(s.Cache, filepath.FromSlash(place))
	folder := filepath.Join(cache, "sweeps", name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	if err := s.Store.Sync(ctx, path.Join(place, "sweeps", name), folder, "*.json"); err != nil {
		return nil, err
	}
	return schedule.ReadRecords(cache, name, 30), nil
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

// LogStore is the log store as this computer reads it: the pinned cistore with config, its settings file, and the
// computer's secrets files. cistore also reads the .env of its current folder, so it runs in the box's.
func LogStore(box *cibox.Box, c *cibox.Computer, config string) (landing.Cistore, error) {
	program, err := Program(box.Root, "cistore")
	if err != nil {
		return landing.Cistore{}, err
	}
	run := func(ctx context.Context, call landing.Command) landing.Result {
		call.Dir = box.Root
		return landing.ExecRunner(ctx, call)
	}
	return landing.Cistore{Program: program, Config: config, Secrets: c.SecretsFiles(), Run: run}, nil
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

// Prefixes are the pod and landing prefixes of the saved settings.
func (p PoolLogin) Prefixes() (pod, landing string, err error) {
	cfg, err := pool.LoadConfig(filepath.Join(p.Folder, p.File))
	if err != nil {
		return "", "", fmt.Errorf("the pool settings cannot be read")
	}
	if cfg.Landing != nil {
		landing = cfg.Landing.NamePrefix
	}
	return cfg.Prefix, landing, nil
}

// Sweep removes every pod with the saved settings' pool prefix and the given landing prefix through the providers, by the pinned pod-pool program: the
// providers' keys go in its environment, never its command line. The caller has checked that the saved prefixes are the box's own. A saved file whose landing
// prefix is not the given one (an older file has none) is swept through a temporary copy that names it, with reserve in the table it adds; the saved file is never changed.
func (p PoolLogin) Sweep(ctx context.Context, landing string, reserve int) ([]string, error) {
	file := filepath.Join(p.Folder, p.File)
	cfg, err := pool.LoadConfig(file)
	if err != nil || cfg.Rental == nil {
		return nil, fmt.Errorf("the pool settings cannot be read")
	}
	if cfg.Landing == nil || cfg.Landing.NamePrefix != landing {
		if file, err = p.withLandingCopy(file, landing, reserve); err != nil {
			return nil, err
		}
		defer os.RemoveAll(filepath.Dir(file))
	}
	var env []string
	for _, e := range cfg.Rental.Providers {
		if v := p.Values(e.KeyEnv); v != "" {
			env = append(env, e.KeyEnv+"="+v)
		}
	}
	program, err := p.Program()
	if err != nil {
		return nil, fmt.Errorf("the pod-pool program could not be had: %w", err)
	}
	run := p.Exec
	if run == nil {
		run = execProgram
	}
	ctx, cancel := context.WithTimeout(ctx, sweepLimit)
	defer cancel()
	output, code := run(ctx, program, []string{"sweep", "--config", file}, env)
	var removed []string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "removed ") {
			removed = append(removed, strings.TrimPrefix(line, "removed "))
		}
	}
	switch {
	case code < 0:
		return removed, fmt.Errorf("the pod-pool program could not be run")
	case code != 0:
		return removed, fmt.Errorf("exit %d", code)
	}
	return removed, nil
}

// withLandingCopy writes the saved settings with their landing prefix set to a private temporary folder and returns the copy's path; its content is never shown.
func (p PoolLogin) withLandingCopy(file, landing string, reserve int) (string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("the pool settings cannot be read")
	}
	changed, err := poolfile.WithLandingPrefix(string(text), landing, reserve)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "ci-box-sweep-")
	if err != nil {
		return "", fmt.Errorf("a temporary folder for the sweep's settings could not be made")
	}
	copyPath := filepath.Join(dir, p.File)
	if err := privatefile.Write(copyPath, []byte(changed)); err != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("the sweep's settings could not be written")
	}
	if _, err := pool.LoadConfig(copyPath); err != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("the pool settings with the box's landing prefix are not usable")
	}
	return copyPath, nil
}

func execProgram(ctx context.Context, program string, args, env []string) (string, int) {
	cmd := command.Context(ctx, program, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &exit):
		return string(out), max(exit.ExitCode(), 1)
	}
	return "", -1
}

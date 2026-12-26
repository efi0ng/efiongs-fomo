package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/live"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

func startCommand(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("start", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	region := flags.String("region", "", "a DigitalOcean region (default: the one with the lowest round trip from here)")
	size := flags.String("size", "", "the Droplet's size (default: the project's)")
	ref := flags.String("ref", "", "a branch or tag to clone onto the box instead of the target's tip (a trial: the tree of it is sent)")
	target := flags.String("target", "", "the branch its daemon lands on (default: the default branch origin reports)")
	name := flags.String("name", "", "a trial box's own name: a pool and no landing daemon; never the live box")
	program := flags.String("program", "", "a trial box's own set-up program, built for linux-amd64 (a trial only)")
	product := flags.String("product", "", "start the box of this product of the box file (its box or repository)")
	central := flags.String("central", "", "a trial product box's trial central Droplet")
	serve := flags.Bool("serve", false, "a box file's trial that serves: given the live box's keys, it lands and reviews as the live one does")
	source := sourceFlags(flags)
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("start takes only --region, --size, --ref, --target, --name, --program, --serve, --product, --central, --box and --config")
	}
	box, err := source.open()
	if err != nil {
		return err
	}
	if *name == "" && *product == "" {
		*name = box.Droplet.Name
	}
	if *program != "" && *name == box.Droplet.Name && *product == "" {
		return usageError("--program is only for a trial box: give --name")
	}
	home, _ := os.UserHomeDir()
	where := cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}
	computer, err := box.Computer(where)
	if err != nil {
		return err
	}
	key, err := computer.Require(cibox.DigitalOceanKey)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	folder := ""
	if *product == "" { // a product box keeps no login on this computer
		folder = box.CredentialsFor(where, *name)
	}
	deps := start.Deps{
		Box:    box,
		Values: computer,
		Cloud:  &cloud.DigitalOcean{Key: key},
		Tailscale: &tsauth.API{HTTP: &http.Client{Timeout: time.Minute}, Creds: func() (string, string, error) {
			id, err := computer.Require(cibox.TailscaleClientID)
			if err != nil {
				return "", "", err
			}
			secret, err := computer.Require(cibox.TailscaleClientKey)
			return id, secret, err
		}},
		Tailnet:       tailnet.Local{},
		SSH:           remote.SSH{},
		Pool:          func(folder string) status.Pool { return live.PoolLogin{Folder: folder, File: cibox.PoolConfigName} },
		LiveFolder:    box.Credentials(where),
		Folder:        folder,
		Home:          home,
		Product:       readProduct,
		Archive:       func(ctx context.Context, ref string) ([]byte, error) { return gitArchive(ctx, box.Root, ref) },
		DefaultBranch: func(ctx context.Context) (string, string, error) { return defaultBranch(ctx, box.Root) },
		AppLogin: func(ctx context.Context, id, keyFile string) (string, error) {
			return (&githubapp.Client{ClientID: id, KeyFile: keyFile}).BotLogin(ctx)
		},
		Preflight: func(context.Context) error { return preflight(box.Root) },
		Launcher:  func() (string, string, error) { return pinnedLauncher(box.Root) },
		DevPodSettings: func(context.Context, string) (string, error) {
			computer, err := devPodComputer(box)
			if err != nil {
				return "", err
			}
			return computer.Write("")
		},
		RoundTrip: roundTrip,
		TCP:       live.TCP,
		Sleep:     sleep,
		Now:       time.Now,
		Out:       out,
	}
	err = start.Run(ctx, deps, start.Options{Region: *region, Size: *size, Ref: *ref, Target: *target, Name: *name, ProgramFile: *program, Product: *product, Central: *central, Serve: *serve})
	if errors.Is(err, start.ErrRefused) {
		return errReported
	}
	return err
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// gitArchive is the tar of ref's tree in the project, the code of a trial box.
func gitArchive(ctx context.Context, root, ref string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return starter.Context(ctx, "git", "-C", root, "archive", "--format=tar", ref).Output()
}

// defaultBranch is the branch the origin of the checkout at root reports as its HEAD, asked through that origin with the login the checkout already
// uses (never the settings' address, which this computer may have no key for), and origin's address; an unreadable or detached answer is an error,
// never a guess.
func defaultBranch(ctx context.Context, root string) (branch, address string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	url, err := starter.Context(ctx, "git", "-C", root, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", "the checkout's origin", fmt.Errorf("git remote get-url origin: %w", err)
	}
	address = strings.TrimSpace(string(url))
	out, err := starter.Context(ctx, "git", "-C", root, "ls-remote", "--symref", "origin", "HEAD").Output()
	if err != nil {
		return "", address, fmt.Errorf("git ls-remote: %w", err)
	}
	if name := headBranch(string(out)); name != "" {
		return name, address, nil
	}
	return "", address, errors.New("origin reports no default branch")
}

// headBranch is the branch `git ls-remote --symref` says HEAD is, "" when it names none.
func headBranch(lsRemote string) string {
	for _, l := range strings.Split(lsRemote, "\n") {
		if rest, ok := strings.CutPrefix(l, "ref: refs/heads/"); ok {
			if name, _, ok := strings.Cut(rest, "\t"); ok {
				return name
			}
		}
	}
	return ""
}

// preflight proves the programs the box will fetch can be had, before anything is created: the pinned pool program for the box's platform, and the
// pinned nats-server archive.
func preflight(root string) error {
	pin, err := launcher.LoadPin(filepath.Join(root, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return err
	}
	cache, err := launcher.CacheRoot(os.Getenv, runtime.GOOS, os.UserHomeDir)
	if err != nil {
		return err
	}
	source := launcher.Default()
	if _, err := source.Ensure(pin, "pod-pool", cache, setup.PlatformKey); err != nil {
		return err
	}
	archive, err := source.Fetch(setup.DefaultNats.URL)
	if err != nil {
		return fmt.Errorf("the nats-server download failed")
	}
	_, err = setup.DefaultNats.Program(archive)
	return err
}

// pinnedLauncher is where the pin's `fomo` for the box is published, and its sha256.
func pinnedLauncher(root string) (url, sha256 string, err error) {
	pin, err := launcher.LoadPin(filepath.Join(root, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return "", "", err
	}
	file, err := launcher.File(pin, "fomo", setup.PlatformKey)
	if err != nil {
		return "", "", err
	}
	return launcher.Default().AssetURL(pin.Suite, file.Name), file.SHA256, nil
}

// roundTrip is the median time of three connections to host:443, ok false when one cannot be made.
func roundTrip(ctx context.Context, host string) (time.Duration, bool) {
	var times []time.Duration
	for range 3 {
		began := time.Now()
		dialer := net.Dialer{Timeout: 3 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
		if err != nil {
			return 0, false
		}
		conn.Close()
		times = append(times, time.Since(began))
	}
	slices.Sort(times)
	return times[1], true
}

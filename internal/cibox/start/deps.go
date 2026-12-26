// Package start is `ci-box start`: it builds a project's CI Droplet from nothing, for the live box or for a trial box,
// and takes back what it made when it fails or is interrupted. Every call outside goes through Deps, which a test fakes.
package start

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

// ErrRefused is a start that was refused before it created anything; the reason was said on the output.
var ErrRefused = errors.New("refused")

// Cloud is the part of DigitalOcean a start uses.
type Cloud interface {
	Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error)
	Droplet(ctx context.Context, id int64) (cloud.Droplet, error)
	CreateDroplet(ctx context.Context, body any) (cloud.Droplet, error)
	DeleteDroplet(ctx context.Context, id int64) error
	EnsureTag(ctx context.Context, name string) error
	Firewalls(ctx context.Context, name string) ([]cloud.Firewall, error)
	CreateFirewall(ctx context.Context, body any) (cloud.Firewall, error)
	DeleteFirewall(ctx context.Context, id string) error
	Size(ctx context.Context, slug string) (cloud.Size, error)
	Regions(ctx context.Context) ([]cloud.Region, error)
}

// Tailscale is the control API's key calls: tsauth.API.
type Tailscale interface {
	Token(ctx context.Context) (tsauth.Token, error)
	NewKeyWith(ctx context.Context, tok tsauth.Token, tag, description string, life time.Duration) (string, error)
}

// Values are this computer's secrets and settings by name; "" is not set.
type Values interface{ Get(name string) string }

// Deps is everything outside the start's own decisions.
type Deps struct {
	Box       *cibox.Box
	Values    Values
	Cloud     Cloud
	Tailscale Tailscale
	Tailnet   tailnet.Reader
	SSH       remote.Runner
	// Pool is this computer's login to a pool: the settings file in a credentials folder.
	Pool func(folder string) status.Pool
	// LiveFolder is the live box's credentials folder; Folder is the credentials folder of the box being started (the live one's, or the trial's own).
	LiveFolder, Folder string
	// Home is the user's home on this computer, below which the deploy keys a live box is given are.
	Home string
	// Product reads what a product box is made from out of the product's repository, with its deploy key.
	Product func(ctx context.Context, q ProductQuery) (ProductSource, error)
	// Archive is the tar of ref's tree in the project (a trial box's code), with no git host and no deploy key.
	Archive func(ctx context.Context, ref string) ([]byte, error)
	// DefaultBranch is the branch the project checkout's origin reports as its default (HEAD), for a start given no --target, and origin's address (said
	// even when the branch cannot be read). The Droplet still clones from Box.Droplet.Repo.
	DefaultBranch func(ctx context.Context) (branch, address string, err error)
	// AppLogin is the login the GitHub App in the computer's secrets signs in as.
	AppLogin func(ctx context.Context, clientID, keyFile string) (string, error)
	// Preflight proves the programs the box will fetch can be had before anything is created.
	Preflight func(ctx context.Context) error
	// Launcher is where this computer's pin says the box's `fomo` is, and its sha256: a central Droplet's fresh box fetches it.
	Launcher func() (url, sha256 string, err error)
	// RoundTrip is the time to open a connection to host, ok false when it cannot be reached.
	RoundTrip func(ctx context.Context, host string) (time.Duration, bool)
	// TCP says whether something answers on ip:port.
	TCP func(ctx context.Context, ip string, port int) bool
	// DevPodSettings writes the dev-pod machine file beside the pool login just made (the live box only) and says where it is; nil writes none.
	DevPodSettings func(ctx context.Context, folder string) (string, error)
	Sleep          func(ctx context.Context, d time.Duration) error
	Now            func() time.Time
	Out            io.Writer
}

// Options are the command line.
type Options struct {
	Region, Size, Ref, Target string
	// Name is the box's own name: the project's Droplet, or a trial's.
	Name string
	// ProgramFile is a locally built set-up program, for a trial box only.
	ProgramFile string
	// Product names the product (its box or repository) whose box is started; "" is the central Droplet or the one box.
	Product string
	// Central is the trial central Droplet a trial product box belongs to; a live product box's is the box file's.
	Central string
	// Serve makes a box file's trial serve: given the live box's keys, it lands and reviews as the live one does.
	Serve bool
}

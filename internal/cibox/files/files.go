// Package files is `ci-box settings set` and `ci-box secrets push`: they change the files of a running Droplet. Each write is whole or not at all, and
// every answer is one line that names keys, never values. A box that cannot be reached, a write that failed and a refusal end with one line and the files as they
// were.
package files

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// ErrRefused is a command that ended with one line on the output: nothing was changed (or, for a push, what was sent is said).
var ErrRefused = errors.New("refused")

const (
	callLimit = time.Minute
	// sshUnreached is ssh's own exit status when it could not reach the box.
	sshUnreached = 255
)

// Values are this computer's secrets and settings by name; "" is not set.
type Values interface{ Get(name string) string }

// Deps is everything outside the commands' own decisions.
type Deps struct {
	Box     *cibox.Box
	Values  Values
	Tailnet tailnet.Reader
	SSH     remote.Runner
	// Ceiling is a product box's spend setting's highest value, from its product's [landing] table; an error when none can be read.
	Ceiling func(ctx context.Context) (float64, error)
	// Home is the user's home on this computer, below which the deploy keys `box push` sends are.
	Home string
	// Serving is that the trial named was started to serve, so it is pushed what the live box is.
	Serving bool
	// AppLogin is the login the GitHub App in the computer's secrets signs in as.
	AppLogin func(ctx context.Context, clientID, keyFile string) (string, error)
	// Upstream asks GitHub what the default branch of the box file's repository has now.
	Upstream func(ctx context.Context) (Upstream, error)
	Out      io.Writer
}

// failed is a run that ends with its one line.
type failed string

func (f failed) Error() string { return string(f) }

func failf(format string, a ...any) error { return failed(fmt.Sprintf(format, a...)) }

type run struct {
	d    Deps
	name string
}

func (r *run) say(format string, a ...any) { fmt.Fprintf(r.d.Out, format+"\n", a...) }

// finish says a refusal's line and gives the command's error.
func (r *run) finish(err error) error {
	var f failed
	if errors.As(err, &f) {
		r.say("%s", f)
		return ErrRefused
	}
	return err
}

// locate is the box's address on the tailnet: the live box's or a trial's, never another name.
func (r *run) locate(ctx context.Context) (string, error) {
	if r.name != r.d.Box.Droplet.Name {
		if why := r.d.Box.Trial.Refusal(r.name); why != "" {
			return "", failed(why)
		}
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return "", failf("could not ask Tailscale about %s", r.name)
	}
	peer, ok := st.Find(r.name)
	if !ok {
		return "", failf("%s is not on the tailnet (is it up? `ci-box status`)", r.name)
	}
	return peer.IP, nil
}

// absentExit is what the read's command exits with when the file is not there.
const absentExit = 44

// read is the text of the box's file at path ("" when there is none).
func (r *run) read(ctx context.Context, ip, path string) (string, error) {
	text, _, err := r.readIfThere(ctx, ip, path)
	return text, err
}

// readIfThere is read that also says whether the file exists.
func (r *run) readIfThere(ctx context.Context, ip, path string) (string, bool, error) {
	q := remote.Quote(path)
	res, err := r.d.SSH.Run(ctx, ip, fmt.Sprintf("if [ -e %s ]; then cat %s; else exit %d; fi", q, q, absentExit), nil, callLimit)
	switch {
	case err != nil:
		return "", false, failed("could not reach the box; nothing was changed")
	case res.Code == sshUnreached:
		return "", false, failf("could not reach the box (ssh exit %d); nothing was changed", res.Code)
	case res.Code == absentExit:
		return "", false, nil
	case res.Code != 0:
		return "", false, failf("could not read %s on the box (exit %d)", path, res.Code)
	}
	return res.Output, true, nil
}

// write stores content as the box's file at path with the daemon's user as its owner, whole or not at all. before is the text the change was made from: the
// box refuses when the file is no longer that (another command wrote it meanwhile).
func (r *run) write(ctx context.Context, ip, path, owner string, content []byte, before *string) error {
	var since *privatefile.Snapshot
	if before != nil {
		s := privatefile.Snapshot(sha256.Sum256([]byte(*before)))
		since = &s
	}
	err := remote.Put(ctx, r.d.SSH, ip, path, content, owner, owner, 0o600, since)
	var f *remote.Failure
	switch {
	case err == nil:
		return nil
	case errors.Is(err, remote.ErrChanged):
		return failf("%s changed meanwhile; nothing was written, run it again", path)
	case errors.As(err, &f) && f.Code == sshUnreached:
		return failf("could not reach the box (ssh exit %d); nothing was changed", f.Code)
	case errors.As(err, &f):
		return failf("the write of %s failed (exit %d); the old file is as it was", path, f.Code)
	}
	return failed("could not reach the box; nothing was changed")
}

// SetOptions are `settings set`'s command line.
type SetOptions struct {
	Assignment string
	Once       bool
	Name       string
}

// Set sets KEY=VALUE in the box's settings file, or with Once in the file only its next landing reads.
func Set(ctx context.Context, d Deps, o SetOptions) error {
	r := &run{d: d, name: o.Name}
	return r.finish(r.set(ctx, o))
}

func (r *run) set(ctx context.Context, o SetOptions) error {
	box := r.d.Box
	key, value, ok := strings.Cut(o.Assignment, "=")
	if !ok {
		return failed("give the setting as KEY=VALUE")
	}
	if o.Once && box.Central != nil {
		return failed("--once is for a box's next test, and the central Droplet runs none: give --product; nothing was written")
	}
	if o.Once && !slices.Contains(box.Names.Once, key) {
		return failf("%s cannot be set once: the test job takes only %s for one run; nothing was written", key, strings.Join(box.Names.Once, ", "))
	}
	if err := r.refusal(ctx, key, value); err != nil {
		return err
	}
	ip, err := r.locate(ctx)
	if err != nil {
		return err
	}
	path := box.SettingsFile()
	if o.Once {
		path = box.OnceFile()
	}
	before, err := r.read(ctx, ip, path)
	if err != nil {
		return err
	}
	pairs, err := envfile.Parse(before, path)
	if err != nil {
		return failf("%v; nothing was changed", err)
	}
	text, err := envfile.Dump(envfile.With(pairs, key, value))
	if err != nil {
		return failf("%v; nothing was written", err)
	}
	if err := r.write(ctx, ip, path, box.Users.Daemon, []byte(text), &before); err != nil {
		return err
	}
	var after string
	switch {
	case o.Once:
		after = "the next landing reads it, then it is gone"
	// a schedule's period goes into the daemon's file at set-up, which the daemon's update runs
	case box.Central != nil && daemon.IsPeriodSetting(key):
		after = "the daemon uses the value after its next update"
	case box.Central != nil && box.PagesSetting(key):
		after = "the pages take it at the next set-up"
	default:
		after = r.takeSettings(ctx, ip)
	}
	r.say("%s set in %s on %s; %s", key, path, r.name, after)
	return nil
}

// dollars is a plain decimal number: no sign, no exponent.
var dollars = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)

// refusal is why key=value may not be set on the box: the key is a secret or not one the box takes, or the spend cap is not a number of dollars from
// the floor to its approved ceiling (a bad value is refused, never replaced by the default).
func (r *run) refusal(ctx context.Context, key, value string) error {
	box := r.d.Box
	switch {
	case slices.Contains(box.SecretNames(), key):
		return failf("%s is a secret: `ci-box secrets push` sends the secrets, `settings set` never does", key)
	case !slices.Contains(box.Names.Settable, key) && box.Product != nil:
		return failf("%s is not a setting of %s's product box: it takes what its factory.toml's [landing] spend_key and ready_key name and the box file's settings.settable lists; nothing was written", key, box.Product.Repo)
	case box.Central != nil && !box.CentralReads(key):
		return failf("nothing on the central Droplet reads %s: a setting of a product's jobs goes to its box (`ci-box settings set --product P`); nothing was written", key)
	case !slices.Contains(box.Names.Settable, key):
		return failf("%s is not a setting `ci-box settings set` takes; nothing was written", key)
	case key == box.Landing.SpendKey:
		ceiling, err := r.d.Ceiling(ctx)
		if err != nil || math.IsNaN(ceiling) || math.IsInf(ceiling, 0) {
			return failf("%s has no approved ceiling to read, so no cap can be set; nothing was written", key)
		}
		amount, err := strconv.ParseFloat(value, 64)
		if !dollars.MatchString(value) || err != nil || amount < landing.SpendFloor || amount > ceiling {
			return failf("%s must be dollars from %.2f to %.2f, its ceiling; nothing was written", key, landing.SpendFloor, ceiling)
		}
	}
	if _, err := envfile.Dump([]envfile.Pair{{Key: key, Value: value}}); err != nil {
		return failf("%v; nothing was written", err)
	}
	return nil
}

// ask is the job service's reply to a verb, nil when it does not answer.
func (r *run) ask(ctx context.Context, ip, verb string) *jobs.Reply {
	res, err := r.d.SSH.Run(ctx, ip, status.JobsCommand(r.d.Box, verb), nil, callLimit)
	var reply jobs.Reply
	if err != nil || !status.ReadReply(res.Output, &reply) || !reply.OK {
		return nil
	}
	return &reply
}

// takeSettings is the words on when the test job takes a setting just written: the job service holds the settings it started with, so it restarts
// to take them when no job runs.
func (r *run) takeSettings(ctx context.Context, ip string) string {
	reply := r.ask(ctx, ip, "list")
	if reply != nil {
		for _, j := range reply.Jobs {
			if j.State == jobs.StateRunning {
				return "the test job gets it when the job service next restarts, which waits for a running job (one runs): run the same command again once the box is idle"
			}
		}
	} else {
		return "the test job gets it when the job service next restarts, which waits for a running job (the service did not answer): run the same command again once the box is idle"
	}
	res, err := r.d.SSH.Run(ctx, ip, "systemctl try-restart --no-block "+remote.Quote(r.d.Box.Services.Jobs), nil, callLimit)
	if err != nil || res.Code != 0 {
		return "the job service did not restart: run the same command again"
	}
	return "the job service restarted to take it"
}

// PushOptions are `secrets push`'s command line.
type PushOptions struct{ Name string }

// Push rewrites the box's secrets file and the App's key file from this computer's files, then the pool's keys file when it differs; the App must be the
// landing's. A plain trial box gets only its own secrets and the pool's keys, no key file; one that serves is pushed as the live box is.
func Push(ctx context.Context, d Deps, o PushOptions) error {
	r := &run{d: d, name: o.Name}
	return r.finish(r.push(ctx))
}

func (r *run) push(ctx context.Context) error {
	if r.name != r.d.Box.Droplet.Name && !r.d.Serving {
		return r.pushTrial(ctx)
	}
	box, get := r.d.Box, r.d.Values.Get
	var missing []string
	for _, n := range box.Secrets.Required {
		if (slices.Contains(box.Secrets.Box, n) || n == box.Secrets.AppKeyFile) && get(n) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return failf("not sent, missing here: %s", strings.Join(missing, ", "))
	}
	if why := box.AppRefusal(ctx, get, r.d.AppLogin); why != "" {
		return failed(why)
	}
	keyFile := get(box.Secrets.AppKeyFile)
	appKey, err := os.ReadFile(keyFile)
	if err != nil {
		return failf("not sent, missing here: %s", box.Secrets.AppKeyFile)
	}
	pairs := box.SecretPairs(get, box.Secrets.Box, true)
	text, err := envfile.Dump(pairs)
	if err != nil {
		return failf("%v; nothing was changed", err)
	}
	ip, err := r.locate(ctx)
	if err != nil {
		return err
	}
	owner := box.Users.Daemon
	if err := r.write(ctx, ip, box.AppKey(), owner, []byte(cibox.LF(string(appKey))), nil); err != nil { // first: the secrets name it
		return err
	}
	for _, k := range box.CaretakerKeys() {
		if get(k.Setting) == "" {
			continue
		}
		if data, err := os.ReadFile(get(k.Setting)); err != nil {
			r.say("%s names %s, which is missing: not sent; the map caretaker will not run", k.Setting, get(k.Setting))
		} else if err := r.write(ctx, ip, k.OnBox, owner, []byte(cibox.LF(string(data))), nil); err != nil {
			return err
		}
	}
	if err := r.write(ctx, ip, box.SecretsFile(), owner, []byte(text), nil); err != nil {
		return err
	}
	r.said(pairs)
	if err := r.keepPoolEnv(ctx, ip, get); err != nil {
		return err
	}
	r.sendPagesKey(ctx, ip)
	return nil
}

func (r *run) said(pairs []envfile.Pair) {
	names := make([]string, len(pairs))
	for i, p := range pairs {
		names[i] = p.Key
	}
	r.say("%s on %s rewritten with %d keys: %s", r.d.Box.SecretsFile(), r.name, len(pairs), strings.Join(names, ", "))
}

// inactiveExit is `systemctl is-active`'s exit for a unit that is not running.
const inactiveExit = 3

// restartLimit is the pool's stop and start, well under it.
const restartLimit = 2 * time.Minute

// keepPoolEnv makes the pool's own file of its providers' keys what a start would write from the keys get gives, and restarts the pool to take it only
// when the file changed: an ordinary push leaves the pool alone. A failure says the pool still runs on the old keys (the secrets file is already written, so
// never "nothing was changed"); a failed restart gives the command, as a second push finds the file unchanged and restarts nothing.
func (r *run) keepPoolEnv(ctx context.Context, ip string, get func(string) string) error {
	box := r.d.Box
	const old = "the pool still runs on the old keys"
	stillOld := func(err error) error {
		return failf("%s; %s", strings.TrimSuffix(err.Error(), "; nothing was changed"), old)
	}
	template, err := box.PoolTemplate()
	if err != nil {
		return failf("%v, so the pool's keys are not checked; %s", err, old)
	}
	text, err := poolfile.Env(box, get, cibox.LF(template))
	if err != nil {
		return failf("%v; %s", err, old)
	}
	file := box.PoolEnvFile()
	before, there, err := r.readIfThere(ctx, ip, file)
	if err != nil {
		return stillOld(err)
	}
	pairs, _ := envfile.Parse(text, file)
	keys := "none"
	if len(pairs) > 0 {
		names := make([]string, len(pairs))
		for i, p := range pairs {
			names[i] = p.Key
		}
		keys = strings.Join(names, ", ")
	}
	if there && text == before {
		r.say("%s on %s unchanged (%s); the pool was not restarted", file, r.name, keys)
		return nil
	}
	if err := r.write(ctx, ip, file, box.Users.Daemon, []byte(text), &before); err != nil {
		return stillOld(err)
	}
	service := box.Services.Pool
	// is-active says 3 for a unit that is not running; any other answer (ssh's own 255, a lost connection) is no proof of it, so the restart is tried.
	if res, err := r.d.SSH.Run(ctx, ip, "systemctl is-active --quiet "+remote.Quote(service), nil, callLimit); err == nil && res.Code == inactiveExit {
		r.say("%s on %s rewritten (%s); %s is not running, so it takes them when it starts", file, r.name, keys, service)
		return nil
	}
	res, err := r.d.SSH.Run(ctx, ip, "systemctl try-restart "+remote.Quote(service), nil, restartLimit)
	if err != nil || res.Code != 0 {
		return failf("%s on %s rewritten (%s), but %s did not restart; %s until it does: run `systemctl try-restart %s` on the box (a push again finds the file unchanged and restarts nothing), `journalctl -u %s` says why",
			file, r.name, keys, service, old, service, service)
	}
	r.say("%s on %s rewritten (%s); %s restarted to take them", file, r.name, keys, service)
	return nil
}

// sendPagesKey is the pages repository's read-only key, when the computer names one: optional, so a file that is missing or a box that cannot take it (no
// pages user until its next set-up, a timeout) is said; it goes after the secrets, which it never holds up.
func (r *run) sendPagesKey(ctx context.Context, ip string) {
	box := r.d.Box
	if box.Pages == nil || r.d.Values.Get(box.Pages.KeyFileSecret) == "" {
		return
	}
	file := r.d.Values.Get(box.Pages.KeyFileSecret)
	data, err := os.ReadFile(file)
	if err != nil {
		r.say("%s names %s, which is missing: not sent; the pages will not run", box.Pages.KeyFileSecret, file)
		return
	}
	if err := r.write(ctx, ip, box.Pages.Key(), box.Pages.User, []byte(cibox.LF(string(data))), nil); err != nil {
		r.say("the pages key was not sent (%v); the secrets are sent", err)
	}
}

// pushTrial sends a trial box only its own secrets: the pool's key (a missing one refuses, as a start does) and `cistore serve`'s names. Never a GitHub, caretaker or pages key.
func (r *run) pushTrial(ctx context.Context) error {
	box, get := r.d.Box, r.d.Values.Get
	var missing []string
	for _, n := range box.Secrets.TrialRequired {
		if get(n) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return failf("not sent, missing here: %s", strings.Join(missing, ", "))
	}
	pairs := box.SecretPairs(get, box.Secrets.Trial, false)
	text, err := envfile.Dump(pairs)
	if err != nil {
		return failf("%v; nothing was changed", err)
	}
	var absent []string
	for _, n := range box.Secrets.Trial {
		if get(n) == "" {
			absent = append(absent, n)
		}
	}
	if len(absent) > 0 {
		r.say("not set here, so not sent (cistore serve runs without them): %s", strings.Join(absent, ", "))
	}
	ip, err := r.locate(ctx)
	if err != nil {
		return err
	}
	if err := r.write(ctx, ip, box.SecretsFile(), box.Users.Daemon, []byte(text), nil); err != nil {
		return err
	}
	r.said(pairs)
	return r.keepPoolEnv(ctx, ip, get) // the pool's providers' keys, as the trial's start wrote them: its pool does not start without each one
}

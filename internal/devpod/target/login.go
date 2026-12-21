package target

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/logins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/secretfiles"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
	"github.com/efi0ng/efiongs-fomo/internal/toolrelease"
)

// Where the Factory's files are under a target's folder.
const (
	ModelFileName = "model.env"
	loginTool     = "pod-login"
)

// LoginRequest is what a login needs: the settings (the project's and the machine's), the target, the harness whose session the
// logins are for, and the ways out of this process.
type LoginRequest struct {
	Config  config.Config
	Target  config.Target
	Harness string
	Remote  Remote
	// Model is the Monitor's model login; nil when the machine file names none.
	Model  *modellogin.Source
	Getenv func(string) string
	// Suite and ReleasesURL say where pod-login is downloaded from, as `up` does (devpod.Deps).
	Suite, ReleasesURL string
	// ToolsDir is the --pod-tools folder: its pod-login (pod-login.exe for Windows) is placed instead of the release's.
	ToolsDir string
}

// Login puts on a target what `up` puts on a pod: the project's secret files and the target's own, the model file, pod-login for
// the target's system, the ChatGPT login through it, and the feed record that lets the Monitor renew it. It returns what it
// skipped, a line each. Everything that can be refused is refused before anything is sent: the harness, the secret files, the
// route (a target is never given the paid key). Nothing secret is in a command line, a line or an error.
func Login(ctx context.Context, q LoginRequest) ([]string, error) {
	c := q.Config
	if !config.Known(q.Harness) {
		return nil, fmt.Errorf("the harness is one of %s", joinHarnesses())
	}
	files, notes, err := q.files()
	if err != nil {
		return nil, err
	}
	lg, err := logins.Resolve(ctx, c, q.Harness, q.Model)
	secrets := append(lg.Secrets(), fileValues(files)...)
	if err != nil {
		return nil, errors.New("the model login is refused: " + scrub.Text(err.Error(), secrets...))
	}
	if lg.PaidKey != "" {
		return nil, errors.New("the model login is refused: the route is the paid key, which a target is never given (its session runs on the ChatGPT login or Claude's token)")
	}
	notes = append(notes, lg.Notes...)
	l := loginRun{q: q, secrets: secrets, lg: lg}
	if err := l.deliver(ctx, files); err != nil {
		return notes, errors.New(scrub.Text(err.Error(), secrets...))
	}
	return append(notes, l.warnings...), nil
}

func joinHarnesses() string {
	out := ""
	for i, h := range config.Harnesses {
		if i > 0 {
			out += ", "
		}
		out += h
	}
	return out
}

// files are the secret files the target gets: the target's own, and the project's where its pod paths make sense here (a
// Windows target has no use for a pod's path, so each of them is one line saying it was skipped).
func (q LoginRequest) files() ([]secretfiles.File, []string, error) {
	var all []secretfiles.File
	var notes []string
	own := q.Config
	own.SecretFiles = q.Target.SecretFiles
	built, n, err := secretfiles.Build(own, q.Getenv)
	if err != nil {
		return nil, nil, fmt.Errorf("target %s: %w", q.Target.Name, err)
	}
	all, notes = append(all, built...), append(notes, n...)
	if q.Target.Windows() {
		if len(q.Config.SecretFiles) > 0 {
			notes = append(notes, fmt.Sprintf("the project's %d secret file(s) go to pods' paths and were not sent to the Windows target %s; its own [[targets.secret_files]] were", len(q.Config.SecretFiles), q.Target.Name))
		}
		return all, notes, nil
	}
	built, n, err = secretfiles.Build(q.Config, q.Getenv)
	if err != nil {
		return nil, nil, err
	}
	return append(built, all...), append(notes, n...), nil
}

func fileValues(files []secretfiles.File) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Text)
	}
	return out
}

type loginRun struct {
	q        LoginRequest
	secrets  []string
	lg       logins.Logins
	warnings []string
}

func (l *loginRun) warn(format string, args ...any) {
	l.warnings = append(l.warnings, scrub.Text(fmt.Sprintf(format, args...), l.secrets...))
}

func (l *loginRun) deliver(ctx context.Context, files []secretfiles.File) error {
	q, r := l.q, l.q.Remote
	if file := q.Config.KnownHostsFile; file != "" {
		if err := devpod.PinHostKey(config.Path(file), q.Target.Address, q.Target.Port, q.Target.HostKey); err != nil {
			l.warn("warning: the target's host key could not be pinned in %s (%v)", file, err)
		}
	}
	for _, f := range files {
		if err := r.Upload(ctx, f.Path, []byte(f.Text+"\n")); err != nil {
			return l.refused(fmt.Errorf("a secret file could not be uploaded (%v)", err))
		}
	}
	if !l.lg.Set {
		return nil
	}
	if text := devpod.ModelFileText(l.lg); text != "" {
		if err := r.Upload(ctx, r.Join(ModelFileName), []byte(text+"\n")); err != nil {
			if q.Harness == "claude" { // a Claude session without its token cannot work
				return l.refused(fmt.Errorf("the model file could not be uploaded (%v)", err))
			}
			l.warn("warning: the model file could not be uploaded (%v)", err)
		}
	}
	if !l.lg.Feeds() {
		return nil
	}
	return l.feed(ctx)
}

// refused names the host key's change in words, since nothing was sent.
func (l *loginRun) refused(err error) error {
	if HostKeyChanged(err) {
		return fmt.Errorf("the target %s shows a host key other than the machine file's host_key, so nothing was sent", l.q.Target.Name)
	}
	return err
}

// feed places the receiver and puts the ChatGPT login on through it as the pod's delivery does: the session's own harness first,
// the record once that push is in, then the other harness's store.
func (l *loginRun) feed(ctx context.Context) error {
	q, r := l.q, l.q.Remote
	program := r.Join("bin", loginTool)
	if q.Target.Windows() {
		program += ".exe"
	}
	if err := l.place(ctx, program); err != nil {
		return err
	}
	feeder := devpod.Feeder{Receiver: r.ReceiverLine(program), Prepare: r.ReceiverLine(program, "prepare-opencode"), Run: r.RunLine}
	if q.Harness != "claude" {
		if q.Harness == "opencode" { // its session needs the database, and the receiver never makes it
			if err := feeder.PrepareOpenCode(ctx); err != nil {
				return fmt.Errorf("OpenCode's database could not be made (%v)", err)
			}
		}
		answer, err := feeder.Push(ctx, q.Harness, l.lg.ChatGPT)
		if err != nil {
			return fmt.Errorf("the ChatGPT login could not be put on the target (%v)", err)
		}
		l.noteLines(answer)
	}
	// Written after the first push, as a pod's: the Monitor renews it, and the pool never deletes it.
	record := devpod.FeedRecord{Name: q.Target.Name, Address: q.Target.Address, Port: q.Target.Port, User: q.Target.User, Harness: q.Harness,
		KeyFile: config.Path(q.keyFile()), KnownHosts: config.Path(q.Config.KnownHostsFile), Receiver: feeder.Receiver, Local: true}
	if err := devpod.WriteFeed(q.Config, record); err != nil {
		l.warn("warning: the target %s has no feed record, so the Monitor will not renew its ChatGPT login (%v)", q.Target.Name, err)
	}
	if q.Harness == "opencode" {
		return nil
	}
	if err := feeder.PrepareOpenCode(ctx); err != nil {
		l.warn("warning: the target %s: OpenCode's database could not be made (%v); the Monitor's next renewal may fill it", q.Target.Name, err)
		return nil
	}
	if l.lg.ChatGPT == "" {
		return nil
	}
	answer, err := feeder.Push(ctx, "pi", l.lg.ChatGPT)
	if err != nil {
		l.warn("warning: the target %s did not get its second ChatGPT login push (%v); the Monitor's next renewal may fill it", q.Target.Name, err)
		return nil
	}
	l.noteLines(answer)
	return nil
}

func (l *loginRun) noteLines(answer string) {
	for _, line := range devpod.NoteLines(answer) {
		l.warn("warning: the target %s: %s", l.q.Target.Name, line)
	}
}

// place downloads pod-login for the target's system from the suite's own release, checked against its manifest, and puts it
// where the record's receiver names it.
func (l *loginRun) place(ctx context.Context, program string) error {
	q, r := l.q, l.q.Remote
	platform, err := r.Platform(ctx)
	if err != nil {
		return fmt.Errorf("the target's machine type could not be read (%v)", err)
	}
	if q.ToolsDir != "" {
		file := loginTool
		if platform == "windows-amd64" {
			file += ".exe"
		}
		data, sha, found, err := toolrelease.LocalTool(q.ToolsDir, file)
		if err != nil {
			return err
		}
		if found {
			if platform == "linux-arm64" {
				return fmt.Errorf("%s in --pod-tools is a linux-amd64 build and the target is linux-arm64", loginTool)
			}
			l.warn("%s", toolrelease.NoteLocalTool(loginTool, q.ToolsDir, sha))
			return l.put(ctx, program, data)
		}
	}
	base := q.ReleasesURL
	if base == "" {
		base = toolrelease.DefaultReleases
	}
	data, err := toolrelease.DownloadTool(ctx, http.DefaultClient, base, q.Suite, platform, loginTool)
	if err != nil {
		return fmt.Errorf("%s could not be placed: %v", loginTool, err)
	}
	return l.put(ctx, program, data)
}

func (l *loginRun) put(ctx context.Context, program string, data []byte) error {
	r := l.q.Remote
	if err := r.Upload(ctx, program, data); err != nil {
		return fmt.Errorf("%s could not be put on the target (%v)", loginTool, err)
	}
	if err := r.MakeRunnable(ctx, program); err != nil {
		return fmt.Errorf("%s could not be made runnable (%v)", loginTool, err)
	}
	return nil
}

// keyFile is the private key the target is logged in to with.
func (q LoginRequest) keyFile() string {
	if q.Target.KeyFile != "" {
		return q.Target.KeyFile
	}
	return q.Config.SSHKeyFile
}

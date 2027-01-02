package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/secretfiles"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

// upOut is what `up` prints with --json: the pod and how to log in to it.
type upOut struct {
	devpod.Up
	KeyFile string   `json:"key_file"`
	SSH     string   `json:"ssh"`
	Notes   []string `json:"notes,omitempty"`   // what the settings skipped
	ReadyS  int      `json:"ready_s"`           // seconds from the call to the pod ready for its session
	Session string   `json:"session,omitempty"` // where the session runs, when one was started
	Error   string   `json:"error,omitempty"`   // set when the pod is kept and no session was started
}

// keptResult is a kept pod's outcome: the failure is the error (exit 3, stderr as ever), and with --json stdout also names the
// pod and the failure, for a caller that reads only stdout.
func keptResult(out io.Writer, asJSON bool, pod upOut, failure error) error {
	if asJSON {
		pod.Error = failure.Error()
		if err := json.NewEncoder(out).Encode(pod); err != nil {
			return err
		}
	}
	return failure
}

// upOptions are the flags of `dev-pod up`.
type upOptions struct {
	plan, quickFix, words, harness, podTools string
	gpu, latest, asJSON, noSession           bool
	origin                                   func() (*pool.Origin, error)
	source                                   *config.Source
}

func (o *upOptions) define(f *flag.FlagSet) {
	o.origin = pool.OriginFlags(f)
	o.source = settingsFlags(f)
	f.IntVar(&o.source.IdleMinutes, "idle-minutes", 0, "idle_minutes for this pod, in place of the file's")
	f.StringVar(&o.plan, "plan", "", "the plan's name (a slug): the session orchestrates it")
	f.StringVar(&o.quickFix, "quick-fix", "", "an issue key such as ABC-123: the session makes its quick fix (needs --words; in place of --plan)")
	f.StringVar(&o.words, "words", "", "the owner's words for --quick-fix, quoted in the first prompt")
	f.BoolVar(&o.noSession, "no-session", false, "start no session: print the ssh line")
	f.StringVar(&o.harness, "harness", "", strings.Join(config.Harnesses, ", "))
	f.BoolVar(&o.gpu, "gpu", false, "a pod with a graphics card, not a CPU pod")
	f.BoolVar(&o.latest, "latest", false, "run the project's update command for the harness on the pod")
	f.StringVar(&o.podTools, "pod-tools", "", "a folder whose <tool> files (linux-amd64) are placed on the pod in place of the release's: pod-login, fomo-agents, model-use")
	f.BoolVar(&o.asJSON, "json", false, "print the result as JSON")
}

func upCommand(args []string, out io.Writer) error {
	o := &upOptions{}
	if _, err := parse("up", args, o.define, "harness"); err != nil {
		return err
	}
	task, err := taskOf(o.plan, o.quickFix, o.words)
	if err != nil {
		return usageError(err.Error())
	}
	cfg, err := config.Load(*o.source)
	if err != nil {
		return usageError(err.Error())
	}
	asked, err := o.origin()
	if err != nil {
		return usageError(err.Error())
	}
	if o.podTools != "" {
		if err := devpod.CheckToolsDir(o.podTools, devpod.PodTools...); err != nil {
			return usageError(err.Error())
		}
	}
	built, notes, err := secretfiles.Build(cfg, os.Getenv)
	if err != nil {
		return err
	}
	secrets := make([]devpod.Secret, len(built))
	for i, f := range built {
		secrets[i] = devpod.Secret{File: f.Path, Value: f.Text}
	}
	notes = append(cfg.Notes, notes...)
	deps, own, err := newDeps(cfg, connection{agent: true, monitor: true}, true)
	if err != nil {
		return err
	}
	deps.ToolsDir = o.podTools
	deps.PodSetup = podSetup()
	ctx, stop := interrupt.Context()
	defer stop()
	began, ready, said := time.Now(), 0, ""
	if session.Wanted(cfg, o.noSession) {
		starter := newStarter(cfg, task, o.harness, deps, func(words string) { said = words })
		deps.Start = func(ctx context.Context, up devpod.Up) error {
			ready = int(time.Since(began).Seconds())
			return starter.Start(ctx, up)
		}
	}
	if !o.asJSON {
		fmt.Fprintf(out, "bringing up a %s pod for %s (%s); the pool and the pod's set-up take a few minutes\n", map[bool]string{true: "GPU", false: "CPU"}[o.gpu], task.Name(), o.harness)
	}
	up, err := devpod.Bring(ctx, deps, cfg, devpod.UpRequest{Plan: task.Name(), Harness: o.harness, GPU: o.gpu, Latest: o.latest, PublicKey: own.PublicKey(), Secrets: secrets, Origin: asked})
	var kept devpod.Kept
	if err != nil && !errors.As(err, &kept) {
		return err
	}
	if ready == 0 {
		ready = int(time.Since(began).Seconds())
	}
	notes = append(notes, session.ForgetGone(ctx, deps, session.System{}, up.Name)...)
	key := config.Path(cfg.SSHKeyFile)
	line := sshLine(key, up)
	if err != nil { // the pod is kept: the caller decides whether to look at it or drop it
		failure := fmt.Errorf("the pod %s is up but no session was started: %v; ssh in with: %s; end it with: %s", up.Name, err, line, dropLine(*o.source, up.Name))
		return keptResult(out, o.asJSON, upOut{Up: up, KeyFile: key, SSH: line, Notes: notes, ReadyS: ready, Session: said}, failure)
	}
	if o.asJSON {
		return json.NewEncoder(out).Encode(upOut{Up: up, KeyFile: key, SSH: line, Notes: notes, ReadyS: ready, Session: said})
	}
	_, err = fmt.Fprintf(out, "%s is ready in %d s at $%.2f an hour\n", up.Name, ready, up.PricePerH)
	if err == nil && said != "" {
		_, err = fmt.Fprintln(out, said)
	}
	if err == nil && said == "" {
		_, err = fmt.Fprintf(out, "ssh in with: %s\n", line)
	}
	if err == nil && up.Package != "" {
		_, err = fmt.Fprintf(out, "workflow package %s\n", up.Package)
	}
	for _, n := range notes {
		if err == nil {
			_, err = fmt.Fprintln(out, n)
		}
	}
	for _, w := range up.Warnings {
		if err == nil {
			_, err = fmt.Fprintln(out, w)
		}
	}
	if err == nil && !up.Reports {
		_, err = fmt.Fprintf(out, "the pod will not report (%s)\n", up.ReportNote)
	}
	return err
}

// dropOptions are the flags of `dev-pod drop NAME`.
type dropOptions struct {
	source        *config.Source
	force, asJSON bool
}

func (o *dropOptions) define(f *flag.FlagSet) {
	o.source = settingsFlags(f)
	f.BoolVar(&o.force, "force", false, "drop it without looking for unpushed work")
	f.BoolVar(&o.asJSON, "json", false, "print the outcome as JSON (name, dropped, refused, lines); a refusal still exits 1")
}

func dropCommand(args []string, out io.Writer) error {
	o := &dropOptions{}
	rest, err := parse("drop", args, o.define)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError("one pod name is needed")
	}
	source, force, asJSON, name := o.source, o.force, o.asJSON, rest[0]
	cfg, err := config.Load(*source)
	if err != nil {
		return usageError(err.Error())
	}
	deps, _, err := newDeps(cfg, connection{agent: true, monitor: true}, false)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	msg, err := devpod.Drop(ctx, deps, cfg, name, force)
	var notes []string
	if err == nil { // Herdr forgets the machine only once the pod is gone
		if note := session.Forget(ctx, session.System{}, name); note != "" {
			notes = append(notes, note)
		}
	}
	if asJSON {
		if werr := writeDrop(out, name, msg, err, notes); werr != nil {
			return werr
		}
		return err
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, strings.Join(append([]string{msg}, notes...), "\n"))
	return err
}

// listOptions are the flags of `dev-pod list`.
type listOptions struct {
	source *config.Source
	asJSON bool
}

func (o *listOptions) define(f *flag.FlagSet) {
	o.source = settingsFlags(f)
	f.BoolVar(&o.asJSON, "json", false, "print the pods as JSON")
}

func listCommand(args []string, out io.Writer) error {
	o := &listOptions{}
	if _, err := parse("list", args, o.define); err != nil {
		return err
	}
	asJSON := o.asJSON
	cfg, err := config.Load(*o.source)
	if err != nil {
		return usageError(err.Error())
	}
	deps, _, err := newDeps(cfg, connection{monitor: true}, false)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	rows, err := devpod.List(ctx, deps, cfg)
	if err != nil {
		return err
	}
	notes := session.ForgetGone(ctx, deps, session.System{}, "")
	if rows == nil {
		rows = []devpod.Row{}
	}
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tPLAN\tAGE\tPRICE\tCOST\tSESSION\tUNPUSHED")
	for _, r := range rows {
		fmt.Fprintf(table, "%s\t%s\t%s\t$%.2f/h\t$%.2f\t%s\t%s\n", r.Name, r.Plan, (time.Duration(r.AgeS) * time.Second).Round(time.Minute), r.PricePerH, r.Cost,
			orCantTell(r.State), unpushedWord(r))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	for _, n := range notes {
		fmt.Fprintln(out, n)
	}
	return nil
}

func orCantTell(s string) string {
	if s == "" {
		return "can't tell"
	}
	return s
}

func unpushedWord(r devpod.Row) string {
	switch {
	case r.Unpushed == nil:
		return "can't tell"
	case *r.Unpushed:
		return "yes"
	}
	return "no"
}

// settingsFlags are the flags that say where the settings come from: the project's file and the machine's.
func settingsFlags(f *flag.FlagSet) *config.Source {
	s := &config.Source{}
	f.StringVar(&s.Project, "config", "", "the project's dev-pod file (when not given: the file factory.toml's [dev_pod] config names)")
	f.StringVar(&s.Machine, "machine", "", "this machine's file (when not given: <user config folder>/efiongs-fomo/dev-pod.toml, which may be missing)")
	return s
}

// sshLine is the line that logs in to a pod as the work user: its host key held to the pinned file when there is one.
func sshLine(key string, up devpod.Up) string {
	check := "StrictHostKeyChecking=accept-new"
	if up.KnownHosts != "" {
		check = "StrictHostKeyChecking=yes -o " + podssh.Quote(sshopt.KnownHosts(filepath.ToSlash(up.KnownHosts)))
	}
	return fmt.Sprintf("ssh -i %s -o %s -p %d %s@%s", podssh.Quote(key), check, up.Port, up.User, up.Address)
}

// dropLine is the command that ends a pod, with the settings files this run was given.
func dropLine(s config.Source, name string) string {
	line := "dev-pod drop " + podssh.Quote(name)
	for _, f := range []struct{ flag, value string }{{"--config", s.Project}, {"--machine", s.Machine}} {
		if f.value != "" {
			line += " " + f.flag + " " + podssh.Quote(f.value)
		}
	}
	return line
}

package main

import (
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
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// upOut is what `up` prints with --json: the pod and how to log in to it.
type upOut struct {
	devpod.Up
	KeyFile string   `json:"key_file"`
	SSH     string   `json:"ssh"`
	Notes   []string `json:"notes,omitempty"` // what the settings skipped
}

func upCommand(args []string, out io.Writer) error {
	var plan, harness string
	var gpu, latest, asJSON bool
	var origin func() (*pool.Origin, error)
	var source *config.Source
	if _, err := parse("up", args, func(f *flag.FlagSet) {
		origin = pool.OriginFlags(f)
		source = settingsFlags(f)
		f.IntVar(&source.IdleMinutes, "idle-minutes", 0, "idle_minutes for this pod, in place of the file's")
		f.StringVar(&plan, "plan", "", "the plan's name (a plain name)")
		f.StringVar(&harness, "harness", "", strings.Join(config.Harnesses, ", "))
		f.BoolVar(&gpu, "gpu", false, "a pod with a graphics card, not a CPU pod")
		f.BoolVar(&latest, "latest", false, "run the project's update command for the harness on the pod")
		f.BoolVar(&asJSON, "json", false, "print the result as JSON")
	}, "plan", "harness"); err != nil {
		return err
	}
	cfg, err := config.Load(*source)
	if err != nil {
		return usageError(err.Error())
	}
	asked, err := origin()
	if err != nil {
		return usageError(err.Error())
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
	deps, own, err := newDeps(cfg, connection{agent: true}, true)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	up, err := devpod.Bring(ctx, deps, cfg, devpod.UpRequest{Plan: plan, Harness: harness, GPU: gpu, Latest: latest, PublicKey: own.PublicKey(), Secrets: secrets, Origin: asked})
	var kept devpod.Kept
	if err != nil && !errors.As(err, &kept) {
		return err
	}
	key := config.Path(cfg.SSHKeyFile)
	line := sshLine(key, up)
	if err != nil { // the pod is kept: the caller decides whether to look at it or drop it
		return fmt.Errorf("the pod %s is up but no session was started: %v; ssh in with: %s; end it with: %s", up.Name, err, line, dropLine(*source, up.Name))
	}
	if asJSON {
		return json.NewEncoder(out).Encode(upOut{Up: up, KeyFile: key, SSH: line, Notes: notes})
	}
	_, err = fmt.Fprintf(out, "%s $%.2f an hour\n%s\n", up.Name, up.PricePerH, line)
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

func dropCommand(args []string, out io.Writer) error {
	var source *config.Source
	var force bool
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") { // the name may come first
		name, args = args[0], args[1:]
	}
	rest, err := parse("drop", args, func(f *flag.FlagSet) {
		source = settingsFlags(f)
		f.BoolVar(&force, "force", false, "drop it without looking for unpushed work")
	})
	if err != nil {
		return err
	}
	if name == "" && len(rest) == 1 {
		name = rest[0]
	} else if len(rest) > 0 {
		return usageError("one pod name is needed")
	}
	if name == "" {
		return usageError("the pod's name is needed")
	}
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
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, msg)
	return err
}

func listCommand(args []string, out io.Writer) error {
	var source *config.Source
	var asJSON bool
	if _, err := parse("list", args, func(f *flag.FlagSet) {
		source = settingsFlags(f)
		f.BoolVar(&asJSON, "json", false, "print the pods as JSON")
	}); err != nil {
		return err
	}
	cfg, err := config.Load(*source)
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
	return table.Flush()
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
		check = "StrictHostKeyChecking=yes -o UserKnownHostsFile=" + podssh.Quote(filepath.ToSlash(up.KnownHosts))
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

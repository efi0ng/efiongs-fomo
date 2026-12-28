package commands

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The exit codes of Stop while the Droplet starts besides the stop's own.
const (
	exitUnreadable = 1 // the stop ended without the DigitalOcean counts, so it is not known that nothing is left
	exitLeftBehind = 3 // the Droplet is stopped but DigitalOcean still holds something of the box
	exitReady      = 4 // the Start had the Droplet ready before this Stop ran, so nothing was ended or stopped
)

var leftLine = regexp.MustCompile(`left in DigitalOcean: (\d+) Droplets, (\d+) firewalls`)

// leftBehind is `ci-box stop`'s closing line as the Droplets and firewalls DigitalOcean still holds of the box; ok is false for a line that
// is no such count.
func leftBehind(line string) (n int, ok bool) {
	m := leftLine.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	var droplets, firewalls int
	_, _ = fmt.Sscan(m[1], &droplets)
	_, _ = fmt.Sscan(m[2], &firewalls)
	return droplets + firewalls, true
}

// runningStarts are the wrappers of the Droplet's Start commands that still run, from the command logs (the newest few: a Start runs for
// hours, so no age is too old). ready says one of them has said the Droplet is ready and it is on the product boxes.
func runningStarts(logs string, alive func(int) bool) (pids []int, ready bool) {
	files, _ := filepath.Glob(filepath.Join(logs, "[0-9]*.log"))
	sort.Strings(files)
	files = files[max(0, len(files)-keepLogs):]
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		a, err := sources.ParseLog(string(text), alive, 0)
		if err == nil && a.Action == "start:droplet" && a.Running && a.Pid != nil && *a.Pid != 0 {
			pids, ready = append(pids, *a.Pid), ready || a.OnProducts
		}
	}
	return pids, ready
}

// StopStart is what the Stop button runs while the Droplet is still being started: it ends the running Start and everything that Start
// started (otherwise it would go on creating things after the Droplet is gone), then stops the box with `ci-box stop --force`.
type StopStart struct {
	Logs     string
	Launcher string
	Dir      string // the box file's folder
	Out      io.Writer
	Alive    func(int) bool
	End      func(pid int) bool // ends a wrapper and what it started; true when it is gone
	// Stop runs `ci-box stop --force`, passing each of its lines to say; it returns its exit code.
	Stop func(say func(line string)) (int, error)
}

// Run returns 0 when the box is stopped and nothing is left, the stop's own code when it failed, exitUnreadable when it did not say
// what is left, exitLeftBehind when something is left in DigitalOcean, exitReady when the Droplet became ready first.
func (s StopStart) Run() int {
	say := func(line string) { fmt.Fprintln(s.Out, line) }
	stuck := false
	// The button was offered while the Droplet was starting; a Droplet that is ready by now may be landing.
	pids, ready := runningStarts(s.Logs, s.Alive)
	if ready {
		say("the Droplet is ready now, so nothing was stopped: press Stop again for the usual choices")
		return exitReady
	}
	for _, pid := range pids {
		say(fmt.Sprintf("ending the start (process %d and what it started)", pid))
		if !s.End(pid) {
			say(fmt.Sprintf("the start (process %d) could not be ended: check it by hand", pid))
			stuck = true
		}
	}
	left, said := 0, false
	code, err := s.Stop(func(line string) {
		say(line)
		if n, ok := leftBehind(line); ok {
			left, said = left+n, true
		}
	})
	switch {
	case err != nil:
		say("the stop did not run: " + err.Error())
		return exitUnreadable
	case code != 0:
		return code
	case !said:
		say("the stop ended without saying what is left in DigitalOcean: check it by hand")
		return exitUnreadable
	case left > 0:
		return exitLeftBehind
	case stuck:
		return exitUnreadable
	}
	return 0
}

// forceStop is `ci-box stop --force` of the box file's Droplet through the given launcher, its output passed on line by line.
func forceStop(launcher, dir, box string) func(func(string)) (int, error) {
	return func(say func(string)) (int, error) {
		cmd := command.New(launcher, "ci-box", "stop", "--box", box, "--force")
		cmd.Dir = dir
		read, write, err := os.Pipe() // one pipe for both streams, so the lines stay in the order they were said
		if err != nil {
			return 0, err
		}
		defer read.Close()
		cmd.Stdout, cmd.Stderr = write, write
		err = cmd.Start()
		write.Close()
		if err != nil {
			return 0, err
		}
		scan := bufio.NewScanner(read)
		for scan.Scan() {
			say(scan.Text())
		}
		if err := cmd.Wait(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				return exit.ExitCode(), nil
			}
			return 0, err
		}
		return 0, nil
	}
}

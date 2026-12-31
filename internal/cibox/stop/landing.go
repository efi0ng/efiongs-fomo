package stop

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	landingfile "github.com/efi0ng/efiongs-fomo/internal/landing"
)

type landing int

const (
	landingIdle landing = iota
	landingRunning
	landingUnknown
)

// jobProcess is the Factory's `landing test`, `landing suite` and `landing pod` as pgrep reads them; the brackets keep pgrep from matching its own command line.
const jobProcess = "[l]anding (test|suite|pod)( |$)"

// NotePresent is what the landing question prints when the daemon's landing note exists.
const NotePresent = "LANDING-NOTE-PRESENT"

// landingState is whether a landing is running on the box: a pull request being tested (a suite job is ended by stop, never waited for), or the
// daemon's landing note, which also covers the release that follows the job. One ssh call; pgrep exits 1 for no process; anything but 0 and 1 (ssh
// failed) is unknown.
func (r *run) landingState(ctx context.Context, ip string) landing {
	res, err := r.d.SSH.Run(ctx, ip, landingCommand(r.d.Box), nil, sshLimit)
	if err != nil {
		return landingUnknown
	}
	return readLanding(res.Code, res.Output)
}

// landingCommand asks pgrep and whether a landing note is there. A central Droplet's tests run on its products' boxes, which pgrep does not see, so
// each product's note says it; one that only waits for its product's box (the daemon's `retry_at`) runs nothing.
func landingCommand(b *cibox.Box) string {
	return fmt.Sprintf("pgrep -af %s; code=$?; %s; exit $code", remote.Quote(jobProcess), LandingNotes(b))
}

// LandingNotes is the shell that prints NotePresent for each product whose note on a central Droplet says a landing runs.
func LandingNotes(b *cibox.Box) string {
	notes := []string{":"}
	for _, p := range b.Central.Products {
		note := remote.Quote(path.Join(b.ProductFolders(p).Queue, landingfile.RequestName))
		notes = append(notes, fmt.Sprintf(`if [ -e %s ] && ! grep -q '"retry_at"' %s; then echo %s; fi`, note, note, NotePresent))
	}
	return strings.Join(notes, "; ")
}

// readLanding is the box's answer to the landing question: pgrep's exit code and what it and the note check printed.
func readLanding(code int, output string) landing {
	if code != 0 && code != 1 {
		return landingUnknown
	}
	var processes [][]string
	for _, line := range strings.Split(output, "\n") {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if words[0] == NotePresent {
			return landingRunning
		}
		if _, err := strconv.Atoi(words[0]); err == nil { // pgrep's `<pid> <command line>`
			processes = append(processes, words)
		}
	}
	if code == 1 {
		return landingIdle
	}
	for _, words := range processes {
		if testsPullRequest(words) {
			return landingRunning
		}
	}
	if len(processes) > 0 {
		return landingIdle
	}
	return landingRunning // a match pgrep found but this cannot read is a landing
}

// testsPullRequest is whether one pgrep line (its words) is a pull request being tested: a line that is neither a suite nor a pod command is a
// landing, read or not, because a box is never destroyed on a guess.
func testsPullRequest(words []string) bool {
	for i, w := range words[:len(words)-1] {
		if w == "landing" || strings.HasSuffix(w, "/landing") {
			return words[i+1] != "suite" && words[i+1] != "pod"
		}
	}
	return true
}

// stopFile asks the box's daemon not to start another landing (it stops after the one it is in), or takes back the request this run made: a
// request that was already there is another stop's, and stays.
func (r *run) stopFile(ctx context.Context, ip string, present bool) error {
	file := remote.Quote(path.Join(r.d.Box.Folders.Daemon, "daemon.stop"))
	command := "rm -f " + file
	op := "take back the request to the daemon"
	if present {
		command, op = fmt.Sprintf("if [ -e %[1]s ]; then :; else touch %[1]s && echo %[2]s; fi", file, requestMade), "ask the daemon to start no landing"
	} else if !r.requested {
		return nil
	}
	res, err := r.d.SSH.Run(ctx, ip, command, nil, sshLimit)
	res, err = remote.Check(op, res, err)
	if present && err == nil {
		r.requested = strings.TrimSpace(res.Output) == requestMade
	}
	return err
}

// requestMade is what the box says when this run made the stop request.
const requestMade = "STOP-REQUEST-MADE"

// Package newaccount carries and runs the one-time administrator script that makes the local account the Factory runs agent
// sessions in on a Windows machine (`dev-pod target new-account`). The release holds the script inside the program, so there is
// no file to fetch; it makes things and removes nothing. Linux has no script: the README lists its steps.
package newaccount

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

//go:embed newaccount.ps1
var script []byte

// entryMarker starts the lines of the script's output that hold the machine file entry's facts: marker, name, value, tab-separated.
const entryMarker = "FOMO-ENTRY\t"

// userRe is a Windows user name the machine file also accepts (at most 20 characters, the limit of a local account's name).
var userRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,20}$`)

// Request is one run of the script.
type Request struct {
	User, Folder string
	// ExcludeDefender excludes Folder from Defender's scans.
	ExcludeDefender bool
	// DryRun names every part and changes nothing; it needs no administrator.
	DryRun bool
	// GOOS is the system this runs on (runtime.GOOS when empty); Pwsh is PowerShell 7's program (looked up when empty).
	GOOS, Pwsh string
	Out        io.Writer
}

// Check refuses a user or folder the machine file would refuse, before anything runs.
func (r Request) Check() error {
	if !userRe.MatchString(r.User) {
		return errors.New("--user is a Windows user name (letters, digits, . _ -, at most 20)")
	}
	if !(config.Target{OS: config.Windows}).PathOK(r.Folder) {
		return errors.New(`--folder is an absolute plain Windows path (a drive, no .., no trailing slash), such as C:\fomo`)
	}
	return nil
}

// Run makes the account on this machine, or says where the steps for another system are and changes nothing.
func Run(ctx context.Context, r Request) error {
	if err := r.Check(); err != nil {
		return err
	}
	goos := r.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "windows" {
		_, err := fmt.Fprintf(r.Out, "new-account makes an account on Windows, and this system is %s: nothing was changed. The README lists the steps for a Linux account (\"A Linux account\").\n", goos)
		return err
	}
	pwsh := r.Pwsh
	if pwsh == "" {
		var err error
		if pwsh, err = exec.LookPath("pwsh"); err != nil {
			return errors.New("PowerShell 7 (pwsh) is missing: install it first; nothing was changed")
		}
	}
	file, err := writeScript()
	if err != nil {
		return err
	}
	defer os.Remove(file)
	args := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", file, "-UserName", r.User, "-WorkRoot", r.Folder}
	if r.ExcludeDefender {
		args = append(args, "-ExcludeFromDefender")
	}
	if r.DryRun {
		args = append(args, "-DryRun")
	}
	facts, err := runScript(ctx, pwsh, args, r.Out)
	if err != nil {
		return err
	}
	if facts["host_key"] == "" {
		if r.DryRun {
			_, err = fmt.Fprintln(r.Out, "The machine file's entry is printed by a real run: the dry run could not read the ssh server's host key.")
			return err
		}
		return errors.New("the script made the account but found no ssh host key to put in the machine file's entry")
	}
	port, _ := strconv.Atoi(facts["port"])
	_, err = fmt.Fprintf(r.Out, "\nAdd this to the machine file's [[targets]] (and its known_hosts_file), then run `dev-pod target setup --target %s`:\n\n%s", r.User, Entry(r.User, r.Folder, facts["address"], port, facts["key_file"], facts["host_key"]))
	return err
}

// writeScript puts the script in a private temporary file: the temporary folder is the caller's own.
func writeScript() (string, error) {
	f, err := os.CreateTemp("", "new-account-*.ps1")
	if err != nil {
		return "", err
	}
	_, werr := f.Write(script)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(f.Name())
		return "", werr
	}
	return f.Name(), nil
}

// runScript runs the script, passing its output on as it comes, except the lines that are the entry's facts, which it returns.
func runScript(ctx context.Context, pwsh string, args []string, out io.Writer) (map[string]string, error) {
	out = &lockedWriter{w: out} // the program's own stderr copy runs beside this loop
	cmd := command.Context(ctx, pwsh, args...)
	cmd.Stderr = out
	cmd.Dir = filepath.Dir(pwsh)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	facts := map[string]string{}
	sc := bufio.NewScanner(pipe)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if rest, ok := strings.CutPrefix(line, entryMarker); ok {
			if k, v, ok := strings.Cut(rest, "\t"); ok {
				facts[k] = v
			}
			continue
		}
		fmt.Fprintln(out, line)
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("the script ended with problems (above): %w", err)
	}
	return facts, sc.Err()
}

// Entry is the machine file's `[[targets]]` entry for the account: its host key is the ssh server's own, never trusted at first
// sight by anything else, and no secret is in it.
func Entry(user, folder, address string, port int, keyFile, hostKey string) string {
	var b strings.Builder
	b.WriteString("[[targets]]\n")
	fmt.Fprintf(&b, "name     = %s\n", quote(user))
	fmt.Fprintf(&b, "address  = %s\n", quote(address))
	fmt.Fprintf(&b, "port     = %d\n", port)
	fmt.Fprintf(&b, "user     = %s\n", quote(user))
	fmt.Fprintf(&b, "key_file = %s\n", quote(keyFile))
	fmt.Fprintf(&b, "host_key = %s\n", quote(hostKey))
	b.WriteString("os       = \"windows\"\n")
	fmt.Fprintf(&b, "folder   = %s\n", quote(folder))
	fmt.Fprintf(&b, "# products = { \"repo\" = %s }   # each product's clone on the account\n", quote(folder+`\repo`))
	return b.String()
}

// quote is a TOML string: a literal one where the text allows it (a Windows path keeps its backslashes).
func quote(s string) string {
	if !strings.ContainsAny(s, "'\r\n") {
		return "'" + s + "'"
	}
	return strconv.Quote(s)
}

// lockedWriter lets the output be written from two goroutines (the script's stdout loop and exec's copy of its stderr).
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

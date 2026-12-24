// pod-login is the receiver on a target machine for a ChatGPT login a Monitor pushes: it reads one JSON payload,
// {"harness": VALUE, "access": TOKEN}, on standard input and writes the token to OpenCode's credential row, whatever the
// harness value says (it stays in the payload for a future harness's store). `pod-login prepare-opencode` makes OpenCode's
// database where the session did not need it, so a later push can fill its row. `pod-login has opencode` prints `present` or
// `missing` for its "openai" login. It prints which store was written, never a token.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"time"
)

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install`
// binary, "(devel)" under `go run`, a pseudo-version for `go build` in a checkout, and "(devel)" when there is none.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("pod-login v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

const usage = `usage: pod-login                  (one JSON payload {"harness","access"} on standard input)
       pod-login prepare-opencode
       pod-login has opencode             (prints present or missing: the "openai" login is there or not)
       pod-login --version`

const (
	exitFailed = 1
	exitUsage  = 2
	// maxInput bounds what is read from standard input: a token is a few kilobytes.
	maxInput = 1 << 20
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Println("pod-login: the home folder is not known")
		os.Exit(exitFailed)
	}
	env := env{home: home, dataHome: os.Getenv("XDG_DATA_HOME"), now: time.Now, run: runOpenCode}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, env))
}

func run(args []string, in io.Reader, out io.Writer, e env) int {
	switch {
	case len(args) == 0:
		return receive(in, out, e)
	case len(args) == 1 && args[0] == "--version":
		fmt.Fprintln(out, versionLine())
		return 0
	case len(args) == 2 && args[0] == "has":
		return has(args[1], out, e)
	case len(args) == 1 && args[0] == "prepare-opencode":
		if err := prepareOpenCode(e); err != nil {
			fmt.Fprintf(out, "pod-login: %v\n", err)
			return exitFailed
		}
		fmt.Fprintln(out, "opencode: database ready")
		return 0
	}
	fmt.Fprintln(out, usage)
	return exitUsage
}

// parsePayload takes exactly one JSON object; anything else is refused without echoing it.
func parsePayload(in io.Reader) (map[string]any, error) {
	data, err := io.ReadAll(io.LimitReader(in, maxInput))
	if err != nil {
		return nil, errors.New("the input could not be read")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var object map[string]any
	if dec.Decode(&object) != nil || object == nil || dec.More() {
		return nil, errors.New("the input is not one JSON object")
	}
	return object, nil
}

func receive(in io.Reader, out io.Writer, e env) int {
	object, err := parsePayload(in)
	if err != nil {
		fmt.Fprintf(out, "pod-login: %v\n", err)
		return exitUsage
	}
	access, _ := object["access"].(string)
	if access == "" {
		fmt.Fprintln(out, "pod-login: the input has no token")
		return exitFailed
	}
	// A store that does not exist yet is not a failed renewal: the pod or target makes it, and the next push fills it.
	line, err := writeOpenCode(e, access)
	code := 0
	if err != nil {
		line = storeFailure("opencode", err)
		if !errors.Is(err, errNoDatabase) {
			code = exitFailed
		}
	}
	fmt.Fprintln(out, line)
	return code
}

// refusal is a store left as it was, in words that never hold a value.
type refusal string

var errNoDatabase = refusal("opencode: no database yet")

func (r refusal) Error() string { return string(r) }

// storeFailure words a failed store: a refusal's own words, else the kind of error only (an error from a driver or the
// file system could carry a value).
func storeFailure(store string, err error) string {
	var r refusal
	if errors.As(err, &r) {
		return string(r)
	}
	return fmt.Sprintf("%s: could not be written (%T)", store, err)
}

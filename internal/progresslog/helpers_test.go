package progresslog

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for the two programs the package starts: gitleaks (its first argument is "stdin")
// and cistore (its first is "progress"), when PROGRESSLOG_FAKE is set. A real start, so the arguments are the real ones.
func TestMain(m *testing.M) {
	if os.Getenv("PROGRESSLOG_FAKE") == "" {
		os.Exit(m.Run())
	}
	switch os.Args[1] {
	case "stdin":
		os.Exit(fakeGitleaks(os.Args[2:]))
	case "progress":
		os.Exit(fakeCistore(os.Args[2:]))
	}
	os.Exit(99)
}

var fakeSecret = regexp.MustCompile(`AKIAFAKE[A-Z0-9]+`)

// fakeGitleaks finds every AKIAFAKE... word. FAKE_GITLEAKS=fail makes it fail, =garbled makes it report a finding it cannot show, =empty-secret and =unfound-secret one with nothing to remove.
func fakeGitleaks(args []string) int {
	want := "--no-banner --ignore-gitleaks-allow --report-format json --report-path - --exit-code 2"
	if strings.Join(args, " ") != want {
		return 98
	}
	text, _ := io.ReadAll(os.Stdin)
	switch os.Getenv("FAKE_GITLEAKS") {
	case "fail":
		return 1
	case "garbled":
		fmt.Print("not json")
		return 2
	case "empty-secret":
		fmt.Print(`[{"Secret":""}]`)
		return 2
	case "unfound-secret":
		fmt.Print(`[{"Secret":"not in the text"}]`)
		return 2
	}
	found := fakeSecret.FindAllString(string(text), -1)
	if len(found) == 0 {
		return 0
	}
	fmt.Print("[")
	for i, f := range found {
		fmt.Printf("%s{\"Secret\":%q}", map[bool]string{true: ",", false: ""}[i > 0], f)
	}
	fmt.Print("]")
	return 2
}

// fakeCistore logs the file's name and body to FAKE_LOG and exits with the code FAKE_CODES gives that file ("name=3,name=1").
func fakeCistore(args []string) int {
	if len(args) != 3 || args[1] != "--token-file" {
		return 98
	}
	body, _ := os.ReadFile(args[0])
	name := args[0][strings.LastIndexAny(args[0], `/\`)+1:]
	f, _ := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintf(f, "%s\t%s\n", name, body)
	f.Close()
	for _, kv := range strings.Split(os.Getenv("FAKE_CODES"), ",") {
		if n, code, ok := strings.Cut(kv, "="); ok && n == name {
			var c int
			fmt.Sscan(code, &c)
			return c
		}
	}
	return 0
}

// fakeProgramsOn makes the test binary the gitleaks and cistore of the run.
func fakeProgramsOn(t *testing.T) {
	t.Helper()
	t.Setenv("PROGRESSLOG_FAKE", "1")
}

// clean is a scanner that finds nothing.
type clean struct{}

func (clean) Scan(_ context.Context, text string) (string, int, error) { return text, 0, nil }

// memSink is a Sink in memory.
type memSink map[string]string

func (m memSink) PutNew(_ context.Context, key, text string) (bool, error) {
	if _, taken := m[key]; taken {
		return false, nil
	}
	m[key] = text
	return true, nil
}

func env(pairs ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return func(k string) string { return m[k] }
}

// writerFor is a Writer on a branch wip/demo-1-sample at a fixed head, the clock at one instant, the random part from rands.
func writerFor(sink Sink, scanner Scanner, getenv func(string) string, rands ...string) Writer {
	return Writer{Sink: sink, Scanner: scanner, Getenv: getenv, Pid: 1,
		Git: func(_ string, args ...string) string {
			if args[0] == "branch" {
				return "wip/demo-1-sample"
			}
			return "83bb9ad791b8"
		},
		NowMS: func() int64 { return 1797178599972 },
		Rand: func() string {
			r := rands[0]
			if len(rands) > 1 {
				rands = rands[1:]
			}
			return r
		}}
}

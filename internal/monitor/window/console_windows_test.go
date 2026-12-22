//go:build windows

package window

import (
	"os"
	"testing"
)

// Claim: output that was redirected (as under `go test`, and for a button's log) is never replaced by the console's.
func TestJoinConsoleLeavesRedirectedOutputAlone(t *testing.T) {
	out, errs := os.Stdout, os.Stderr
	JoinConsole()
	if os.Stdout != out || os.Stderr != errs {
		t.Fatal("JoinConsole replaced a redirected stream")
	}
}

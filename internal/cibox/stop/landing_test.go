package stop

import "testing"

// The box's answer to "is a landing running": a pull request under test, the daemon's note, a line that cannot be read are a landing; a suite or a pod
// job alone, or nothing, is not; anything but pgrep's 0 and 1 is not an answer.
func TestReadLanding(t *testing.T) {
	for _, c := range []struct {
		name   string
		code   int
		output string
		want   landing
	}{
		{"nothing runs", 1, "", landingIdle},
		{"a pull request under test", 0, "812 /usr/local/bin/landing test --dir /srv/box\n", landingRunning},
		{"only a suite job", 0, "812 /usr/local/bin/landing suite --dir /srv/box\n", landingIdle},
		{"a suite and a pull request", 0, "812 landing suite\n813 landing test\n", landingRunning},
		{"a pod job only", 0, "9 landing pod --x\n", landingIdle},
		{"the daemon's note", 1, "LANDING-NOTE-PRESENT\n", landingRunning},
		{"a match it cannot read", 0, "garbage\n", landingRunning},
		{"ssh failed", 255, "", landingUnknown},
	} {
		if got := readLanding(c.code, c.output); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

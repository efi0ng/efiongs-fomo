package sshopt_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

// The system's ssh reads each path back whole: `ssh -G` prints the value it parsed. Two spaces in a row show the split, since
// ssh prints the parts of a split value with one space between them.
func TestSSHReadsTheWholePathBack(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("ssh is not installed here")
	}
	for _, path := range []string{"/plain/known_hosts", "C:/plain/known_hosts", "/Application  Support/known_hosts", "/it's  here/known_hosts", "/a  #b/known_hosts", "C:/Project#1/known_hosts"} {
		for _, option := range []string{sshopt.KnownHosts(path), sshopt.ForWindowsPaste(sshopt.KnownHosts(path))} {
			out, err := exec.Command(ssh, "-G", "-F", "none", "-o", option, "host.invalid").CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", option, err, out)
			}
			if !strings.Contains(strings.ReplaceAll(string(out), "\r", ""), "\nuserknownhostsfile "+path+"\n") {
				t.Errorf("ssh did not read %q back from %q", path, option)
			}
		}
	}
}

// A path with no space stays bare.
func TestOnlyAPathThatNeedsQuotesGetsThem(t *testing.T) {
	for path, want := range map[string]string{
		"C:/Users/me/known_hosts":     `UserKnownHostsFile=C:/Users/me/known_hosts`,
		"C:/Project#1/known_hosts":    `UserKnownHostsFile=C:/Project#1/known_hosts`,
		"/Application Support/known":  `UserKnownHostsFile="/Application Support/known"`,
		`/say "x"/known`:              `UserKnownHostsFile="/say \"x\"/known"`,
		`/back\slash and space/known`: `UserKnownHostsFile="/back\\slash and space/known"`,
	} {
		if got := sshopt.KnownHosts(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

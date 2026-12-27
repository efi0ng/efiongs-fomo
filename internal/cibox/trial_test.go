package cibox_test

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// A trial name is the trial prefix and up to the limit of lower-case letters or digits, so no trial name is ever the live box's.
func TestATrialNameCanNeverBeTheLiveBoxs(t *testing.T) {
	trial := boxtest.Central(t).Trial
	for name, ok := range map[string]bool{"factory-trial-a1": true, "factory-trial-abcdefghijkl": true, "factory-trial-abcdefghijklm": false, "factory-trial-": false,
		"factory-trial-A": false, "example-factory": false, "factory-trial-a-b": false, "xfactory-trial-a": false} {
		if got := trial.Refusal(name) == ""; got != ok {
			t.Errorf("%q: trial %v, want %v", name, got, ok)
		}
	}
	if want := "'example-factory' is not a trial name: use factory-trial- and up to 12 letters or digits"; trial.Refusal("example-factory") != want {
		t.Errorf("refusal %q", trial.Refusal("example-factory"))
	}
}

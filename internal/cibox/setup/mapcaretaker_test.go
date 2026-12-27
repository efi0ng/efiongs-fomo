package setup_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// A box file that lists the audit's job has the pinned audit program, or the set-up fails before the job file is written: the job would name a program the box lacks.
func TestABoxListingTheAuditsJobFailsWithoutThePinnedProgram(t *testing.T) {
	w := centralWorld(t, centralText()) // its first product has a map caretaker
	w.started(t)
	delete(w.fetch.Programs, "map-caretaker")
	err := w.run(setup.Options{})
	if err == nil || !strings.Contains(err.Error(), "map-caretaker") {
		t.Fatalf("the set-up went on without the audit program: %v", err)
	}
	if text := w.host.Text(jobConfig); strings.Contains(text, "map-caretaker") {
		t.Errorf("the job file names the audit though its program is missing:\n%s", text)
	}
}

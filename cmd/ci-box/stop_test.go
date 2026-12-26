package main

import (
	"bytes"
	"strings"
	"testing"
)

// A word that stop does not take is a bad command line, refused before any key is read or any call made.
func TestStopTakesOnlyItsFlags(t *testing.T) {
	var out, errs bytes.Buffer
	code := run([]string{"stop", "--wait", "now"}, &out, &errs)
	if code != exitUsage || !strings.Contains(errs.String(), "stop takes only --wait, --force, --product, --name, --box and --config") || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
}

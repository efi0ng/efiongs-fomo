package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
)

// With --json a kept pod is named on stdout with the failure; without it nothing is printed there; the error is returned
// either way, so the exit and stderr are as before.
func TestAKeptPodIsNamedInJSON(t *testing.T) {
	pod := upOut{Up: devpod.Up{Name: "pod-1"}, SSH: "ssh x"}
	fail := errors.New("the pod pod-1 is up but no session was started")
	var out bytes.Buffer
	if err := keptResult(&out, true, pod, fail); err != fail {
		t.Fatalf("error %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got["name"] != "pod-1" || got["ssh"] != "ssh x" || got["error"] != fail.Error() {
		t.Errorf("stdout %q: %v", out.String(), err)
	}
	out.Reset()
	if err := keptResult(&out, false, pod, fail); err != fail || out.Len() != 0 {
		t.Errorf("plain: %v, %q", err, out.String())
	}
}

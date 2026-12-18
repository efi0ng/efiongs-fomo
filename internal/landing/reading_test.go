package landing

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

const (
	pinSuite   = "v0.20990101.0"
	pinPodName = "pod-check-linux-amd64"
	pinPodSHA  = "f9beac145f4b15becd0ffaaa313c5dd4a8ad5b5da7bb2da1444d36b23a21ede1"
)

// pinnedReading is the reading command for a release pinRelease made.
var pinnedReading = readingCommand(podCheckPath, launcher.Default().AssetURL(pinSuite, pinPodName), pinPodSHA, 0)

// pinRelease is an installed release whose package pins pinSuite's pod-check.
func pinRelease(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	pin := filepath.Join(dir, filepath.FromSlash(launcher.PinFile))
	text := `{"suite": "` + pinSuite + `", "tools": {"pod-check": {"version": "0.1.5", "files": {"linux-amd64": {"name": "` + pinPodName + `", "sha256": "` + pinPodSHA + `"}}}}}`
	if err := os.MkdirAll(filepath.Dir(pin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pin, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Claim: with no reading_command the pod is read with the release's pinned pod-check, from its release address and
// checked by its sha-256; reading_command, when set, is used as it is; a release that pins no pod-check is refused.
func TestTheReadingIsTheReleasesPinnedPodCheck(t *testing.T) {
	got, err := Env{Release: pinRelease(t)}.Reading()
	if err != nil || got != pinnedReading {
		t.Fatalf("reading %q, %v; want %q", got, err, pinnedReading)
	}
	for _, want := range []string{launcher.Releases + "/download/" + pinSuite + "/" + pinPodName, pinPodSHA, "'" + podCheckPath + "' reading"} {
		if !strings.Contains(got, want) {
			t.Errorf("reading %q lacks %q", got, want)
		}
	}
	if got, err := (Env{Release: t.TempDir(), Settings: Settings{ReadingCommand: "my-reading", SuiteWorkers: 12}}).Reading(); err != nil || got != "my-reading" {
		t.Errorf("the table's reading_command gave %q, %v", got, err)
	}
	if _, err := (Env{Release: t.TempDir()}).Reading(); err == nil || !strings.Contains(err.Error(), "pins no pod-check") {
		t.Errorf("a release with no pin gave %v", err)
	}
}

// Claim: with suite_workers set, the pinned pod-check reads the pod with at most that many workers.
func TestThePinnedReadingLoadsAtMostTheSuitesWorkers(t *testing.T) {
	got, err := Env{Release: pinRelease(t), Settings: Settings{SuiteWorkers: 12}}.Reading()
	if want := "'" + podCheckPath + "' reading --max-workers 12"; err != nil || !strings.HasSuffix(got, want) {
		t.Fatalf("reading %q, %v; want it to end %q", got, err, want)
	}
}

// Claim: on a pod that has no pod-check, the reading command fetches the pinned one, checks its sha-256 and reads; it
// fetches it once; a download with another sha-256 is neither run nor kept.
func TestTheReadingCommandPutsThePinnedPodCheckOnAPodThatHasNone(t *testing.T) {
	needSh(t)
	for _, tool := range []string{"curl", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the pod's %s is not here: %v", tool, err)
		}
	}
	binary := "#!/bin/sh\n[ \"$1\" = reading ] && echo '" + readingText + "'\n"
	var fetched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fetched.Add(1); w.Write([]byte(binary)) }))
	defer srv.Close()
	pod := t.TempDir()
	onPod := func(command string) (string, error) {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = pod
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := onPod("pod-check reading"); err == nil {
		t.Fatalf("the pod already has a pod-check: %s", out)
	}

	file := filepath.Join(pod, "work", "bin", "pod-check")
	command := readingCommand(file, srv.URL+"/"+pinPodName, hashOf(binary), 0)
	for range 2 {
		if out, err := onPod(command); err != nil || strings.TrimSpace(out) != readingText {
			t.Fatalf("reading: %v\n%s", err, out)
		}
	}
	if fetched.Load() != 1 {
		t.Errorf("pod-check was fetched %d times, want once", fetched.Load())
	}

	other := filepath.Join(pod, "other", "pod-check")
	if out, err := onPod(readingCommand(other, srv.URL+"/"+pinPodName, pinPodSHA, 0)); err == nil || strings.Contains(out, readingText) {
		t.Errorf("a download with another sha-256 was run: %v\n%s", err, out)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(other), "*")); len(left) != 0 {
		t.Errorf("a download with another sha-256 was kept: %v", left)
	}
}

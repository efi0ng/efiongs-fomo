package podfeed

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	devconfig "github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

const madeUp = "MADE-UP-ACCESS-TOKEN-ONLY-IN-TESTS"

var at = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

type call struct {
	timeout time.Duration
	input   string
	argv    []string
}

// feeder is a Feeder on a new folder whose ssh is a stand-in that records what it was given and answers with answer(pod address).
type feeder struct {
	*Feeder
	mu    sync.Mutex
	calls []call
	logs  []string
	life  time.Duration
}

func newFeeder(t *testing.T, answer func(address string) (int, string)) *feeder {
	f := &feeder{}
	f.Feeder = &Feeder{Dir: t.TempDir(), Now: func() time.Time { return at },
		Token: func(life time.Duration) (string, error) { f.life = life; return madeUp, nil },
		Pool:  func() ([]string, bool) { return nil, false },
		Log:   func(line string) { f.mu.Lock(); f.logs = append(f.logs, line); f.mu.Unlock() },
		Run: func(timeout time.Duration, input, name string, args ...string) (int, string) {
			f.mu.Lock()
			f.calls = append(f.calls, call{timeout, input, append([]string{name}, args...)})
			f.mu.Unlock()
			for _, arg := range args {
				if _, address, found := strings.Cut(arg, "@"); found {
					return answer(address)
				}
			}
			return -1, "no address"
		}}
	return f
}

func (f *feeder) record(t *testing.T, name, address, harness string, age time.Duration) string {
	t.Helper()
	data, _ := json.Marshal(Record{Name: name, Address: address, Port: 22, User: "agent", Harness: harness, KeyFile: filepath.Join(f.Dir, "dev_pod_ssh_key"), Receiver: madeUpReceiver})
	path := filepath.Join(f.Dir, recordPrefix+name+recordSuffix)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at.Add(-age), at.Add(-age)); err != nil {
		t.Fatal(err)
	}
	return path
}

const madeUpReceiver = "/made/up/pod-login"

func ok(string) (int, string) { return 0, "pi: written" }

func TestARecordIsFedWhateverItsHarnessSays(t *testing.T) {
	f := newFeeder(t, ok)
	for i, harness := range []string{"pi", "opencode", "a-future-harness", ""} {
		f.record(t, fmt.Sprintf("sample-dev-%d", i), fmt.Sprintf("192.0.2.%d", i+1), harness, time.Hour)
	}
	f.Round()
	got := map[string]bool{}
	for _, c := range f.calls {
		var in struct{ Harness string }
		_ = json.Unmarshal([]byte(c.input), &in)
		got[in.Harness] = true
	}
	if len(f.calls) != 4 || len(got) != 4 {
		t.Errorf("every record is fed with its own value: %d pushes, values %v", len(f.calls), got)
	}
}

func TestTwoPodsAreFedAFreshTokenOnStandardInputOnly(t *testing.T) {
	f := newFeeder(t, ok)
	f.record(t, "sample-dev-a", "192.0.2.1", "pi", time.Hour)
	f.record(t, "sample-dev-b", "192.0.2.2", "opencode", time.Hour)
	f.Round()
	if f.life != MinLife || MinLife != 45*time.Minute {
		t.Errorf("a token with %s left was asked for, not 45 minutes", f.life)
	}
	if len(f.calls) != 2 {
		t.Fatalf("two pods, %d pushes", len(f.calls))
	}
	for _, c := range f.calls {
		for _, arg := range c.argv {
			if strings.Contains(arg, madeUp) {
				t.Errorf("the token is in the ssh argument %q", arg)
			}
		}
		var in struct{ Harness, Access string }
		if json.Unmarshal([]byte(c.input), &in) != nil || in.Access != madeUp || !strings.HasSuffix(c.input, "\n") || strings.Count(c.input, "\n") != 1 || c.timeout != 90*time.Second {
			t.Errorf("the input is one JSON line with the token, 90 s: %q %s", c.input, c.timeout)
		}
	}
	a := f.calls[0].argv
	if a[0] != "ssh" || a[len(a)-1] != madeUpReceiver || !strings.Contains(strings.Join(a, " "), "-o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=") ||
		!strings.Contains(strings.Join(a, " "), "dev_pod_known_hosts") {
		t.Errorf("the ssh line of the Factory's dev-pod: %v", a)
	}
	if len(f.logs) != 0 {
		t.Errorf("a push that works logs nothing: %v", f.logs)
	}
}

func TestTheRecordTheFactorysDevPodWritesIsTheRecordTheFeederReads(t *testing.T) {
	f := newFeeder(t, ok)
	key := filepath.Join(f.Dir, "dev_pod_ssh_key")
	written := devpod.FeedRecord{Name: "sample-dev-ab12cd34", Address: "192.0.2.1", Port: 22, User: "agent", Harness: "claude", KeyFile: key,
		KnownHosts: filepath.Join(f.Dir, "known"), Receiver: madeUpReceiver}
	if err := devpod.WriteFeed(devconfig.Config{FeedDir: f.Dir}, written); err != nil {
		t.Fatal(err)
	}
	r, err := ReadRecord(f.Dir, written.Name)
	if err != nil || r.Harness != "opencode" || r.Port != 22 || r.Receiver != madeUpReceiver || r.KnownHosts != written.KnownHosts || r.Local {
		t.Errorf("the record the dev-pod wrote reads as %+v %v", r, err)
	}
	f.Round()
	if len(f.calls) != 1 || f.calls[0].argv[len(f.calls[0].argv)-1] != madeUpReceiver {
		t.Errorf("the feeder pushed %v", f.calls)
	}
}

// A Mac keeps the known-hosts file under "Application Support": ssh would split the bare path at the space.
func TestAKnownHostsPathWithASpaceIsOneFileToSSH(t *testing.T) {
	args := Record{Address: "192.0.2.1", Port: 22, User: "agent", KeyFile: "/k", KnownHosts: "/Application Support/known"}.SSHArgs("true")
	if !slices.Contains(args, `UserKnownHostsFile="/Application Support/known"`) || !slices.Contains(args, "StrictHostKeyChecking=yes") {
		t.Errorf("the ssh arguments: %q", args)
	}
}

func TestARecordWithoutItsReceiverCommandIsSkippedAndLoggedOnce(t *testing.T) {
	f := newFeeder(t, ok)
	path := f.record(t, "sample-dev-old", "192.0.2.1", "pi", time.Hour)
	data, _ := os.ReadFile(path)
	var fields map[string]any
	_ = json.Unmarshal(data, &fields)
	delete(fields, "receiver")
	data, _ = json.Marshal(fields)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.Round()
	f.Round()
	if len(f.calls) != 0 || len(f.logs) != 1 || !strings.Contains(f.logs[0], "receiver") {
		t.Errorf("no push, one line: %d pushes, %v", len(f.calls), f.logs)
	}
}

func TestAPodThatDoesNotAnswerHoldsUpNoOtherAndAFailedPushIsTriedAgainAtTheNextRound(t *testing.T) {
	stuck, released, fedB := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var first, firstB sync.Once
	f := newFeeder(t, func(address string) (int, string) {
		if address == "192.0.2.1" {
			failed := false
			first.Do(func() { // the first push never answers until the test lets it go
				close(stuck)
				<-released
				failed = true
			})
			if failed {
				return -1, "no end within 1m30s"
			}
		} else {
			firstB.Do(func() { close(fedB) })
		}
		return 0, "pi: written"
	})
	f.record(t, "sample-dev-a", "192.0.2.1", "pi", time.Hour)
	f.record(t, "sample-dev-b", "192.0.2.2", "pi", time.Hour)
	done := make(chan struct{})
	go func() { f.Round(); close(done) }()
	select {
	case <-stuck:
	case <-time.After(10 * time.Second):
		t.Fatal("the first pod was never pushed to")
	}
	select {
	case <-fedB: // the other pod was fed while the first still waits
	case <-time.After(10 * time.Second):
		t.Fatal("the pod that answers waits for the one that does not")
	}
	close(released)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the round does not end")
	}
	if len(f.logs) != 1 || !strings.Contains(f.logs[0], "sample-dev-a") || !strings.Contains(f.logs[0], "no end within") {
		t.Errorf("the failure is logged once, by pod: %v", f.logs)
	}
	f.Round() // the next round: the pod that failed is fed again, a pod that answers now logs nothing
	if len(f.calls) != 4 || len(f.logs) != 1 {
		t.Errorf("both pods are pushed to again: %d pushes, %v", len(f.calls), f.logs)
	}
}

func TestAFailureNeverCarriesTheTokenAndNoTokenMeansNoPush(t *testing.T) {
	f := newFeeder(t, func(string) (int, string) { return 1, "pod-login: refused " + madeUp })
	f.record(t, "sample-dev-a", "192.0.2.1", "pi", time.Hour)
	f.Round()
	if len(f.logs) != 1 || strings.Contains(f.logs[0], madeUp) || !strings.Contains(f.logs[0], "<token>") {
		t.Errorf("the failure's words: %v", f.logs)
	}
	f.Token = func(time.Duration) (string, error) { return "", errors.New("the ChatGPT login needs a sign-in") }
	before := len(f.calls)
	f.Round()
	if len(f.calls) != before || len(f.logs) != 2 {
		t.Errorf("no token, no push, one line: %d pushes, %v", len(f.calls)-before, f.logs)
	}
}

func TestARecordWhosePodHasGoneFromThePoolIsDeletedAndAPoolThatCannotBeReadDeletesNone(t *testing.T) {
	f := newFeeder(t, ok)
	gone := f.record(t, "sample-dev-gone", "192.0.2.1", "pi", time.Hour)
	kept := f.record(t, "sample-dev-kept", "192.0.2.2", "pi", time.Hour)
	young := f.record(t, "sample-dev-young", "192.0.2.3", "pi", time.Minute) // not in the list yet: the monitor reads it once a minute
	f.Round()                                                                // the pool could not be read
	for _, p := range []string{gone, kept, young} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("an unreadable pool deleted %s", filepath.Base(p))
		}
	}
	f.Pool = func() ([]string, bool) { return []string{"sample-dev-kept"}, true }
	f.calls = nil
	f.Round()
	if _, err := os.Stat(gone); err == nil {
		t.Error("the record of a pod the pool no longer lists stays")
	}
	for _, p := range []string{kept, young} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was deleted", filepath.Base(p))
		}
	}
	if len(f.calls) != 2 {
		t.Errorf("only the pods still there are fed: %d pushes", len(f.calls))
	}
}

func TestTheLocalAccountsRecordsAreKeptWhateverThePoolListsAndFedThroughTheirOwnKnownHosts(t *testing.T) {
	f := newFeeder(t, ok)
	known := filepath.Join(f.Dir, "account_known_hosts")
	for _, harness := range []string{"pi", "opencode"} {
		data, _ := json.Marshal(Record{Name: "account-" + harness, Address: "localhost", Port: 22, User: "account", Harness: harness, KeyFile: filepath.Join(f.Dir, "ssh_key"), Receiver: madeUpReceiver, Local: true, KnownHosts: known})
		path := filepath.Join(f.Dir, recordPrefix+"account-"+harness+recordSuffix)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at.Add(-24*time.Hour), at.Add(-24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	gone := f.record(t, "sample-dev-gone", "192.0.2.1", "pi", 24*time.Hour) // a pod record of the same age, without the field
	f.Pool = func() ([]string, bool) { return []string{"sample-dev-other"}, true }
	f.Round()
	if _, err := os.Stat(gone); err == nil {
		t.Error("a pod's record is still deleted when the pool lacks it")
	}
	for _, harness := range []string{"pi", "opencode"} {
		if _, err := os.Stat(filepath.Join(f.Dir, recordPrefix+"account-"+harness+recordSuffix)); err != nil {
			t.Errorf("the local record of %s was deleted for the pool", harness)
		}
	}
	if len(f.calls) != 2 {
		t.Fatalf("the two local records are fed and the pod's is not: %d pushes", len(f.calls))
	}
	seen := map[string]bool{}
	for _, c := range f.calls {
		var in struct{ Harness, Access string }
		_ = json.Unmarshal([]byte(c.input), &in)
		seen[in.Harness] = in.Access == madeUp
		joined := strings.Join(c.argv, " ")
		if !strings.Contains(joined, "UserKnownHostsFile="+filepath.ToSlash(known)) || strings.Contains(joined, "dev_pod_known_hosts") || strings.Contains(joined, madeUp) {
			t.Errorf("the renewal uses the record's own known-hosts file and no token in an argument: %v", c.argv)
		}
	}
	if !seen["pi"] || !seen["opencode"] {
		t.Errorf("both harnesses are fed: %v", seen)
	}
}

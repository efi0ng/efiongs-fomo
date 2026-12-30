package words

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// commandLogs is the activity source's reading of these command logs, as a window just opened reads them; the pids of
// running are alive.
func commandLogs(t *testing.T, running map[int]bool, logs ...string) sources.Result {
	t.Helper()
	files := fstest.MapFS{}
	for i, text := range logs {
		files[[]string{"20261204-101500-000.log", "20261204-102000-000.log"}[i]] = &fstest.MapFile{Data: []byte(text), ModTime: now}
	}
	a, err := sources.ReadActivity([]sources.LogDir{{FS: files}}, func(pid int) bool { return running[pid] }, now)
	if err != nil {
		t.Fatal(err)
	}
	return ok("activity", "Last command", a)
}

// From the start's line that the central Droplet is ready until the Start ends, the Droplet's Stop is the usual one,
// never the one that ends the Start and destroys a Droplet that may be landing, the words say what the Start is doing,
// and no product box is called down or silent.
func TestAStartOnItsProductBoxesLeavesTheDropletsUsualStopAndNeverForcesOne(t *testing.T) {
	const box, words = "sample-acme", "Refreshing the product boxes…"
	const central = "# {\"action\": \"start:droplet\", \"title\": \"Start on the Droplet\"}\n# pid 1\ncreating s-4vcpu-8gb in fra1\n"
	const ready = central + "box ready: ssh root@100.64.0.7\n" + cibox.ProductBoxesLine + "\nproduct box sample-acme\n"
	stop := "# {\"action\": \"stop_after:droplet\", \"title\": \"Stop after this run\"}\n# pid 2\n"
	starting := map[int]bool{1: true}
	young := ok("droplet", "Droplet sample-ci", boxUpSince(200*time.Second))
	down := ok("droplet", "Droplet sample-ci", sources.Droplet{})
	unasked := pending("droplet_merge", "Droplet merge run")
	silentDaemon := ok("droplet_merge", "Droplet merge run", sources.DropletMerge{})
	for _, c := range []struct {
		name     string
		droplet  sources.Result
		merge    sources.Result
		activity sources.Result
		offers   string
		note     string
		line     string // the command's line under the warnings
	}{
		{"the central part", dropletUp, silentDaemon, commandLogs(t, starting, central), "stop_start:droplet", "The Droplet is starting… not ready yet", "Starting the Droplet…"},
		{"landing", young, mergingOn(5, ""), commandLogs(t, starting, ready), "stop_after:droplet stop_now:droplet", words, words},
		{"idle", young, dropletIdle(), commandLogs(t, starting, ready), "stop:droplet", words, words},
		{"the merge run not asked yet", young, unasked, commandLogs(t, starting, ready), "stop:droplet", words, words},
		{"the daemon not answering", young, silentDaemon, commandLogs(t, starting, ready), "stop:droplet", words, words},
		{"a Stop running over the Start", dropletUp, mergingOn(5, ""), commandLogs(t, map[int]bool{1: true, 2: true}, ready, stop), "stop_now:droplet",
			"Stopping the Droplet…", "Stopping the Droplet after this run…"},
		{"stopped, the Start still on the boxes", down, silentDaemon, commandLogs(t, starting, ready, stop+"# exit 0\n"), "", "", "The Droplet is stopped"},
	} {
		for _, product := range []sources.Droplet{{}, boxUpSince(5 * time.Hour)} { // one being built, one not yet given its logins
			v := decideBoxes(withBoxFile(box), c.droplet, c.merge, c.activity, productDroplet(box, product), boxReport(answered(nil)))
			if got := offerIDs(v); got != c.offers || v.Merges.Runner.Note != c.note || v.Activity.Text != c.line {
				t.Errorf("%s: offers %q note %q line %q; want %q %q %q", c.name, got, v.Merges.Runner.Note, v.Activity.Text, c.offers, c.note, c.line)
			}
			if len(titles(v)) != 0 {
				t.Errorf("%s: warnings %q", c.name, titles(v))
			}
			boxRow(t, v, box) // shown all along
			first := v.Now.Merging.Rows[0]
			if c.note == words && (strings.Contains(first.Sub, "starting") || v.Now.Merging.Status == "starting") {
				t.Errorf("%s: a Droplet that lands is called starting: %q %+v", c.name, v.Now.Merging.Status, first)
			}
		}
	}

	// The Start over, a box it did not bring back is off and has its own Start, and the line says which part failed.
	v := decideBoxes(withBoxFile(box), dropletUp, dropletIdle(), commandLogs(t, nil, ready+"# exit 1\n"), productDroplet(box, sources.Droplet{}), boxReport(answered(nil)))
	if v.Activity.Text != "Couldn't refresh a product box" || v.Activity.State != "failed" || v.Activity.Log == "" ||
		len(titles(v)) != 0 || v.Merges.Runner.Note != "" || offerIDs(v) != "start:box:sample-acme stop:droplet" {
		t.Errorf("after a failed Start: %+v %q %q", v.Activity, titles(v), offerIDs(v))
	}

	// A box the Start gave its logins last has not had a minute to send: it is not silent until a reading is overdue.
	ended := commandLogs(t, nil, ready+"# exit 0\n")
	for age, want := range map[time.Duration][]string{0: nil, 3 * time.Minute: {"No health reading from " + box + "."}} {
		a := ended.Value.(sources.Activity)
		a.Age, a.Ended = age, slices.Clone(a.Ended)
		a.Ended[0].Age = age
		v = decideBoxes(withBoxFile(box), dropletUp, dropletIdle(), ok("activity", "Last command", a), productDroplet(box, boxUpSince(5*time.Hour)), boxReport(answered(nil)))
		if !reflect.DeepEqual(titles(v), want) {
			t.Errorf("%v after the Start: warnings %q, want %q", age, titles(v), want)
		}
	}

	// Another box's Start pressed right after keeps the grace for the boxes the central Start gave their logins.
	both := commandLogs(t, map[int]bool{3: true}, ready+"# exit 0\n", "# {\"action\": \"start:box:sample-beta\", \"title\": \"Start\"}\n# pid 3\n")
	v = decideBoxes(withBoxFile(box, "sample-beta"), dropletUp, dropletIdle(), both, productDroplet(box, boxUpSince(5*time.Hour)),
		productDroplet("sample-beta", sources.Droplet{}), boxReport(answered(nil)))
	if len(titles(v)) != 0 {
		t.Errorf("another box's Start right after the Start: warnings %q", titles(v))
	}
}

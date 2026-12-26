package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
)

func (e *env) boxLogin(box string) *nats.Conn {
	e.t.Helper()
	return e.login(filepath.Join(brokerconf.BoxDir, box, brokerconf.DriverCred))
}

// answer is the whole cistore.reports answer, as the monitor gets it, and its size.
func (e *env) answer() (reportsReply, []byte) {
	e.t.Helper()
	msg, err := e.login(brokerconf.MonitorCred).Request(subjectReports, []byte(`{"v":1}`), 5*time.Second)
	if err != nil {
		e.t.Fatalf("the monitor's reports: %v", err)
	}
	var r reportsReply
	if json.Unmarshal(msg.Data, &r) != nil || !r.OK || r.Boxes == nil {
		e.t.Fatalf("the monitor's reports: %s", msg.Data)
	}
	return r, msg.Data
}

func aReading(at int64, total int) string {
	return fmt.Sprintf(`{"t": %d, "mem_total_mb": %d, "mem_available_mb": 10, "swap_total_mb": 20, "swap_free_mb": 5, "load1": 0.52, "cpus": 2, `+
		`"psi_some_avg10": 1.25, "psi_some_avg60": null, "top": [{"name": "runner", "user": "agent", "mb": 9}]}`, at, total)
}

func sendReading(t *testing.T, nc *nats.Conn, subject, data string) reply {
	t.Helper()
	msg, err := nc.Request(subject, []byte(data), 5*time.Second)
	if err != nil {
		t.Fatalf("a reading on %s: %v", subject, err)
	}
	var r reply
	if json.Unmarshal(msg.Data, &r) != nil {
		t.Fatalf("a reading on %s: %s", subject, msg.Data)
	}
	return r
}

// Claim: the reading each kind of box sends with its own files reaches the cistore.reports answer, told apart, a product
// box named "central" included; the field is there before any reading, says how long serve has listened, and a job token
// sends none.
func TestBothKindsOfBoxReachTheReportsAnswer(t *testing.T) {
	e := newEnv(t, "central", "box-a")
	_, data := e.answer()
	if !strings.Contains(string(data), `"boxes":{"listening_s":0,"central":[],"products":{}}`) {
		t.Errorf("with no reading the answer is %s", data)
	}
	job, _ := e.job("j1")
	now := time.Now().Unix()
	for _, subject := range []string{boxreading.SubjectCentral, boxreading.SubjectProduct("box-a")} {
		if _, err := job.Request(subject, []byte(aReading(now, 111)), 300*time.Millisecond); err == nil {
			t.Errorf("a job token's reading on %s was answered", subject)
		}
	}

	mark := filepath.Join(e.dir, "mark")
	write(t, mark, "")
	missing := filepath.Join(e.dir, "none")
	for credentials, box := range map[string]memory.Sender{
		brokerconf.DriverCred: {CentralCopy: mark, ProductCopy: missing},
		filepath.Join(brokerconf.BoxDir, "central", brokerconf.DriverCred): {CentralCopy: missing, ProductCopy: mark},
	} {
		box.Store = filepath.Join(t.TempDir(), "cistore.toml")
		write(t, box.Store, fmt.Sprintf("[broker]\nurl = %q\ndriver_credentials = %q\n", e.srv.ClientURL(), filepath.ToSlash(filepath.Join(e.broker, credentials))))
		total := 100
		if box.ProductCopy == mark {
			total = 200
		}
		if err := box.Send(aReading(now, total)); err != nil {
			t.Fatalf("the send with %s: %v", credentials, err)
		}
	}
	e.clock.advance(90 * time.Second)

	got, data := e.answer()
	if got.Boxes.ListeningS < 90 || len(got.Boxes.Central) != 1 || got.Boxes.Central[0].MemTotalMB != 100 ||
		len(got.Boxes.Products) != 1 || len(got.Boxes.Products["central"]) != 1 || got.Boxes.Products["central"][0].MemTotalMB != 200 {
		t.Errorf("the answer is %s", data)
	}
	want := fmt.Sprintf(`{"t":%d,"mem_total_mb":100,"mem_available_mb":10,"swap_total_mb":20,"swap_free_mb":5,"load1":0.52,"cpus":2,`+
		`"psi_some_avg10":1.25,"psi_some_avg60":null,"top":[{"name":"runner","user":"agent","mb":9}]}`, now)
	if !strings.Contains(string(data), `"central":[`+want+`]`) {
		t.Errorf("the central Droplet's reading is not %s in %s", want, data)
	}
}

// unlimited lets a box send an hour of readings at once.
func unlimited(t *testing.T) {
	old := readingsAMinute
	readingsAMinute = 1 << 20
	t.Cleanup(func() { readingsAMinute = old }) // runs after serve has stopped: it was registered first
}

// Claim: one box sending without end is read only so far in a minute of serve's clock, is logged once for that minute,
// and takes nothing from another box.
func TestOneBoxsMessagesAreReadOnlySoFarInAMinute(t *testing.T) {
	e := newEnv(t, "box-a", "box-b")
	at := e.clock.Now()
	e.clock.advance(at.Truncate(time.Minute).Add(time.Minute).Sub(at)) // a whole minute of serve's clock is ahead
	now := e.clock.Now().Unix()
	nc, subject := e.boxLogin("box-a"), boxreading.SubjectProduct("box-a")
	for i := range readingsAMinute {
		if r := sendReading(t, nc, subject, aReading(now, 100)); !r.OK {
			t.Fatalf("reading %d: %+v", i, r)
		}
	}
	for _, data := range []string{aReading(now, 999), "not a reading", aReading(now, 999)} {
		if msg, err := nc.Request(subject, []byte(data), 300*time.Millisecond); err == nil {
			t.Errorf("past the limit %q was answered: %s", data, msg.Data)
		}
	}
	for other, conn := range map[string]*nats.Conn{boxreading.SubjectCentral: e.driver, boxreading.SubjectProduct("box-b"): e.boxLogin("box-b")} {
		if r := sendReading(t, conn, other, aReading(now, 100)); !r.OK {
			t.Errorf("another box on %s: %+v", other, r)
		}
	}
	if got, data := e.answer(); len(got.Boxes.Products["box-a"]) != 1 || got.Boxes.Products["box-a"][0].MemTotalMB != 100 {
		t.Errorf("a reading past the limit was kept: %s", data)
	}
	said := e.errs.String()
	if strings.Count(said, "readings in a minute on "+subject) != 1 || strings.Contains(said, "reading refused") {
		t.Errorf("logged: %s", said)
	}
	e.clock.advance(time.Minute)
	if r := sendReading(t, nc, subject, aReading(now, 100)); !r.OK {
		t.Errorf("the next minute: %+v", r)
	}
}

// Claim: a hostile reading is refused or bounded before it is kept (size, shape, figures, times, text, processes), what is
// kept is the parsed reading alone, and one box holds one reading a minute of the last hour however many it sends.
func TestAHostileReadingIsBoundedBeforeItIsKept(t *testing.T) {
	unlimited(t)
	e := newEnv(t, "box-a")
	nc, subject := e.boxLogin("box-a"), boxreading.SubjectProduct("box-a")
	now := time.Now().Unix()
	good := aReading(now, 100)
	with := func(old, new string) string { return strings.Replace(good, old, new, 1) }
	for name, data := range map[string]string{
		"over 4 KB":            with(`"top": [`, `"more": "`+strings.Repeat("x", 4096)+`", "top": [`),
		"not JSON":             "mem",
		"an empty object":      "{}",
		"a missing figure":     with(`"cpus": 2, `, ""),
		"a null figure":        with(`"load1": 0.52`, `"load1": null`),
		"a negative figure":    with(`"mem_available_mb": 10`, `"mem_available_mb": -1`),
		"more free than held":  with(`"swap_free_mb": 5`, `"swap_free_mb": 21`),
		"a huge figure":        with(`"mem_total_mb": 100`, `"mem_total_mb": 9000000000000000000`),
		"a huge load":          with(`"load1": 0.52`, `"load1": 1e300`),
		"a huge process":       with(`"mb": 9`, `"mb": 9000000000000`),
		"a pressure over 100":  with(`"psi_some_avg10": 1.25`, `"psi_some_avg10": 101`),
		"over 60 minutes old":  aReading(now-3601, 100),
		"over 2 minutes ahead": aReading(now+180, 100),
	} {
		if r := sendReading(t, nc, subject, data); r.OK {
			t.Errorf("%s was taken", name)
		}
	}
	if got, data := e.answer(); len(got.Boxes.Products) != 0 {
		t.Fatalf("a refused reading was kept: %s", data)
	}

	long := `a\nb\r\u2028\u2029\u001b\u202e\u0000` + strings.Repeat("é", 100)
	process := `{"name": "` + long + `", "user": "` + long + `", "mb": 1, "cmdline": "secret"}`
	hostile := with(`"top": [{"name": "runner", "user": "agent", "mb": 9}]`, `"extra": "secret", "top": [`+strings.Repeat(process+",", 4)+process+`]`)
	if r := sendReading(t, nc, subject, hostile); !r.OK {
		t.Fatalf("a reading with long text: %+v", r)
	}
	got, data := e.answer()
	kept := got.Boxes.Products["box-a"]
	cut := "ab" + strings.Repeat("é", 30)
	if len(kept) != 1 || len(kept[0].Top) != 3 || kept[0].Top[0].Name != cut || kept[0].Top[0].User != cut || strings.Contains(string(data), "secret") {
		t.Errorf("the reading kept is %s", data)
	}

	// Every 10 s over 75 minutes, several to a minute, and then one of the newest minute again that is older.
	for at := now - 75*60; at <= now; at += 10 {
		sendReading(t, nc, subject, aReading(at, 100))
	}
	sendReading(t, nc, subject, aReading(now, 300))
	sendReading(t, nc, subject, aReading(now-now%60, 400))
	got, _ = e.answer()
	kept = got.Boxes.Products["box-a"]
	minutes := map[int64]bool{}
	for i, r := range kept {
		minutes[r.T/60] = true
		if r.T < now-3600 || i > 0 && r.T <= kept[i-1].T {
			t.Errorf("reading %d is out of the hour or out of order: %d", i, r.T)
		}
	}
	newest := kept[len(kept)-1]
	wantNewest := int64(300)
	if now%60 == 0 {
		wantNewest = 400 // the same second: the later arrival
	}
	if len(kept) < 60 || len(kept) > 61 || len(minutes) != len(kept) || newest.T != now || newest.MemTotalMB != wantNewest {
		t.Errorf("%d readings over %d minutes, the newest %+v", len(kept), len(minutes), newest)
	}
	e.clock.advance(2 * time.Hour)
	if got, data := e.answer(); len(got.Boxes.Products) != 0 {
		t.Errorf("an hour-old box is still held: %s", data)
	}
}

// Claim: a full hour of the longest readings from the central Droplet and four product boxes fits in one answer beside
// the pods' reports.
func TestFullHoursOfSeveralBoxesFitBesideThePodsReports(t *testing.T) {
	unlimited(t)
	boxes := []string{"box-a", "box-b", "box-c", "box-d"}
	e := newEnv(t, boxes...)
	const pods = 20
	for i := range pods {
		id := fmt.Sprintf("pod-%d", i)
		nc, _, err := e.jobConn(e.token("dev", id, 0).Token, id)
		if err != nil {
			t.Fatal(err)
		}
		if r := report(t, nc, id, `{"v":1,"kind":"dev","body":"`+strings.Repeat("x", 8000)+`"}`); !r.OK {
			t.Fatalf("a pod's report: %+v", r)
		}
	}
	// "<" is one kept character that takes six bytes in the answer.
	name := strings.Repeat("<", 200)
	process := fmt.Sprintf(`{"name":"%s","user":"%s","mb":1073741824}`, name, name)
	now := time.Now().Unix()
	senders := map[string]*nats.Conn{boxreading.SubjectCentral: e.driver}
	for _, box := range boxes {
		senders[boxreading.SubjectProduct(box)] = e.boxLogin(box)
	}
	for subject, nc := range senders {
		for minute := range 60 {
			data := fmt.Sprintf(`{"t":%d,"mem_total_mb":1073741824,"mem_available_mb":1073741823,"swap_total_mb":1073741824,"swap_free_mb":1073741823,`+
				`"load1":999999.123456789,"cpus":65536,"psi_some_avg10":99.123456789,"psi_some_avg60":99.123456789,"top":[%s,%s,%s]}`,
				now-int64(minute)*59, process, process, process)
			if r := sendReading(t, nc, subject, data); !r.OK {
				t.Fatalf("a reading: %+v", r)
			}
		}
	}
	got, data := e.answer()
	if len(got.Reports) != pods || len(got.Boxes.Central) < 58 || len(got.Boxes.Products) != len(boxes) {
		t.Errorf("%d reports, %d central readings, %d product boxes", len(got.Reports), len(got.Boxes.Central), len(got.Boxes.Products))
	}
	t.Logf("the answer is %d bytes of the broker's %d", len(data), e.driver.MaxPayload())
}

// Claim: on a broker whose config predates the readings (a central Droplet not started since), serve still starts and
// answers its other subjects.
func TestServeAnswersOnABrokerWithoutTheReadingRight(t *testing.T) {
	e := newEnvOn(t, func(conf string) string {
		right := fmt.Sprintf(", %q, %q]", boxreading.SubjectCentral, boxreading.SubjectProducts)
		if strings.Count(conf, right) != 1 {
			t.Fatalf("serve's right to the readings is not in the config once: %s", conf)
		}
		return strings.Replace(conf, right, "]", 1)
	})
	nc, _ := e.job("j1")
	if r := report(t, nc, "j1", goodReport); !r.OK {
		t.Fatalf("report: %+v", r)
	}
	if r := ask(t, e.driver, "cistore.lookup", keyRequest{Key: "ci-logs/runs/j1/a"}); r.Error != "none" {
		t.Errorf("lookup: %+v", r)
	}
	got, data := e.answer()
	if len(got.Reports) != 1 || len(got.Boxes.Central) != 0 {
		t.Errorf("the answer is %s", data)
	}
	if _, err := e.driver.Request(boxreading.SubjectCentral, []byte(aReading(time.Now().Unix(), 1)), 300*time.Millisecond); err == nil {
		t.Error("serve heard a reading it has no right to")
	}
}

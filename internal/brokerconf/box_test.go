package brokerconf_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/needsyou"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// boxBroker is a real broker with the product boxes box-a and box-b, and a connection for each login file asked for.
func boxBroker(t *testing.T) (login func(file string) *nats.Conn) {
	t.Helper()
	dir := t.TempDir()
	if err := brokerconf.Write(dir, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}, nil, "box-a", "box-b"); err != nil {
		t.Fatal(err)
	}
	srv := pooltest.Server(t, filepath.Join(dir, brokerconf.ConfigFile))
	return func(file string) *nats.Conn {
		t.Helper()
		c, err := brokerconf.LoadCredentials(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		return pooltest.Connect(t, srv, nats.UserInfo(c.User, c.Password), nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}))
	}
}

func boxLogin(box, file string) string { return brokerconf.BoxDir + "/" + box + "/" + file }

// unanswered is whether a request on the subject gets no answer: no responder, or a publish the login is refused.
func unanswered(nc *nats.Conn, subject string) bool {
	_, err := nc.Request(subject, []byte(`{"v":1,"id":"a","kind":"x"}`), 300*time.Millisecond)
	return err != nil
}

// silent is whether the subscription hears nothing more.
func silent(sub *nats.Subscription) bool {
	_, err := sub.NextMsg(200 * time.Millisecond)
	return err != nil
}

// Claim: the central job service and each product box's answer their own subjects from their own buckets; the central
// daemon's caller login reaches every one of them and hears each box's stage words and ends; a box's job service login
// publishes those and nothing beside, and reaches no other job service, bucket or event.
func TestEachBoxsJobServiceAnswersOnItsOwnSubjectsAndBucket(t *testing.T) {
	login := boxBroker(t)
	ctx, cancel := context.WithCancel(context.Background())
	var waits []func()
	t.Cleanup(func() {
		cancel()
		for _, wait := range waits {
			wait()
		}
	})
	services := map[string]*nats.Conn{"": login(brokerconf.JobsCred), "box-a": login(boxLogin("box-a", brokerconf.JobsCred)), "box-b": login(boxLogin("box-b", brokerconf.JobsCred))}
	for box, nc := range services {
		js, err := jetstream.New(nc)
		if err != nil {
			t.Fatal(err)
		}
		cfg := jobs.Config{GraceSeconds: 1, LogDir: t.TempDir(), Box: box,
			Kinds: map[string]jobs.Kind{"x": {Command: []string{os.Args[0], "-test.run=^$"}, Dir: ".", TimeLimitSeconds: 60}}}
		m, err := jobs.Open(ctx, jobs.Options{Config: cfg, JS: js})
		if err != nil {
			t.Fatalf("%q could not open its bucket: %v", box, err)
		}
		stop, err := m.Serve(nc)
		if err != nil {
			t.Fatal(err)
		}
		waits = append(waits, func() { stop(); m.Wait() })
	}
	caller := login(brokerconf.CallerCred)
	call := func(nc *nats.Conn, subject string, request any) jobs.Reply {
		t.Helper()
		data, _ := json.Marshal(request)
		msg, err := nc.Request(subject, data, 10*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", subject, err)
		}
		var reply jobs.Reply
		if err := json.Unmarshal(msg.Data, &reply); err != nil || !reply.OK {
			t.Fatalf("%s: %s %v", subject, msg.Data, err)
		}
		return reply
	}
	for box := range services {
		call(caller, jobs.SubjectOn(box, jobs.SubjectStart), jobs.StartIn{V: 1, ID: "on-" + box, Kind: "x"})
	}
	for box := range services {
		if got := call(caller, jobs.SubjectOn(box, jobs.SubjectList), jobs.ListIn{V: 1}).Jobs; len(got) != 1 || got[0].ID != "on-"+box {
			t.Errorf("%q lists %+v", box, got)
		}
	}
	self := login(boxLogin("box-a", brokerconf.CallerCred))
	if got := call(self, jobs.SubjectOn("box-a", jobs.SubjectList), jobs.ListIn{V: 1}).Jobs; len(got) != 1 {
		t.Errorf("the box's own caller lists %+v", got)
	}

	boxA := services["box-a"]
	for _, subject := range append(jobs.ServicesOn("box-b"), jobs.Services...) {
		if !unanswered(boxA, subject) || !unanswered(self, subject) {
			t.Errorf("a box-a login called %s", subject)
		}
	}
	for _, subject := range []string{jobs.SubjectStart, jobs.SubjectStop} {
		if !unanswered(self, jobs.SubjectOn("box-a", subject)) {
			t.Errorf("the box's caller login called %s, not only list", subject)
		}
	}
	js, _ := jetstream.New(boxA)
	for _, bucket := range []string{jobs.BucketOf("box-b"), jobs.Bucket, pool.Bucket, needsyou.Bucket} {
		short, done := context.WithTimeout(ctx, 500*time.Millisecond)
		if _, err := js.KeyValue(short, bucket); err == nil {
			t.Errorf("box-a's job service reached the bucket %s", bucket)
		}
		done()
	}

	// What the central caller hears of both boxes' subjects after box-a's job service tries each.
	heard, err := caller.SubscribeSync("jobs.>")
	if err != nil {
		t.Fatal(err)
	}
	for _, box := range []string{"box-a", "box-b"} {
		for _, subject := range jobs.EventSubjects(box) {
			if _, err := caller.SubscribeSync(subject); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = caller.Flush()
	for _, subject := range []string{jobs.StageSubject("box-b", "1"), jobs.EndSubject("box-b", "1"), jobs.StageSubject("box-a", "1"), jobs.EndSubject("box-a", "1")} {
		_ = boxA.Publish(subject, []byte("w"))
	}
	_ = boxA.Flush()
	for _, want := range []string{"jobs.box-a.stage.1", "jobs.box-a.end.1"} {
		if m, err := heard.NextMsg(2 * time.Second); err != nil || m.Subject != want {
			t.Errorf("the central daemon did not hear %s: %v %v", want, m, err)
		}
	}
	if !silent(heard) {
		t.Error("box-a's job service published another box's event")
	}
	for _, file := range []string{brokerconf.AgentCred, brokerconf.DriverCred, brokerconf.CallerCred} { // only the job service says stages and ends
		nc := login(boxLogin("box-a", file))
		_ = nc.Publish(jobs.EndSubject("box-a", "1"), []byte("w"))
		_ = nc.Flush()
		if !silent(heard) {
			t.Errorf("the box's %s login published an end", file)
		}
	}
}

// Claim: a product box's logins call the pool's lease services, the model login, and serve's token and lookup requests
// and hear the written events, and reach no needs-you, report, listing or job subject beside; and no login of a box hears
// the replies to the central Droplet's own logins or another box's.
func TestAProductBoxsLoginsReachItsPoolAndTokensAndNothingOfOthers(t *testing.T) {
	login := boxBroker(t)
	answer := func(nc *nats.Conn, subjects ...string) {
		for _, s := range subjects {
			if _, err := nc.Subscribe(s, func(m *nats.Msg) { _ = m.Respond([]byte("ok")) }); err != nil {
				t.Fatal(err)
			}
		}
		_ = nc.Flush()
	}
	poolService, needsYou, monitor, serve := login(brokerconf.PoolCred), login(brokerconf.NeedsYouCred), login(brokerconf.MonitorCred), login(brokerconf.ServeCred)
	answer(poolService, pool.Services...)
	answer(needsYou, needsyou.OwnerServices...)
	answer(monitor, modellogin.Subject)
	answer(serve, "cistore.token.request", "cistore.lookup", "cistore.reports")

	boxA := map[string]*nats.Conn{}
	var sniffers []*nats.Subscription
	for _, file := range brokerconf.BoxFiles {
		boxA[file] = login(boxLogin("box-a", file))
		s, err := boxA[file].SubscribeSync("_INBOX.>")
		if err != nil {
			t.Fatal(err)
		}
		sniffers = append(sniffers, s)
		_ = boxA[file].Flush()
	}
	// Others' requests first, so that a heard reply can only be another account's.
	for nc, subject := range map[*nats.Conn]string{
		login(brokerconf.AgentCred): pool.SubjectRequest, login(brokerconf.DriverCred): "cistore.token.request",
		login(boxLogin("box-b", brokerconf.AgentCred)): pool.SubjectRequest, login(boxLogin("box-b", brokerconf.DriverCred)): "cistore.token.request",
	} {
		if unanswered(nc, subject) {
			t.Errorf("%s was not answered", subject)
		}
	}
	for i, s := range sniffers {
		if !silent(s) {
			t.Errorf("box-a's %s heard another login's reply", brokerconf.BoxFiles[i])
		}
		_ = s.Unsubscribe()
	}

	agent, driver := boxA[brokerconf.AgentCred], boxA[brokerconf.DriverCred]
	for _, subject := range []string{pool.SubjectRequest, pool.SubjectRenew, pool.SubjectMine, pool.SubjectRelease, modellogin.Subject} {
		if unanswered(agent, subject) {
			t.Errorf("the box's agent login could not call %s", subject)
		}
	}
	written, err := driver.SubscribeSync("cistore.written.>")
	if err != nil {
		t.Fatal(err)
	}
	_ = driver.Flush()
	for _, subject := range []string{"cistore.token.request", "cistore.lookup"} {
		if unanswered(driver, subject) {
			t.Errorf("the box's driver login could not call %s", subject)
		}
	}
	_ = serve.Publish("cistore.written.a.b", []byte("w"))
	_ = serve.Flush()
	if m, err := written.NextMsg(2 * time.Second); err != nil || m.Subject != "cistore.written.a.b" {
		t.Errorf("the box's driver did not hear written: %v %v", m, err)
	}

	never := append([]string{pool.SubjectList, "cistore.reports"}, needsyou.OwnerServices...)
	never = append(never, needsyou.Subject("pc", "laptop", needsyou.OpPut))
	// The account imports these; only the login that needs each may publish it.
	others := map[string][]string{
		brokerconf.JobsCred:   {pool.SubjectRequest, modellogin.Subject, "cistore.token.request"},
		brokerconf.CallerCred: {pool.SubjectRequest, modellogin.Subject, "cistore.token.request"},
		brokerconf.AgentCred:  {"cistore.token.request", "cistore.lookup"},
		brokerconf.DriverCred: {pool.SubjectRequest, modellogin.Subject},
	}
	for file, nc := range boxA {
		for _, subject := range append(others[file], never...) {
			if !unanswered(nc, subject) {
				t.Errorf("the box's %s login called %s", file, subject)
			}
		}
	}
}

// Claim: a health reading reaches serve only on the subject of the login that sent it: each product box's driver login
// on its own box's, the central driver login on the central Droplet's, and no other login on any.
func TestOnlyABoxsOwnDriverLoginSendsItsReading(t *testing.T) {
	login := boxBroker(t)
	serve := login(brokerconf.ServeCred)
	heard := make(chan string, 100)
	for _, subject := range []string{boxreading.SubjectCentral, boxreading.SubjectProducts} {
		if _, err := serve.Subscribe(subject, func(m *nats.Msg) { heard <- string(m.Data) + " on " + m.Subject }); err != nil {
			t.Fatal(err)
		}
	}
	_ = serve.Flush()
	logins := []string{brokerconf.PoolCred, brokerconf.AgentCred, brokerconf.MonitorCred, brokerconf.DriverCred, brokerconf.JobsCred,
		brokerconf.CallerCred, brokerconf.NeedsYouCred, brokerconf.OwnerCred}
	for _, box := range []string{"box-a", "box-b"} {
		for _, file := range brokerconf.BoxFiles {
			logins = append(logins, boxLogin(box, file))
		}
	}
	for _, file := range logins {
		nc := login(file)
		for _, subject := range []string{boxreading.SubjectCentral, boxreading.SubjectProduct("box-a"), boxreading.SubjectProduct("box-b")} {
			_ = nc.Publish(subject, []byte(file))
		}
		_ = nc.Flush()
	}
	var got []string
	for {
		select {
		case m := <-heard:
			got = append(got, m)
			continue
		case <-time.After(500 * time.Millisecond):
		}
		break
	}
	slices.Sort(got)
	want := []string{
		brokerconf.DriverCred + " on " + boxreading.SubjectCentral,
		boxLogin("box-a", brokerconf.DriverCred) + " on " + boxreading.SubjectProduct("box-a"),
		boxLogin("box-b", brokerconf.DriverCred) + " on " + boxreading.SubjectProduct("box-b"),
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("serve heard\n%q\nwant\n%q", got, want)
	}
}

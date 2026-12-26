package sources

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/nats-io/nats.go"
)

func TestTheBoxesReadingsComeWithTheReportsOnceEachAndTheCentralOnesFillTheHistoryFile(t *testing.T) {
	at := time.Unix(1796000000+30, 0).UTC()
	now := func() time.Time { return at }
	const sent = 1796000000
	// What is sent is not what is written: an extra key and line breaks inside the reading stay out of the file.
	odd := strings.Replace(memoryLine(sent, 700), "{", "{\n \"extra\": \"a\\nb\",\n ", 1)
	answer := func(central ...string) string {
		return `{"ok":true,"reports":[],"boxes":{"listening_s":200,"central":[` + strings.Join(central, ",") + `],"products":{"example-acme":[` +
			memoryLine(sent, 500) + `],"stranger":[` + memoryLine(sent, 1) + `]}}}`
	}
	b := startBroker(t)
	body := answer(memoryLine(sent-3700, 1), memoryLine(sent+600, 1), `{"t":5}`, odd)
	serveReports := func(body *string) {
		sub, err := b.nc.Subscribe(reportsSubject, func(m *nats.Msg) { _ = m.Respond([]byte(*body)) })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sub.Unsubscribe() })
		if err := b.nc.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	serveReports(&body)
	state := t.TempDir()
	open := func() Source {
		return ReportsSource(b.deps(b.login), NewBoxStore([]string{"example-acme"}, state, now))
	}
	source := open()
	read := func(source Source) (BoxReadings, Result) {
		r := ReadSafely(source)
		if r.CantTell {
			return r.Kept.(Reports).Boxes, r
		}
		return r.Value.(Reports).Boxes, r
	}
	got, _ := read(source)
	if !got.Told || got.Listening != 200*time.Second || !got.At.Equal(at) || len(got.Central) != 1 || len(got.Products) != 1 || len(got.Products["example-acme"]) != 1 {
		t.Fatalf("readings %+v", got)
	}
	at = at.Add(time.Minute)
	body = answer(memoryLine(sent, 700), memoryLine(sent+60, 600))
	if got, _ = read(source); len(got.Central) != 2 || len(got.Products["example-acme"]) != 1 {
		t.Errorf("a reading held was added twice: %+v", got)
	}
	// A monitor started again takes the file's readings and writes none of them again.
	if got, _ = read(open()); len(got.Central) != 2 {
		t.Errorf("after a restart: %+v", got)
	}
	file, _ := os.ReadFile(filepath.Join(state, "box-memory.jsonl"))
	lines := strings.Split(strings.TrimSuffix(string(file), "\n"), "\n")
	if len(lines) != 2 || strings.Contains(string(file), "extra") {
		t.Errorf("one line for each central reading, as parsed: %q", file)
	}
	for i, line := range lines {
		if r, ok := ParseMemoryLine(line); !ok || r.T != sent+int64(60*i) {
			t.Errorf("line %d: %q", i, line)
		}
	}
	for name, next := range map[string]string{"no box field": `{"ok":true,"reports":[]}`, "a refused ask": `{"ok":false,"error":"no"}`} {
		body = next
		got, r := read(source)
		if got.Told || len(got.Central) != 2 || len(got.Products["example-acme"]) != 1 {
			t.Errorf("%s keeps what was held and tells nothing new: %+v %+v", name, got, r)
		}
	}
}

// tagged is DigitalOcean, keeping the tag it is asked for.
type tagged struct {
	fakeSizes
	tags *[]string
}

func (c tagged) Droplets(_ context.Context, tag string) ([]cloud.Droplet, error) {
	*c.tags = append(*c.tags, tag)
	return nil, nil
}

type fakeSizes struct{}

func (fakeSizes) Size(context.Context, string) (cloud.Size, error) { return cloud.Size{}, nil }

func TestWithABoxFileNoSSHCallReadsHealthAndEachProductBoxIsFoundByItsNameAsTag(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	boxFile := filepath.Join(dir, "central.toml")
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{boxFile: boxtest.CentralText, machine: "box_file = '" + boxFile + "'\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(path, err)
		}
	}
	central, err := project.Central()
	if err != nil {
		t.Fatal(err)
	}
	box := boxtest.Central(t)
	var products []string
	for _, p := range box.Central.Products {
		products = append(products, p.Box)
	}
	if len(products) == 0 || !slices.Equal(central.ProductBoxes, products) {
		t.Fatalf("the product boxes %q, the box file's %q", central.ProductBoxes, products)
	}
	f := &fakeBox{answers: map[string][2]string{"status --json": {"0", `{"Peer": {"a": {"HostName": "` + central.Name + `", "Online": true, "TailscaleIPs": ["100.64.0.5"]}}}`}}}
	sshReads := func(d Deps) (all []string) {
		f.calls = nil
		for _, s := range Sources(d) {
			all = append(all, s.Source.Name())
			if strings.HasPrefix(s.Source.Name(), "droplet_") || s.Source.Name() == "box_memory" {
				ReadSafely(s.Source)
			}
		}
		return all
	}
	d := Deps{Droplet: central.Name, Central: central, Tailnet: f, SSH: f, Now: time.Now, Secrets: secretsOf(nil)}
	got := sshReads(d)
	if slices.Contains(got, "box_memory") || strings.Contains(strings.Join(f.calls, "\n"), "journalctl") {
		t.Errorf("with a box file health is asked over ssh: %q %q", got, f.calls)
	}
	for _, name := range products {
		if !slices.Contains(got, SourceName(ProductDropletKind, name)) {
			t.Errorf("no reading of %s: %q", name, got)
		}
	}
	// With none, the one-box Droplet keeps its ssh reading and has no product box.
	facts := *central
	facts.Queues, facts.ProductBoxes = nil, nil
	d.Central, d.Projects = nil, []Project{{Facts: project.Facts{Box: &facts}}}
	one := sshReads(d)
	if !slices.Contains(one, "box_memory") || !strings.Contains(strings.Join(f.calls, "\n"), "journalctl") ||
		slices.ContainsFunc(one, func(n string) bool { return strings.HasPrefix(n, ProductDropletKind) }) {
		t.Errorf("one box: %q %q", one, f.calls)
	}
	var tags []string
	source := ProductDropletSource(func() (Cloud, error) { return tagged{tags: &tags}, nil }, products[0], time.Now)
	ReadSafely(source)
	if source.Name() != SourceName(ProductDropletKind, products[0]) || !slices.Equal(tags, []string{products[0]}) {
		t.Errorf("%s asked for %q", source.Name(), tags)
	}
}

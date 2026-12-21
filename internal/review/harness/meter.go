package harness

import (
	"bytes"
	"maps"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// Why a pass's spend cannot be counted, in words a pull request may print: fixed, never a quote of the stream.
const (
	causeUnreadable = "a step's tokens could not be read"
	causeNoPrice    = "the model has no price"
	causeNoStep     = "no step was read"
)

// NoCapPrefix opens the reason a stopped pass gives when its spend could not be counted.
const NoCapPrefix = "the model spend cap could not be applied"

// Meter adds the model's spend over every pass of a run and says when a pass crossed the cap. Spend is the harness's
// own estimate, counted per finished message, so a pass overshoots by at most the message in flight. With a Strict
// Reader the meter prices each step itself when the harness gives no cost, and a pass whose spend it cannot count is
// stopped, so the cap never silently does not apply.
type Meter struct {
	Cap    float64
	Reader Reader      // nil is PI
	Model  string      // what a Strict reader's steps are priced by
	Prices prices.List // what a Strict reader's steps are priced from

	mu       sync.Mutex
	spent    float64
	in, out  int
	seen     bool
	unpriced bool // tokens with no cost: the harness has no price for the model, so the cap cannot apply
	cut      string
	steps    map[string]int // steps read in each pass
	noCap    string         // why a pass's spend could not be counted
	noCapIn  string         // the pass that was stopped for it
	reads    map[string]PassRead
}

// PassRead is the whole spend of one pass as the pod's model-use read it from OpenCode's own database. Final is the
// reading made once the pass had ended; before it the reading is the last of the live ones. It is kept by pass, so a
// run's passes never replace each other's, and it is not counted in the cap: the steps the stream prints are.
type PassRead struct {
	passreading.Reading
	Final bool `json:"final"`
}

// State is what a result says of the meter.
type State struct {
	Cap       float64 `json:"cap_usd"`
	Spent     float64 `json:"spent_usd"`
	Cut       string  `json:"cut,omitempty"` // the pass that was stopped
	Unpriced  bool    `json:"unpriced,omitempty"`
	NoCap     string  `json:"no_cap,omitempty"`      // why the spend of a pass could not be counted
	NoCapPass string  `json:"no_cap_pass,omitempty"` // the pass that was stopped for it
	Input     int     `json:"input_tokens"`
	Output    int     `json:"output_tokens"`
	Seen      bool    `json:"-"` // any usage at all
	// Reads is each pass's reading of its own database; a pass with no entry has none (its spend is not known in full
	// this way), which is not a spend of $0.
	Reads map[string]PassRead `json:"reads,omitempty"`
}

func (m *Meter) reader() Reader {
	if m.Reader == nil {
		return piReader{}
	}
	return m.Reader
}

// State is a snapshot.
func (m *Meter) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return State{Cap: m.Cap, Spent: m.spent, Cut: m.cut, Unpriced: m.unpriced, NoCap: m.noCap, NoCapPass: m.noCapIn, Input: m.in, Output: m.out, Seen: m.seen, Reads: maps.Clone(m.reads)}
}

// Note keeps a reading of a pass's database. A live one replaces the pass's earlier live one; the final one is kept
// over any live one that arrives after it.
func (m *Meter) Note(pass string, r passreading.Reading, final bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reads[pass].Final && !final {
		return
	}
	if m.reads == nil {
		m.reads = map[string]PassRead{}
	}
	m.reads[pass] = PassRead{Reading: r, Final: final}
}

// Start is whether a pass may run: not when the cap is already passed, which is then the cut.
func (m *Meter) Start(pass string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.spent > m.Cap {
		if m.cut == "" {
			m.cut = pass
		}
		return false
	}
	return true
}

// stop records why a pass's spend cannot be counted, once, and says whether it did: the pass is then to be stopped.
func (m *Meter) stop(pass, cause string) bool {
	if m.noCap != "" {
		return false
	}
	m.noCap, m.noCapIn = NoCapPrefix+" ("+cause+")", pass
	return true
}

// Line counts one line of a pass's output and says whether the pass is to be stopped: it has crossed the cap (recorded
// as cut, once), or, with a Strict reader, its spend cannot be counted.
func (m *Meter) Line(pass, line string) bool {
	r := m.reader()
	u, step := r.Step(line)
	if step == NotStep {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if step == StepUnreadable {
		return m.stop(pass, causeUnreadable)
	}
	if r.Strict() && u.Cost == 0 && (u.Input > 0 || u.Output > 0) {
		cost, priced := m.Prices.CostOf(m.Prices.WritesAtInput(prices.Message{Model: m.Model, Tokens: u.Tokens}))
		if !priced {
			m.in, m.out, m.seen = m.in+u.Input, m.out+u.Output, true // read, though not priced
			return m.stop(pass, causeNoPrice)
		}
		u.Cost = cost
	}
	if m.steps == nil {
		m.steps = map[string]int{}
	}
	m.steps[pass]++
	m.spent += u.Cost
	m.in, m.out, m.seen = m.in+u.Input, m.out+u.Output, true
	if !r.Strict() && u.Cost == 0 && (u.Input > 0 || u.Output > 0) {
		m.unpriced = true
	}
	if m.spent > m.Cap && m.cut == "" {
		m.cut = pass
		return true
	}
	return false
}

// EndPass judges a pass that ended with exit status rc: with a Strict reader, one that ended well and read no step has
// spent what nobody counted, so it is stopped like the rest. A pass the plan's limit or a stop ended is not judged.
func (m *Meter) EndPass(pass string, rc int, limited bool) {
	if !m.reader().Strict() || rc != 0 || limited {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.steps[pass] == 0 && m.cut == "" && m.noCap == "" {
		m.stop(pass, causeNoStep)
	}
}

// Lines is an io.Writer that hands each whole line to f and keeps all it was given.
type Lines struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	rest []byte
	F    func(line string)
}

func (l *Lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.buf.Write(p)
	l.rest = append(l.rest, p...)
	var lines []string
	for {
		i := bytes.IndexByte(l.rest, '\n')
		if i < 0 {
			break
		}
		lines = append(lines, string(l.rest[:i]))
		l.rest = l.rest[i+1:]
	}
	l.mu.Unlock()
	for _, line := range lines {
		l.F(line)
	}
	return len(p), nil
}

// String is everything written so far.
func (l *Lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

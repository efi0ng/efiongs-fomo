package harness

import (
	"bytes"
	"fmt"
	"maps"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// What a result says of how much of the model's spend was read (State.Known); "" is all of it. Fixed words, never a quote.
const (
	KnownNoLast  = "no_last" // a whole reading was made while the pass ran, but not the last one after it
	KnownPart    = "part"    // only the steps the stream prints were counted: the main session
	KnownNothing = "unknown" // neither a reading nor a priced step
)

// KnownWords is what a comment says of a spend that was not read in full, and "" of a whole one. A run cut at the cap
// says that instead, wherever the spend was.
func (s State) KnownWords() string {
	switch s.Known {
	case KnownPart:
		return "The model's spend is not known in full: only the main session was counted"
	case KnownNoLast:
		return "The model's spend is not known in full: the last reading is missing"
	case KnownNothing:
		return "The model's spend is not known: only the time limits applied"
	}
	return ""
}

// CutWords is what a comment says of a run cut at the cap: a pass that was running is "stopped", one the spent cap kept
// from starting "did not run". "" when nothing was cut.
func (s State) CutWords() string {
	if s.Cut == "" {
		return ""
	}
	verb := "did not run"
	if s.Stopped {
		verb = "was stopped"
	}
	return fmt.Sprintf("Cut short at the model spend cap ($%.2f): the %s pass %s", s.Cap, s.Cut, verb)
}

// Meter adds the model's spend over every pass of a run and says when the run crossed the cap. A pass's spend is the
// larger of its latest whole reading of the harness's database and the steps its stream printed, so a reader that dies
// early cannot switch the cap off; passes add up. A pass whose spend cannot be read is never stopped for it: the time
// limits hold it, and the state says how much was known. Spend is counted per finished step, so a pass overshoots by
// at most the steps in flight.
type Meter struct {
	Cap    float64
	Reader Reader      // nil is PI
	Model  string      // what a Strict reader's steps are priced by
	Prices prices.List // what a Strict reader's steps are priced from

	mu       sync.Mutex
	in, out  int
	seen     bool
	unpriced bool // tokens with no cost: the harness has no price for the model, so the cap cannot apply
	cut      string
	stopped  bool               // the cut pass was running when it was stopped; else it was never started
	floor    map[string]float64 // the pass's last priced reading, kept when a later one cannot be priced
	printed  map[string]float64 // the priced steps of each pass, by its name
	priced   map[string]int     // how many steps that is
	tokens   map[string][2]int  // the printed steps' input and output tokens, by pass
	began    map[string]bool
	archived int
	reads    map[string]PassRead
}

// PassRead is the whole spend of one pass as the pod's model-use read it from OpenCode's own database. Final is the
// reading made once the pass had ended; before it the reading is the last of the live ones. It is kept by pass, so a
// run's passes never replace each other's.
type PassRead struct {
	passreading.Reading
	Final bool `json:"final"`
}

// State is what a result says of the meter.
type State struct {
	Cap      float64 `json:"cap_usd"`
	Spent    float64 `json:"spent_usd"`
	Cut      string  `json:"cut,omitempty"` // the pass that hit the cap: stopped while it ran, or never started
	Stopped  bool    `json:"stopped,omitempty"`
	Unpriced bool    `json:"unpriced,omitempty"`
	// Known is how much of an OpenCode run's spend was read, the worst of its passes: one of the Known words, "" for
	// all of it (and for PI, whose messages carry their own cost).
	Known  string `json:"known,omitempty"`
	Input  int    `json:"input_tokens"`
	Output int    `json:"output_tokens"`
	Seen   bool   `json:"-"` // any usage at all
	// Reads is each pass's reading of its own database; a pass with no entry has none, which is not a spend of $0.
	Reads map[string]PassRead `json:"reads,omitempty"`
}

func (m *Meter) reader() Reader {
	if m.Reader == nil {
		return piReader{}
	}
	return m.Reader
}

// passSpend is a pass's spend: the larger of its latest whole reading and its printed steps.
func (m *Meter) passSpend(pass string) float64 {
	spend := m.printed[pass]
	if r := m.reads[pass]; r.Usd != nil && *r.Usd > spend {
		spend = *r.Usd
	}
	return max(spend, m.floor[pass])
}

// total is the spend of every pass, each counted once.
func (m *Meter) total() float64 {
	seen, sum := map[string]bool{}, 0.0
	for pass := range m.printed {
		seen[pass], sum = true, sum+m.passSpend(pass)
	}
	for pass := range m.reads {
		if !seen[pass] {
			sum += m.passSpend(pass)
		}
	}
	return sum
}

// known is the worst of the passes that began.
func (m *Meter) known() string {
	if !m.reader().Strict() {
		return ""
	}
	rank, worst := 0, ""
	for pass := range m.began {
		r, has := m.reads[pass]
		this, n := "", 0
		switch {
		case has && r.Usd != nil && r.Final:
		case has && r.Usd != nil, m.floor[pass] > 0:
			this, n = KnownNoLast, 1
		case m.priced[pass] > 0:
			this, n = KnownPart, 2
		default:
			this, n = KnownNothing, 3
		}
		if n > rank {
			rank, worst = n, this
		}
	}
	return worst
}

// tokenTotals are the printed steps' tokens, with each pass that has a whole reading holding more counted at the
// reading's: the subagents' tokens are only in the database, as their spend is.
func (m *Meter) tokenTotals() (in, out int) {
	in, out = m.in, m.out
	for pass, r := range m.reads {
		printed := m.tokens[pass]
		if whole := int(r.Input + r.CacheRead + r.CacheWritten); whole > printed[0] {
			in += whole - printed[0]
		}
		if whole := int(r.Output); whole > printed[1] {
			out += whole - printed[1]
		}
	}
	return in, out
}

// State is a snapshot.
func (m *Meter) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, out := m.tokenTotals()
	return State{Cap: m.Cap, Spent: m.total(), Cut: m.cut, Stopped: m.stopped, Unpriced: m.unpriced, Known: m.known(), Input: in, Output: out, Seen: m.seen, Reads: maps.Clone(m.reads)}
}

// over says whether the run has crossed the cap while this pass was running, and records the pass as the cut, once.
func (m *Meter) over(pass string) bool {
	if m.total() > m.Cap && m.cut == "" {
		m.cut, m.stopped = pass, true
		return true
	}
	return false
}

// Note keeps a reading of a pass's database in place of the pass's earlier one, and says whether the pass is to be
// stopped: the spend of all passes is over the cap. A live reading replaces the pass's earlier live one; the final one
// (the pass has ended, so nothing is stopped by it) is kept over any live one that arrives after it. Other passes'
// spend is never touched.
func (m *Meter) Note(pass string, r passreading.Reading, final bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reads[pass].Final && !final {
		return false
	}
	if m.reads == nil {
		m.reads = map[string]PassRead{}
	}
	m.reads[pass] = PassRead{Reading: r, Final: final}
	if r.Usd != nil {
		if m.floor == nil {
			m.floor = map[string]float64{}
		}
		m.floor[pass] = *r.Usd
	}
	return !final && m.over(pass)
}

// Begin says a pass is about to run. A name that already ran (a second pass of the same kind in one run) keeps its
// spend and its reading under another name, so the new pass starts at nothing and the run's total still holds both.
func (m *Meter) Begin(pass string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.began[pass] {
		m.archived++
		old := fmt.Sprintf("%s#%d", pass, m.archived)
		moveKey(m.printed, pass, old)
		moveKey(m.priced, pass, old)
		moveKey(m.reads, pass, old)
		moveKey(m.floor, pass, old)
		moveKey(m.tokens, pass, old)
		m.began[old] = true
	}
	if m.began == nil {
		m.began = map[string]bool{}
	}
	m.began[pass] = true
}

func moveKey[V any](m map[string]V, from, to string) {
	if v, ok := m[from]; ok {
		m[to] = v
		delete(m, from)
	}
}

// Exceeded says whether the spend of all passes is over the cap, as a reading made after a pass may show. Nothing is cut.
func (m *Meter) Exceeded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total() > m.Cap
}

// Start is whether a pass may run: not when the cap is already passed, which is then the cut.
func (m *Meter) Start(pass string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.total() > m.Cap {
		if m.cut == "" {
			m.cut = pass
		}
		return false
	}
	return true
}

func (m *Meter) addTokens(pass string, u Usage) {
	if m.tokens == nil {
		m.tokens = map[string][2]int{}
	}
	m.in, m.out, m.seen = m.in+u.Input, m.out+u.Output, true
	t := m.tokens[pass]
	m.tokens[pass] = [2]int{t[0] + u.Input, t[1] + u.Output}
}

// Line counts one line of a pass's output and says whether the pass is to be stopped: the run has crossed the cap
// (recorded as cut, once). A step line that cannot be read, or a step with no price, is not counted and stops nothing:
// the next reading holds the whole spend, and the time limits hold the pass until then.
func (m *Meter) Line(pass, line string) bool {
	r := m.reader()
	u, step := r.Step(line)
	if step != StepRead {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Strict() && u.Cost == 0 && (u.Input > 0 || u.Output > 0) {
		cost, priced := m.Prices.CostOf(m.Prices.WritesAtInput(prices.Message{Model: m.Model, Tokens: u.Tokens}))
		if !priced {
			m.addTokens(pass, u) // read, though not priced
			return false
		}
		u.Cost = cost
	}
	if m.printed == nil {
		m.printed, m.priced = map[string]float64{}, map[string]int{}
	}
	m.priced[pass]++
	m.printed[pass] += u.Cost
	m.addTokens(pass, u)
	if !r.Strict() && u.Cost == 0 && (u.Input > 0 || u.Output > 0) {
		m.unpriced = true
	}
	return m.over(pass)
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

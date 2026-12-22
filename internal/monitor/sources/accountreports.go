package sources

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// The account's reports: each session of the fomo-factory account sends a report as job `factory-<name>-<hex>`, every one
// carrying the same account-wide list of sessions, of kind `account`: (never `dev`, or cistore takes the job for a pod's and keeps no
// usage of it; a session started before that still sends `dev` until it ends). The Monitor takes the newest report of any such job as the account's state and merges
// its sessions by harness and id into a file in its state folder, so the rows and the day's figure survive a restart of the Monitor or the
// broker. A session over 30 days old leaves. The reporter's body is data like any pod's: a shape not understood is no report.
const (
	accountRecordName = "fomo-factory" // the feed record the Factory's login writes for the account: no record, no account
	AccountJobPrefix  = "factory-"
	accountStateFile  = "account-sessions.json"
	accountKeep       = 30 * 24 * time.Hour
	accountStaleS     = 3 * 60 // a working report older than this has not been heard from since: the same limit as a pod's
	accountKind       = "account"
)

// isAccountKind is whether a report of a `factory-` job is of a kind the account sends.
func isAccountKind(kind string) bool { return kind == accountKind || kind == reportKind }

// accountWire is a session as the reporter sends it and as the state file keeps it. Null providers and days are a session that ran and could
// not be read: unknown, never 0.
type accountWire struct {
	Harness   string                           `json:"harness"`
	ID        *string                          `json:"id"`
	Folder    *string                          `json:"folder"`
	First     *float64                         `json:"first"`
	Last      *float64                         `json:"last"`
	Providers map[string]ModelSpend            `json:"providers"`
	Days      map[string]map[string]ModelSpend `json:"days"`
}

func (w accountWire) key() string {
	if w.ID == nil {
		return w.Harness + "\x00"
	}
	return w.Harness + "\x00" + *w.ID
}

func epoch(s *float64) time.Time {
	if s == nil {
		return time.Time{}
	}
	return time.Unix(int64(*s), 0).UTC()
}

func (w accountWire) session() AccountSession {
	s := AccountSession{Harness: w.Harness, First: epoch(w.First), Last: epoch(w.Last), Read: w.Providers != nil && w.Days != nil, Providers: w.Providers, Days: w.Days}
	if w.ID != nil {
		s.ID = *w.ID
	}
	if w.Folder != nil {
		s.Folder = *w.Folder
	}
	return s
}

// accountReport is the newest report of the account: its sessions, whether it says it is partial, and how it stands. now is the reporter's
// own time of reading (account.now): reports are ordered by it, never by when the broker received them (a child of the reporter killed late
// at exit, or a report of another session left in the broker, may arrive after a newer one).
type accountReport struct {
	sessions  []accountWire
	partial   bool
	working   bool
	now       float64
	receivedS int64
}

// newestAccountReport is the report of the `factory-` job with the latest account.now that carries an account object; nil when none does.
func newestAccountReport(reply reportsReply) *accountReport {
	var newest *accountReport
	for _, r := range reply.Reports {
		var report struct {
			V    int    `json:"v"`
			Kind string `json:"kind"`
			Body struct {
				State   string `json:"state"`
				Account *struct {
					Now      *float64       `json:"now"`
					Partial  bool           `json:"partial"`
					Sessions *[]accountWire `json:"sessions"`
				} `json:"account"`
			} `json:"body"`
		}
		if !strings.HasPrefix(r.Job, AccountJobPrefix) || !isAccountKind(r.Kind) || json.Unmarshal(r.Report, &report) != nil || report.V != 1 || report.Kind != r.Kind {
			continue
		}
		b := report.Body
		if (b.State != "working" && b.State != "idle") || b.Account == nil || b.Account.Sessions == nil || b.Account.Now == nil {
			continue
		}
		if newest != nil && (*b.Account.Now < newest.now || (*b.Account.Now == newest.now && r.ReceivedS >= newest.receivedS)) {
			continue
		}
		newest = &accountReport{sessions: *b.Account.Sessions, partial: b.Account.Partial, working: b.State == "working", now: *b.Account.Now, receivedS: r.ReceivedS}
	}
	return newest
}

type accountSource struct {
	ask         func() ([]byte, error)
	credentials string
	file        string // the state file; "" keeps none
	now         func() time.Time

	mu         sync.Mutex
	loaded     bool
	stored     map[string]accountWire
	unreadable bool    // the state file is there and cannot be read: partial until the next report rebuilds it
	appliedS   float64 // account.now of the last report applied: an older one never replaces newer figures
	truncated  string  // the UTC day whose newest report said it left out a session with use that day: partial on that day only
	saved      string  // the state last read or written, so a failed write is tried again on the next reading
}

// accountState is the state file: the sessions and what the last report applied said about its time and completeness.
type accountState struct {
	Sessions  []accountWire `json:"sessions"`
	AppliedS  float64       `json:"applied_s,omitempty"`
	Truncated string        `json:"truncated,omitempty"`
}

// AccountSource asks the broker for the pods' reports and keeps the account's sessions of them. credentials is the folder of the feed
// records ("" on a machine that keeps none: no account), state the Monitor's state folder.
func AccountSource(d PoolDeps, credentials, state string, now func() time.Time) Source {
	a := &accountSource{ask: func() ([]byte, error) { return d.ask(reportsSubject, "the account's reports") }, credentials: credentials, now: now}
	if state != "" {
		a.file = filepath.Join(state, accountStateFile)
	}
	return Named{N: "account", L: "fomo-factory account", Do: a.read}
}

func (a *accountSource) read() (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.credentials == "" {
		return nil, errAbsent
	}
	if err := feedRecord(a.credentials, accountRecordName); errors.Is(err, fs.ErrNotExist) {
		return nil, errAbsent
	} else if err != nil { // a record that is there and cannot be understood is a failed reading, not no account
		return a.current(), unavailable("the account's feed record could not be read: %v", err)
	}
	a.load()
	a.prune()
	data, err := a.ask()
	if err != nil {
		return a.current(), err
	}
	var reply reportsReply
	if json.Unmarshal(data, &reply) != nil {
		return a.current(), unavailable("the account's reports weren't understood")
	}
	if !reply.OK {
		return a.current(), unavailableBecause(reply.Error, "the account's reports could not be listed")
	}
	report := newestAccountReport(reply)
	applied := report != nil && report.now >= a.appliedS
	if applied {
		a.apply(report)
	}
	out := a.current()
	if applied {
		out.Known = true
		out.Partial = out.Partial || a.stale(report)
	}
	if err := a.persist(); err != nil {
		return out, unavailable("the account's sessions could not be kept: %v", err)
	}
	return out, nil
}

// stale is a working report not heard from since that may have left use unreported: only when the account's use of today can bill money,
// and only for a report of today (the idle report sent at exit is never stale, and a session that died yesterday is not today's partial).
func (a *accountSource) stale(r *accountReport) bool {
	now := a.now().UTC()
	if !r.working || r.receivedS <= accountStaleS || now.Add(-time.Duration(r.receivedS)*time.Second).Format("2006-01-02") != now.Format("2006-01-02") {
		return false
	}
	for _, w := range a.stored {
		if w.session().CanBillOn(now.Format("2006-01-02")) {
			return true
		}
	}
	return false
}

// current is what the Monitor keeps of the account: the stored sessions, newest first.
func (a *accountSource) current() Account {
	out := Account{Sessions: []AccountSession{}, Known: a.unreadable || len(a.stored) > 0, Partial: a.unreadable || a.truncated == a.today()}
	for _, w := range a.stored {
		out.Sessions = append(out.Sessions, w.session())
	}
	sort.Slice(out.Sessions, func(i, j int) bool {
		x, y := out.Sessions[i], out.Sessions[j]
		return x.Last.After(y.Last) || (x.Last.Equal(y.Last) && x.Harness+x.ID < y.Harness+y.ID)
	})
	return out
}

// load reads the state file once. A file that is not there is a first run; one that cannot be read or understood is kept as unreadable
// until a report arrives to rebuild it.
func (a *accountSource) load() {
	if a.loaded {
		return
	}
	a.loaded, a.stored = true, map[string]accountWire{}
	a.saved = a.snapshot()
	if a.file == "" {
		return
	}
	data, err := os.ReadFile(a.file)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var kept accountState
	if err != nil || json.Unmarshal(data, &kept) != nil || kept.Sessions == nil {
		a.unreadable = true
		return
	}
	for _, w := range kept.Sessions {
		a.stored[w.key()] = w
	}
	a.appliedS, a.truncated = kept.AppliedS, kept.Truncated
	a.saved = a.snapshot()
}

// apply puts the report's sessions over the stored ones (its figures replace older ones; a session it leaves out, for the reporter's size
// limit, keeps its last figures) and takes its time and completeness: a report that left out a session with use on its own day makes that
// day partial, however it is read later.
func (a *accountSource) apply(r *accountReport) {
	for key, w := range a.stored { // a harness the reporter could not open comes under no id each time: its last entry goes
		if w.ID == nil {
			delete(a.stored, key)
		}
	}
	for _, w := range r.sessions {
		a.stored[w.key()] = w
	}
	a.prune()
	a.appliedS, a.truncated, a.unreadable = r.now, "", false
	if r.partial {
		a.truncated = dayOf(r.now)
	}
}

// prune drops the sessions whose last message is over 30 days old: on every reading, so a broker with no report still lets them go.
func (a *accountSource) prune() {
	cutoff := a.now().Add(-accountKeep)
	for key, w := range a.stored {
		if w.Last != nil && epoch(w.Last).Before(cutoff) {
			delete(a.stored, key)
		}
	}
}

func dayOf(epochS float64) string { return time.Unix(int64(epochS), 0).UTC().Format("2006-01-02") }

func (a *accountSource) today() string { return a.now().UTC().Format("2006-01-02") }

func (a *accountSource) snapshot() string {
	list := make([]accountWire, 0, len(a.stored))
	for _, w := range a.stored {
		list = append(list, w)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].key() < list[j].key() })
	data, _ := json.Marshal(accountState{Sessions: list, AppliedS: a.appliedS, Truncated: a.truncated})
	return string(data)
}

// persist writes the state when it differs from what was last read or written (so a failed write comes again on the next reading); an
// unreadable file is left as it is until a report rebuilds it.
func (a *accountSource) persist() error {
	snapshot := a.snapshot()
	if a.file == "" || a.unreadable || snapshot == a.saved {
		return nil
	}
	if err := privatefile.Write(a.file, []byte(snapshot)); err != nil {
		return err
	}
	a.saved = snapshot
	return nil
}

// feedRecord checks the feed record the Factory's login writes for a machine in the credentials folder: fs.ErrNotExist when there is none,
// another error when it is there and is not a complete record. Nothing of it is read but that it is whole.
func feedRecord(dir, name string) error {
	data, err := os.ReadFile(filepath.Join(dir, "dev_pod_feed-"+name+".json"))
	if err != nil {
		return err
	}
	var r struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	}
	if json.Unmarshal(data, &r) != nil || r.Name == "" || r.Address == "" {
		return errors.New("the feed record " + name + " is not complete")
	}
	return nil
}

package sources

import (
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The pods' records: the pod pool writes one record for every pod it rents when the pod ends, and cistore keeps it in the
// bucket at ci-logs/pods/<YYYY-MM>/<end UTC>-<pod>.json. History's Pods and today's model spend read them here; the monitor keeps
// no list of finished pods of its own. A record is read once and kept in memory only.
const (
	podsScan = 100             // the newest records read
	podGets  = 6               // reads of the bucket at once: the newest come first, so the first rows come soon
	recordV  = 1               // the record's own version
	failed   = "rental failed" // a pod that was never rented: the records keep it, the monitor does not show it
	podsFrom = "2026-12"       // the first month a record can exist: the walk back through the months stops there
)

var podRecordFile = regexp.MustCompile(`^\d{8}-\d{6}-.+\.json$`)

// PodOrigin is where a pod's request came from: by "session", "daemon", "schedule" or "unknown", from a machine, for a plan, pull
// request or issue.
type PodOrigin struct {
	By      string `json:"by"`
	Machine string `json:"machine"`
	For     string `json:"for"`
}

// PodRan is what a lease's holder told the pool of the work it did: the result ("ran" or "not run"), the harness and model that ran
// and what the model cost. Route is "subscription" for a run on the owner's plan, whose model figure is the harness's estimate, not
// money; "paid" or empty (an older lease) when the key billed it.
type PodRan struct {
	Result   string  `json:"result"`
	Harness  string  `json:"harness"`
	Model    string  `json:"model"`
	ModelUSD float64 `json:"model_usd"`
	Route    string  `json:"route"`
}

// UnmarshalJSON reads the harness as the monitor names it: the pool's review sends the first line of its report command.
func (r *PodRan) UnmarshalJSON(data []byte) error {
	type plain PodRan
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	p.Harness = HarnessOf(p.Harness)
	*r = PodRan(p)
	return nil
}

// PodUse is one lease on a pod. A dev pod's Branch is its harness.
type PodUse struct {
	Plan     string    `json:"plan"`
	Branch   string    `json:"branch"`
	Run      string    `json:"run"`
	Origin   PodOrigin `json:"origin"`
	Granted  time.Time `json:"granted"`
	Released time.Time `json:"released"` // zero while not released when the pod ended
	CostUSD  float64   `json:"cost_usd"`
	Trial    bool      `json:"trial"`
	Ran      *PodRan   `json:"ran"` // nil: the holder said nothing
}

// PodLife is one pod's record: a session ("session": a dev pod) or a review pod ("review": every other pool pod), with its leases.
type PodLife struct {
	V            int       `json:"v"`
	Pod          string    `json:"pod"`
	Kind         string    `json:"kind"`
	Provider     string    `json:"provider"` // "runpod" or "vastai"
	PricePerHour float64   `json:"price_per_hour"`
	Asked        time.Time `json:"asked"`
	Ready        time.Time `json:"ready"`
	Ended        time.Time `json:"ended"` // when its provider last listed it, or when it was removed
	Why          string    `json:"why"`
	RentUSD      *float64  `json:"rent_usd"` // nil: the record does not say
	Uses         []PodUse  `json:"uses"`

	Report json.RawMessage `json:"report"`
	Body   *PodBody        `json:"-"` // the pod's last report as cistore held it; nil when there was none or it is not understood
}

// Session is whether the record is of a dev pod (a review pod's leases are rows of their own).
func (l PodLife) Session() bool { return l.Kind == "session" }

// PodRecords are the newest records of every product's pods, newest first: a record names no project.
type PodRecords struct {
	Records []PodLife
	Repo    string // where a record's "PR #n" is: the product's repository when the box file has one product, else ""
	Unread  int    // listed records whose reading failed: asked again next time; what they hold is not in Records
}

// readPodRecord is the record in text. understood is false when it is not a version 1 record the monitor can read: it may hold a use
// of today, so it counts as unread. ok is false too for a pod whose rental failed (in the records only: the monitor shows no pod that
// was never rented).
func readPodRecord(text string) (l PodLife, ok, understood bool) {
	if json.Unmarshal([]byte(text), &l) != nil || l.V != recordV || l.Pod == "" || l.Ended.IsZero() {
		return PodLife{}, false, false
	}
	if l.Why == failed {
		return PodLife{}, false, true
	}
	l.Provider = ProviderOfPool(l.Provider)
	l.Body, l.Report = podBody(l.Report), nil
	return l, true, true
}

// ProviderOfPool is the monitor's name for a provider as the pool names it ("vast" is "vastai").
func ProviderOfPool(name string) string {
	if name == "vast" {
		return "vastai"
	}
	return name
}

// PodRecordsSource reads the newest 100 records of ci-logs/pods/ (this month's folder, then each earlier month's until 100 are listed or
// the first month records can exist), each once, newest first with a few reads at once. A folder that cannot be listed is "can't tell"; a record that cannot be read or understood
// is counted unread (Unread), the one not understood without being read again. repository is PodRecords.Repo.
func PodRecordsSource(repository string, store Store, now func() time.Time) Source {
	var mu sync.Mutex
	kept := map[string]*PodLife{}    // by key; nil: read and left out
	undecodable := map[string]bool{} // keys read and not understood: a bad record stays bad, so it is counted unread without a new read
	return Named{N: "pod_records", L: "Pod records", Do: func() (any, error) {
		mu.Lock()
		defer mu.Unlock()
		keys, err := newestPodKeys(ReadStore(store), now())
		if err != nil {
			return PodRecords{}, err
		}
		fetchPodRecords(ReadStore(store), keys, kept, undecodable)
		out := PodRecords{Records: []PodLife{}, Repo: repository}
		current := map[string]bool{}
		for _, k := range keys {
			current[k] = true
			if l, done := kept[k]; undecodable[k] || !done {
				out.Unread++
			} else if l != nil {
				out.Records = append(out.Records, *l)
			}
		}
		for k := range kept {
			if !current[k] {
				delete(kept, k)
			}
		}
		for k := range undecodable {
			if !current[k] {
				delete(undecodable, k)
			}
		}
		return out, nil
	}}
}

// newestPodKeys are the keys of the newest records, newest first: their names start with the end time.
func newestPodKeys(read Store, at time.Time) ([]string, error) {
	var keys []string
	at = at.UTC()
	first := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC) // from the first: the 31st minus a month is not last month
	for month := first; len(keys) < podsScan && month.Format("2006-01") >= podsFrom; month = month.AddDate(0, -1, 0) {
		folder := ciLogsPrefix + "pods/" + month.Format("2006-01") + "/"
		code, out := read("list", folder)
		if code != 0 {
			return nil, errors.New("the pods' records folder can't be read")
		}
		for _, line := range strings.Split(out, "\n") {
			k, _, _ := strings.Cut(line, "\t")
			if podRecordFile.MatchString(path.Base(k)) {
				keys = append(keys, folder+path.Base(k))
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool { return path.Base(keys[i]) > path.Base(keys[j]) })
	return keys[:min(len(keys), podsScan)], nil
}

// fetchPodRecords reads the keys not kept yet, podGets at a time, newest first.
func fetchPodRecords(read Store, keys []string, kept map[string]*PodLife, undecodable map[string]bool) {
	var todo []string
	for _, k := range keys {
		if _, done := kept[k]; !done && !undecodable[k] {
			todo = append(todo, k)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	next := make(chan string)
	for range min(podGets, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range next {
				code, text := read("get", k)
				if code != 0 { // not read: asked again next time
					continue
				}
				var got *PodLife
				l, ok, understood := readPodRecord(text)
				if ok {
					got = &l
				}
				mu.Lock()
				if understood {
					kept[k] = got
				} else {
					undecodable[k] = true
				}
				mu.Unlock()
			}
		}()
	}
	for _, k := range todo {
		next <- k
	}
	close(next)
	wg.Wait()
}

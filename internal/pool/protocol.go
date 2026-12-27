// Package pool is the pod pool: a service that rents pods from providers, leases them one holder at a time and keeps
// every pod's cost. It is the only writer of its JetStream key-value bucket; agents and monitors call it by subject.
package pool

import (
	"strings"
	"time"
)

// ProtocolVersion is the version every request carries and every reply names. A request of another version is refused.
const ProtocolVersion = 1

// The services, one subject each.
const (
	SubjectRequest = "pods.request"
	SubjectRenew   = "pods.renew"
	SubjectMine    = "pods.mine"
	SubjectRelease = "pods.release"
	SubjectList    = "pods.list"
)

// Bucket is the key-value bucket the pool owns.
const Bucket = "pool"

// Services are all the subjects the pool serves.
var Services = []string{SubjectRequest, SubjectRenew, SubjectMine, SubjectRelease, SubjectList}

// Pod statuses in a listing.
const (
	StatusStarting = "starting" // being rented
	StatusRunning  = "running"  // leased
	StatusIdle     = "idle"     // ready, unleased
)

// RequestIn is `pods.request`: the reply waits until a pod is granted, or answers "no pod" after WaitS seconds.
//
// RefuseIfFull asks for "no pod" at once when no pod can be had now: none idle, none being rented and max_pods reached.
// A request that can be served, or that makes the pool rent below its limit, waits as without it. The field is
// optional, so the protocol version stays: a pool that predates it ignores it and waits.
type RequestIn struct {
	V            int    `json:"v"`
	Plan         string `json:"plan"`
	Branch       string `json:"branch"`
	Run          string `json:"run"`
	WaitS        int    `json:"wait_s"`
	RefuseIfFull bool   `json:"refuse_if_full,omitempty"`
	Kind         string `json:"kind,omitempty"` // "dev": a pod kept until released or the cap, never renewed; "landing": see the landing fields
	CPU          bool   `json:"cpu,omitempty"`  // a CPU pod, no card
	// Origin says where the request came from, for the pod's record. Optional, so the protocol version stays: a request
	// without it, or with another "by", reads "unknown".
	Origin *Origin `json:"origin,omitempty"`
	// Repository is the repository the pod is for, owner/name: the pool picks the image its own file gives it. Optional, so
	// the protocol version stays: without it, or one the file does not name, the pod has the default image.
	Repository string `json:"repository,omitempty"`
	// The landing fields, for kind "landing" only (origin.for names the pull request it serves, and is needed). All
	// optional, so the protocol version stays: a pool that predates kind "landing" refuses the request. A landing is
	// always given a new pod, never an idle one; the price is the highest an hour (0: the project's cap), Cards are
	// tried first and ExcludeProviders are left out of the rental. With CPU it is a CPU pod, or a card pod where the
	// pool can rent none for the request: the grant's CPU says which.
	MaxPricePerHour  float64  `json:"max_price_per_hour,omitempty"`
	Cards            []string `json:"cards,omitempty"`
	ExcludeProviders []string `json:"exclude_providers,omitempty"`
}

// The values of Origin.By; anything else, or nothing, is OriginUnknown.
const (
	OriginSession  = "session"
	OriginDaemon   = "daemon"
	OriginSchedule = "schedule"
	OriginUnknown  = "unknown"
)

// Origin is who asked for a pod: a session, the daemon or a schedule; the machine it ran on; and what it was for (an
// issue or a pull request).
type Origin struct {
	By      string `json:"by"`
	Machine string `json:"machine,omitempty"`
	For     string `json:"for,omitempty"`
}

// Ran is what a lease's holder tells the pool of the work it did on the pod, when it releases the lease: the result, the
// harness and model that ran and what the model cost, in dollars. It goes in the pod's record. Issues are what the
// run met that the owner should see, a few short lines in the tool's own fixed words (never a quote of what it read);
// the pool keeps at most MaxIssues of them, each one line (line breaks become spaces) cut to MaxIssueChars. Both fields after Route are optional: an older
// holder leaves them out, and an older pool ignores them.
type Ran struct {
	Result   string   `json:"result,omitempty"`
	Harness  string   `json:"harness,omitempty"`
	Model    string   `json:"model,omitempty"`
	ModelUSD float64  `json:"model_usd,omitempty"`
	Route    string   `json:"route,omitempty"` // "subscription" or "paid"; absent from an older holder, whose model cost is money
	Issues   []string `json:"issues,omitempty"`
	// SpendNotKnown says that ModelUSD is not the model's whole spend (or not known at all): a plain flag for a reader
	// that shows only a warning.
	SpendNotKnown bool `json:"spend_not_known,omitempty"`
}

// The most issues a lease keeps, and the most characters of each.
const (
	MaxIssues     = 5
	MaxIssueChars = 200
)

// trimmed is r as the pool keeps it: the issues cut to their limits, empty ones dropped. It copies, never changing the
// caller's value.
func (r *Ran) trimmed() *Ran {
	if r == nil || len(r.Issues) == 0 {
		return r
	}
	out := *r
	out.Issues = nil
	for _, line := range r.Issues {
		if line = strings.Join(strings.Fields(line), " "); line == "" || len(out.Issues) == MaxIssues {
			continue
		}
		if runes := []rune(line); len(runes) > MaxIssueChars {
			line = string(runes[:MaxIssueChars])
		}
		out.Issues = append(out.Issues, line)
	}
	return &out
}

// LeaseIn is `pods.renew`, `pods.mine` and `pods.release`: the lease id the grant returned is the only credential.
// Remove, on `pods.release` only, asks for the pod to be removed through its provider instead of going idle (a holder
// that cannot trust its pod); it leaves the pool before any waiting request can be granted it. The field is optional,
// so the protocol version stays: a pool that predates it ignores it and idles the pod.
//
// Pod, on `pods.release` only and in place of Lease, names a dev pod to remove (a dev pod only; with removal). A pool
// that predates it refuses the call for want of a lease.
//
// Ran and Trial, on `pods.release` only, are kept with the lease for the pod's record and listing (Trial marks a lease
// that was a trial, whose cost is not counted as spend). Both are optional, so the protocol version stays.
type LeaseIn struct {
	V      int    `json:"v"`
	Lease  string `json:"lease"`
	Remove bool   `json:"remove,omitempty"`
	Pod    string `json:"pod,omitempty"`
	Ran    *Ran   `json:"ran,omitempty"`
	Trial  bool   `json:"trial,omitempty"`
}

// ListIn is `pods.list`.
type ListIn struct {
	V int `json:"v"`
}

// Reply answers the lease calls. Only a grant carries the lease id.
type Reply struct {
	V     int    `json:"v"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	NoPod bool   `json:"no_pod,omitempty"`
	// Provider, with no_pod, is the provider whose rental the pool gave up (a pool that predates it leaves it out).
	Provider string `json:"provider,omitempty"`
	Full     bool   `json:"full,omitempty"` // with no_pod: the refusal is because the pool is full (refuse_if_full), not a wait that timed out

	Lease     string     `json:"lease,omitempty"` // a grant only
	State     string     `json:"state,omitempty"` // held or released (mine, release)
	Plan      string     `json:"plan,omitempty"`
	Branch    string     `json:"branch,omitempty"`
	Run       string     `json:"run,omitempty"`
	SinceS    int64      `json:"since_s,omitempty"`
	ExpiresS  int64      `json:"expires_in_s,omitempty"`
	Pod       *PodAccess `json:"pod,omitempty"`
	Cost      *Cost      `json:"cost,omitempty"`
	PricePerH float64    `json:"cost_per_hour,omitempty"`
	// Kind and CPU, on a grant, are what the pod is: a pool that predates the request fields grants a review pod with
	// a card to a dev or CPU request, and the caller sees it here.
	Kind string `json:"kind,omitempty"`
	CPU  bool   `json:"cpu,omitempty"`
	// Repository, on a grant, is the request's repository (as RepositoryName gives it) when the pod has that repository's
	// image, and empty when it has the default one (a pool that predates it leaves it out).
	Repository string `json:"repository,omitempty"`
	// Card and RunningSince, on a grant, are the pod's card and when it began to run (a pool that predates them leaves them out).
	Card         string    `json:"card,omitempty"`
	RunningSince time.Time `json:"running_since,omitzero"`
}

// PodAccess is what the holder needs to reach its pod: an address, never a key of any kind.
type PodAccess struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	HostKey  string `json:"host_key"`
}

// Cost is a lease's: its own time, and the idle time after its release that left the pod idle, in dollars. IdleBound is
// the most the idle can still cost, idle_minutes at the pod's price: a caller that must count the idle when it
// releases adds it (an overcount of at most that, when the pod is reused sooner; never an undercount).
type Cost struct {
	Own       float64 `json:"own"`
	Idle      float64 `json:"idle"`
	Total     float64 `json:"total"`
	IdleBound float64 `json:"idle_bound"`
}

// ListReply is `pods.list`, read by monitors (`pod-pool list --json` prints the same). Box changes with every new box.
//
// FailedProviders names each provider the pool has stopped using because its list failed, sorted by name. The field is
// optional, so the protocol version stays: a reader that predates it ignores it.
type ListReply struct {
	Protocol        int              `json:"protocol"`
	Box             string           `json:"box"`
	Error           string           `json:"error,omitempty"`
	Pods            []PodView        `json:"pods"`
	FailedProviders []FailedProvider `json:"failed_providers,omitempty"`
}

// FailedProvider is a provider that is down and why.
type FailedProvider struct {
	Provider string `json:"provider"`
	Error    string `json:"error"`
}

// PodView is one pod in a listing. Leased never carries the lease id.
type PodView struct {
	Name        string  `json:"name"`
	Provider    string  `json:"provider"`
	Status      string  `json:"status"`
	AgeS        int64   `json:"age_s"`
	IdleS       int64   `json:"idle_s"`
	CostPerHour float64 `json:"cost_per_hour"`
	Cost        float64 `json:"cost"`
	Leased      *Leased `json:"leased,omitempty"`
	// Ended is the leases the pod has already ended, oldest first, so spend counts a review as soon as it ends.
	Ended []EndedLease `json:"ended,omitempty"`

	// Kind is "dev" or "landing" for those pods; a dev pod also shows where to reach it.
	Kind    string `json:"kind,omitempty"`
	Address string `json:"address,omitempty"`
	Port    int    `json:"port,omitempty"`
	User    string `json:"user,omitempty"`
	HostKey string `json:"host_key,omitempty"`
}

// Leased names who holds a pod.
type Leased struct {
	Plan   string `json:"plan"`
	Branch string `json:"branch"`
	SinceS int64  `json:"since_s"`
}

// EndedLease is a lease that has ended on a pod, with its whole cost (its own time and the idle time it left, so far).
type EndedLease struct {
	Plan   string  `json:"plan"`
	Branch string  `json:"branch"`
	Run    string  `json:"run"`
	Cost   float64 `json:"cost"`
	Trial  bool    `json:"trial,omitempty"`
	Ran    *Ran    `json:"ran,omitempty"`
}

package sources

import (
	"sort"
	"time"
)

// seenKeep is how long an ended use the pool stopped listing is kept: its record reaches the bucket within minutes, and the monitor shows
// the use, from memory, until then (it keeps nothing in a file). A use whose record never comes is dropped after this.
const seenKeep = 72 * time.Hour

// PoolUse is one ended lease of a review pod, with the pod's name and provider (the monitor's name).
type PoolUse struct {
	Pod, Provider string
	EndedUse
}

// FirstSeen is when the use was first listed, now when that is not known.
func (e EndedUse) FirstSeen(now time.Time) time.Time {
	if e.Seen.IsZero() {
		return now
	}
	return e.Seen
}

// Uses are the ended leases of the review pods the pool lists, then those it listed before and no longer does (a dev pod's are not
// leases of a review pod: its record is its session's).
func (p Pool) Uses() []PoolUse {
	var out []PoolUse
	for _, pod := range p.Pods {
		if pod.Kind != "" {
			continue
		}
		for _, e := range pod.Ended {
			out = append(out, PoolUse{Pod: pod.Name, Provider: ProviderOfPool(pod.Provider), EndedUse: e})
		}
	}
	return append(out, p.Left...)
}

// seenUses is what the pool source remembers of ended uses, by pod and run: when each was first listed, and its last listing.
type seenUses map[string]*PoolUse

func (s seenUses) note(pool *Pool, now time.Time) {
	if pool.NewBox {
		clear(s) // a new box's records start afresh: nothing of the earlier box's is kept
	}
	listed := map[string]bool{}
	for i := range pool.Pods {
		pod := &pool.Pods[i]
		if pod.Kind != "" {
			continue
		}
		for j := range pod.Ended {
			e := &pod.Ended[j]
			key := pod.Name + "\t" + e.Run + "\t" + e.Plan + "\t" + e.Branch
			if known := s[key]; known != nil {
				e.Seen = known.Seen
			} else {
				e.Seen = now
			}
			s[key], listed[key] = &PoolUse{Pod: pod.Name, Provider: ProviderOfPool(pod.Provider), EndedUse: *e}, true
		}
	}
	var keys []string
	for key, u := range s {
		switch {
		case listed[key]:
		case now.Sub(u.Seen) > seenKeep:
			delete(s, key)
		default:
			keys = append(keys, key)
		}
	}
	pool.Left = append(pool.Left, s.uses(keys)...)
}

// remembered is every use kept, for a reading that failed: what was known is still known.
func (s seenUses) remembered() []PoolUse {
	var keys []string
	for key := range s {
		keys = append(keys, key)
	}
	return s.uses(keys)
}

func (s seenUses) uses(keys []string) []PoolUse {
	sort.Strings(keys)
	var out []PoolUse
	for _, key := range keys {
		out = append(out, *s[key])
	}
	return out
}

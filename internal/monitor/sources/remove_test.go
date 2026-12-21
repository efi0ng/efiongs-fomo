package sources

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Claim 6: a removal looks the machine up again, removes it only when its name begins as a listed project's pods do, and leaves any other
// machine of the account, or one no longer listed, alone, whichever key lists it.
func TestARemovalLooksTheMachineUpAgainAndRefusesAnythingThatIsNotTheFactorys(t *testing.T) {
	list := `{"pods": [` + strings.Join([]string{
		pod("p-ci", "acme-ci-1", "RUNNING", 0.5), pod("p-review", "bolt-review-9", "RUNNING", 0.5),
		pod("p-mine", "something-of-my-own", "RUNNING", 0.4), pod("p-lookalike", "xacme-ci-1", "RUNNING", 0.4),
	}, ",") + `], "pagination": {"hasNextPage": false}}`
	for _, c := range []struct {
		id      string
		removed bool
		said    string
		deleted string
	}{
		{"p-ci", true, "Removed the RunPod machine p-ci.", "DELETE https://api.runpod.io/v2/pods/p-ci"},
		{"p-review", true, "Removed the RunPod machine p-review.", "DELETE https://api.runpod.io/v2/pods/p-review"},
		{"p-mine", false, "is not one of the Factory's", ""},
		{"p-lookalike", false, "is not one of the Factory's", ""},
		{"p-gone", false, "is not listed any more, so nothing was removed", ""},
	} {
		routes := map[string]recorded{"GET https://api.runpod.io/v2/pods?limit=100": okReply(list)}
		if c.deleted != "" {
			routes[c.deleted] = recorded{status: 200, body: "{}"}
		}
		h := &fakeHTTP{routes: routes}
		d := ProviderDeps{HTTP: h.client(), Wait: noWait, Now: providerNow, Pods: podNames, Secrets: secretsOf(map[string]string{"RUNPOD_KEY": "key-one"})}
		text, removed, err := RemoveMachine(context.Background(), d, "runpod", c.id)
		var deletes []string
		for _, u := range h.urls() {
			if strings.HasPrefix(u, "DELETE") {
				deletes = append(deletes, u)
			}
		}
		if err != nil || removed != c.removed || !strings.Contains(text, c.said) || fmt.Sprint(deletes) != fmt.Sprint(map[bool][]string{true: {c.deleted}, false: nil}[c.removed]) {
			t.Errorf("%s: removed %v (%v), said %q, deleted %v", c.id, removed, err, text, deletes)
		}
	}
	d := ProviderDeps{Pods: podNames, Secrets: secretsOf(map[string]string{})}
	if _, removed, err := RemoveMachine(context.Background(), d, "runpod", "p-ci"); removed || err == nil || !strings.Contains(err.Error(), "RUNPOD_KEY is not set") {
		t.Errorf("with no key: removed %v, %v", removed, err)
	}
}

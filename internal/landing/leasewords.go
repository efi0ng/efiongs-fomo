package landing

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

// LeaseWords is why a run stopped, in plain words, for a lease that did not end with the pod steps run to their end; ""
// when it did. The failed starts and a pod not confirmed released are said whatever the end.
func LeaseWords(r lease.Report, cap float64) string {
	tail := ""
	if failed := failedWords(r); failed != "" {
		tail = " " + failed + "."
	}
	var stuck []string
	for _, p := range r.Pods {
		if p.ReleaseError != "" {
			stuck = append(stuck, p.ReleaseError)
		}
	}
	if len(stuck) > 0 { // the report says the pod may still run and bill: say so, and where to look
		tail += fmt.Sprintf(" A pod was not confirmed released (%s): look with `pod-pool list --provider`.", strings.Join(stuck, "; "))
	}
	switch r.End {
	case lease.EndNoPod:
		return fmt.Sprintf("No pod was leased: %s.%s", r.Reason, tail)
	case lease.EndCap:
		ended := "the pod was removed"
		if len(stuck) > 0 {
			ended = "the pod was ended"
		}
		return fmt.Sprintf("Stopped at the spend cap ($%.2f): %s before the run was done.%s", cap, ended, tail)
	case lease.EndStopped:
		released, reason := " and its pod released", ""
		if len(stuck) > 0 {
			released = ""
		}
		if r.Reason != "" {
			reason = " (" + r.Reason + ")"
		}
		return fmt.Sprintf("The landing was stopped%s%s.%s", released, reason, tail)
	case lease.EndError:
		return fmt.Sprintf("The pod pool could not be used: %s.", r.Reason)
	}
	if r.CommandExit != nil && *r.CommandExit != 0 {
		why := r.Reason
		if why == "" {
			why = fmt.Sprintf("exit status %d", *r.CommandExit)
		}
		return fmt.Sprintf("The pod steps failed (%s); see the log.%s", why, tail)
	}
	return ""
}

// failedWords is "3 starts failed (provider-a 2, provider-b 1), $0.10", or "" when none did: the cost is of the pods that were
// dropped before use, all but the one the command ran on.
func failedWords(r lease.Report) string {
	if len(r.FailedStarts) == 0 {
		return ""
	}
	var order []string
	count := map[string]int{}
	for _, s := range r.FailedStarts {
		name := orDefault(s.Provider, "the pool")
		if count[name] == 0 {
			order = append(order, name)
		}
		count[name]++
	}
	var parts []string
	for _, name := range order {
		parts = append(parts, fmt.Sprintf("%s %d", name, count[name]))
	}
	var usd float64
	for _, p := range r.Pods {
		switch p.Ended {
		case lease.EndDone, lease.EndCap, lease.EndStopped, "lease lost":
		default:
			usd += p.CostUSD
		}
	}
	plural := "s"
	if len(r.FailedStarts) == 1 {
		plural = ""
	}
	return fmt.Sprintf("%d start%s failed (%s), $%.2f", len(r.FailedStarts), plural, strings.Join(parts, ", "), usd)
}

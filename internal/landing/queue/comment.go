package queue

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// Markers are the project's comment markers (names, in `<!-- name: {...} -->`) and the two bots whose comments count.
// The result marker is the landing's own; a review run's cost marker is posted by either bot, the soak's and the
// result's by the landing's only.
type Markers struct {
	Result, Soak, Review, HeadResult string
	LandingBot, SessionBot           string
}

// Prior are the comments already on the pull request when a comment is written; Unread is true when they could not
// be read, which the cost line says instead of a total.
type Prior struct {
	Comments []githubapp.Comment
	Unread   bool
}

// WaitingComment is what the landing says of a pull request it holds back, once for each owner decision.
func WaitingComment(reason string) string { return "Waiting: " + reason + "." }

// AlreadySaid says the bot posted exactly the waiting comment for reason, at or after since when given (zero: any time):
// a reason that still stands after a new owner decision is said again.
func AlreadySaid(reason string, comments []githubapp.Comment, bot string, since time.Time) bool {
	want := WaitingComment(reason)
	for _, c := range comments {
		if (since.IsZero() || !c.CreatedAt.Before(since)) && c.Login == bot && strings.TrimSpace(c.Body) == want {
			return true
		}
	}
	return false
}

// marker is one cost marker found in a bot's comment: its figures, or Unread when it could not be read.
type marker struct {
	cost, model float64
	unread      bool
}

// findMarkers are the markers of name in the comments of the logins: one for each comment that carries it, or that
// starts it without finishing (cut short), which is unread. lastLine reads only the comment's last line: a review's
// cost marker ends its comment, so one quoted above is no receipt.
func findMarkers(comments []githubapp.Comment, logins []string, name string, lastLine bool) []marker {
	opener := "<!-- " + name + ": "
	pattern := regexp.MustCompile(regexp.QuoteMeta(opener) + `(\{.*?\}) -->`)
	var found []marker
	for _, c := range comments {
		if !in(logins, c.Login) {
			continue
		}
		body := c.Body
		if lastLine {
			body = strings.TrimRightFunc(body, unicode.IsSpace)
			if i := strings.LastIndex(body, "\n"); i >= 0 {
				body = body[i+1:]
			}
		}
		match := pattern.FindStringSubmatch(body)
		if match == nil && !strings.Contains(body, opener) {
			continue
		}
		if match == nil {
			found = append(found, marker{unread: true})
			continue
		}
		found = append(found, readMarker(match[1]))
	}
	return found
}

func in(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// readMarker reads a marker's JSON: an object whose cost fields are numbers or null; anything else is unread.
func readMarker(text string) marker {
	var fields map[string]any
	if json.Unmarshal([]byte(text), &fields) != nil || fields == nil {
		return marker{unread: true}
	}
	m := marker{}
	for name, into := range map[string]*float64{"cost_usd": &m.cost, "model_usd": &m.model} {
		switch v := fields[name].(type) {
		case nil:
		case float64:
			*into = v
		default:
			return marker{unread: true}
		}
	}
	return m
}

// TotalCostLine is the PR's total cost: the cost markers the two bots posted in the comments (others' are ignored)
// and this landing's cost, counted once (its comment is not posted yet). A soak counts with the landings.
func TotalCostLine(thisLanding *Cost, prior Prior, m Markers) string {
	if prior.Unread {
		return "- Total cost of this PR: not read"
	}
	both := []string{m.LandingBot, m.SessionBot}
	reviews := findMarkers(prior.Comments, both, m.Review, true)
	others := append(findMarkers(prior.Comments, []string{m.LandingBot}, m.Result, false), findMarkers(prior.Comments, []string{m.LandingBot}, m.Soak, false)...)
	var pods, model, landings float64
	unread := 0
	for _, r := range reviews {
		pods, model = pods+r.cost, model+r.model
		if r.unread {
			unread++
		}
	}
	for _, o := range others {
		landings += o.cost
		if o.unread {
			unread++
		}
	}
	if thisLanding != nil {
		landings += thisLanding.USD
	}
	note := ""
	if unread > 0 {
		note = fmt.Sprintf("; %d marker%s not read", unread, map[bool]string{true: "s", false: ""}[unread > 1])
	}
	return fmt.Sprintf("- Total cost of this PR: $%.2f (review pods $%.2f, review model $%.2f, landings $%.2f%s)", pods+model+landings, pods, model, landings, note)
}

// ResultComment is the PR comment for a job's result, as bullets: outcome, run, cost and failed tests. A hidden marker
// lets the day's spend read the cost back from GitHub. A landed result also carries the PR's total cost.
func ResultComment(r Result, prior Prior, m Markers, defaultTarget string) string {
	lines := []string{"**" + headline(r) + "**", ""}
	lines = append(lines, summaryLines(r, prior, m, defaultTarget)...)
	lines = append(lines, podLines(r)...)
	if r.CILogs != nil && *r.CILogs != "" {
		lines = append(lines, "- ci-logs: "+*r.CILogs)
	}
	if r.Measures != nil {
		lines = append(lines, measuresLine(r.Measures))
	}
	lines = append(lines, failureLines(r)...)
	return strings.TrimSpace(strings.Join(lines, "\n")) + "\n\n" + resultMarker(r, m.Result)
}

// resultMarker is `<!-- name: {"run_id": ..., "cost_usd": ..., "approved_head": ...[, "test_status": ...]} -->` in the
// separators and number form Python's json.dumps wrote, which readers and old comments share.
func resultMarker(r Result, name string) string {
	field := func(v *string) string {
		if v == nil {
			return "null"
		}
		return pyString(*v)
	}
	cost := "null"
	if r.CostUSD != nil {
		cost = r.CostUSD.json()
	}
	parts := []string{`"run_id": ` + field(r.RunID), `"cost_usd": ` + cost, `"approved_head": ` + field(r.ApprovedHead)}
	if r.TestStatus != "" {
		parts = append(parts, `"test_status": `+pyString(r.TestStatus))
	}
	return "<!-- " + name + ": {" + strings.Join(parts, ", ") + "} -->"
}

// pyString is a string as Python's json.dumps writes it: every character outside printable ASCII is \uXXXX (a pair
// beyond the first plane), so the readers of old comments, written for that, read the new ones.
func pyString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r > 0xFFFF:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pyFloat is a float as Python's repr writes it: 1.0, 0.5, 1e-05, 1e+16.
func pyFloat(f float64) string {
	abs := math.Abs(f)
	if abs != 0 && (abs < 1e-4 || abs >= 1e16) {
		return strconv.FormatFloat(f, 'e', -1, 64)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

func summaryLines(r Result, prior Prior, m Markers, defaultTarget string) []string {
	var lines []string
	if r.Message != "" {
		lines = append(lines, "- "+r.Message)
	}
	if r.Commit != nil && *r.Commit != "" {
		lines = append(lines, commitLine(r, defaultTarget))
	}
	if r.Release != nil && (r.Release.Tag != "" || r.Release.Error != "") {
		lines = append(lines, releaseLine(*r.Release))
	}
	if r.RunID != nil && *r.RunID != "" {
		kind := r.Kind
		if kind == "" {
			kind = "pod"
		}
		lines = append(lines, fmt.Sprintf("- Run: `%s` (%s)", *r.RunID, kind))
	}
	if scope := scopeLine(r); scope != "" {
		lines = append(lines, scope)
	}
	if r.CostUSD != nil {
		lines = append(lines, fmt.Sprintf("- Cost: $%.2f", r.CostUSD.USD))
	}
	if r.Outcome == "landed" {
		lines = append(lines, TotalCostLine(r.CostUSD, prior, m))
	}
	return lines
}

func releaseLine(release ReleaseEntry) string {
	if release.Tag != "" {
		return "- Released as `" + release.Tag + "`"
	}
	return "- No release was made: " + release.Error + " The change files stay; the next release takes them."
}

func podLines(r Result) []string {
	var lines []string
	if pod := podLine(r.Pod, r.Fitness); pod != "" {
		lines = append(lines, pod)
	}
	// The report's pods that gave a failed start, in order: each failed start takes the first pod of its provider.
	var dropped []int
	for i, p := range r.Pods {
		if p.Ended == "unfit" || p.Ended == "late" {
			dropped = append(dropped, i)
		}
	}
	for _, start := range r.FailedStarts {
		card := ""
		for k, i := range dropped {
			if r.Pods[i].Provider == start.Provider {
				if r.Pods[i].Card != "" {
					card = " " + r.Pods[i].Card
				}
				dropped = append(dropped[:k], dropped[k+1:]...)
				break
			}
		}
		provider := start.Provider
		if provider == "" {
			provider = "the pool"
		}
		lines = append(lines, fmt.Sprintf("- Pod dropped: %s%s (%s)", provider, card, start.Why))
	}
	if r.UnfitStop != nil && *r.UnfitStop {
		lines = append(lines, "- Stopped, not red: no pod fit the suite. This PR is not tried again at this head and approval; approve it again, or push, to try again.")
	}
	return lines
}

func failureLines(r Result) []string {
	lines := testList(r.FailedTests, "- Failed tests:")
	if r.StaticFindings != nil && *r.StaticFindings != "" {
		lines = append(lines, "- Static checks:", "  ```")
		for _, line := range splitLines(*r.StaticFindings) {
			lines = append(lines, "  "+line)
		}
		lines = append(lines, "  ```")
	}
	if cause := causeLine(r.Cause); cause != "" {
		lines = append(lines, cause)
	}
	lines = append(lines, testList(r.FlakyAccepted, "- Accepted as known flaky (`accept-flaky-tests`):")...)
	lines = append(lines, testList(r.RerunPassed, "- Failed, then passed on the rerun:")...)
	lines = append(lines, testList(r.RerunFailed, "- Failed on the rerun too:")...)
	if len(r.FlakyExpired) > 0 {
		lines = append(lines, "- "+expiredWords(r.FlakyExpired))
	}
	return lines
}

// expiredWords is the line for failures on known-flaky entries that ran out: they count as plain failures, and the owner
// renews an entry by changing its date.
func expiredWords(expired []Expired) string {
	named := make([]string, len(expired))
	for i, e := range expired {
		named[i] = fmt.Sprintf("`%s` (last day %s)", e.Test, e.Expired)
	}
	return "Known-flaky entries that expired and no longer excuse a failure: " + strings.Join(named, ", ")
}

// unclassified is the cause name the quality report gives a red it has no rule for.
const unclassified = "unclassified"

func causeLine(cause []string) string {
	if len(cause) < 2 {
		return ""
	}
	if cause[0] == unclassified {
		return "- Cause: unclassified. The fix's commit adds a label line to tools/quality_causes.toml."
	}
	return fmt.Sprintf("- Cause: %s (%s)", cause[0], cause[1])
}

func scopeLine(r Result) string {
	if r.Scope == nil || *r.Scope == "" {
		return ""
	}
	switch scope := *r.Scope; {
	case scope == "none" && str(r.ScopeNote) != "":
		return fmt.Sprintf("- Scope: none (%s)", *r.ScopeNote)
	case scope == "none":
		return "- Scope: none (no tests, no static checks)"
	case scope == "full":
		why := str(r.ScopeUncovered)
		switch {
		case strings.HasPrefix(why, landing.FailedWords):
			return "- Scope: full (" + why + ")"
		case why != "":
			return "- Scope: full (first uncovered: " + why + ")"
		}
		return "- Scope: full"
	default:
		n := len(r.SelectedTests)
		return fmt.Sprintf("- Scope: %s (%d test file%s)", scope, n, map[bool]string{true: "", false: "s"}[n == 1])
	}
}

// commitLine names the commit for what it is: only a landed outcome put it on the target; otherwise it is the trial merge.
func commitLine(r Result, defaultTarget string) string {
	short := *r.Commit
	if len(short) > 7 {
		short = short[:7]
	}
	target := r.Target
	if target == "" {
		target = defaultTarget
	}
	switch r.Outcome {
	case "landed":
		return fmt.Sprintf("- Landed as `%s` on `%s`", short, target)
	case "landed_red":
		return fmt.Sprintf("- Red code is on `%s`: the merge `%s` is there although the run was not green or was not the tested tree", target, short)
	case "unknown", "result_unreadable":
		return fmt.Sprintf("- Merge commit `%s`; whether it reached `%s` is not known", short, target)
	}
	return fmt.Sprintf("- Trial merge `%s` was tested; it is not on `%s`", short, target)
}

func headline(r Result) string {
	if r.TestStatus != "" {
		if r.TestStatus == "success" {
			return "Tests passed"
		}
		outcome := r.Outcome
		if outcome == "tested" {
			outcome = "result_unreadable"
		}
		return fmt.Sprintf("Not landed (%s)", outcome)
	}
	switch r.Outcome {
	case "unknown", "result_unreadable":
		return "Outcome unknown"
	case "landed":
		return "Landed"
	case "landed_red":
		return "Landed red"
	case "verified":
		return "Verified"
	case "":
		return "Not landed (stopped)"
	}
	return fmt.Sprintf("Not landed (%s)", r.Outcome)
}

var (
	headlineWords = regexp.MustCompile(`^\*\*(Landed red|Landed|Tests passed|Dry run|Verified|Outcome unknown|Not landed \((\w+)\))\*\*`)
	causeWords    = regexp.MustCompile(`(?m)^- Cause: ([^(.\n]+)`)
)

// ResultOutcome reads back from a result comment's text, as headline and causeLine wrote them, the outcome (landed,
// landed_red, tested, dry_run, verified, unknown or the word in "Not landed (<word>)") and the cause name; both empty
// for a comment that is not a result.
func ResultOutcome(body string) (outcome, cause string) {
	head := headlineWords.FindStringSubmatch(body)
	if head == nil {
		return "", ""
	}
	named := map[string]string{"Landed": "landed", "Landed red": "landed_red", "Tests passed": "tested", "Dry run": "dry_run", "Verified": "verified", "Outcome unknown": "unknown"}
	if o, ok := named[head[1]]; ok {
		outcome = o
	} else {
		outcome = head[2]
	}
	if c := causeWords.FindStringSubmatch(body); c != nil {
		cause = strings.TrimSpace(c[1])
	}
	return outcome, cause
}

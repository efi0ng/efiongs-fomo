// Package results reads what a project's landing and review runs write on pull requests: the landing's result comments (outcome and cause
// from their text), the cost markers every pod run leaves (a result's, a review run's, a soak's) and the day's spend by kind. The
// names of the markers and the two bots come from the project's own settings (queue.Markers), so nothing here names a project. The
// decisions of the queue itself (who lands next, why a pull request waits) are the landing's, in internal/landing/queue.
package results

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Bots are the Apps whose comments count and the names of their markers, all from the project's settings: the landing's bot posts result,
// soak and review markers, the session's bot only a review run's. A marker left empty is a kind the project has none of.
type Bots struct {
	Landing, Session     string
	Result, Soak, Review string
}

// Comment is an issue or pull request comment as GitHub gives it, with what the readers need.
type Comment struct {
	User struct {
		Login string `json:"login"`
	} `json:"user"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Body      string `json:"body"`
	IssueURL  string `json:"issue_url"`
}

// Kinds are the day's runs by kind in the order they are shown, each counted from its marker.
func (b Bots) Kinds() []Kind {
	return []Kind{
		markerKind("merges", b.Result, false, b.Landing),
		markerKind("tests", b.Review, true, b.Landing, b.Session),
		markerKind("soaks", b.Soak, false, b.Landing),
	}
}

// markerKind is a kind of run left by the marker called name in a comment of the posters; with no name it has no marker, so none of the
// comments is one. A review run's marker is the comment's last line (as the review tool writes it): one quoted above it is no receipt.
func markerKind(kind, name string, lastLine bool, posters ...string) Kind {
	if name == "" {
		return Kind{Name: kind}
	}
	marker := `<!-- ` + regexp.QuoteMeta(name) + `: (\{.*?\}) -->`
	if lastLine {
		marker = `<!-- ` + regexp.QuoteMeta(name) + `: (\{[^\n]*?\}) -->\s*$`
	}
	return Kind{kind, regexp.MustCompile(marker), posters}
}

// Kind is one kind of pod run: the marker it leaves in a comment and who may post it.
type Kind struct {
	Name    string
	Marker  *regexp.Regexp
	Posters []string
}

// Marker is what a pod run's marker carries.
type Marker struct {
	RunID        string   `json:"run_id"`
	CostUSD      *float64 `json:"cost_usd"`
	ApprovedHead string   `json:"approved_head"`
	ModelUSD     *float64 `json:"model_usd"` // a review's model cost; cost_usd is its pod's alone. Absent in an older marker
	Harness      string   `json:"harness"`   // "pi"; absent in an older marker
	Model        string   `json:"model"`     // the model's name; empty when the run named none
	At           string   `json:"-"`         // the comment's time
}

func markers(comments []Comment, kind Kind) ([]Marker, error) {
	var found []Marker
	for _, c := range comments {
		if kind.Marker == nil {
			break
		}
		match := kind.Marker.FindStringSubmatch(c.Body)
		if match == nil || !contains(kind.Posters, c.User.Login) {
			continue
		}
		var m Marker
		if err := json.Unmarshal([]byte(match[1]), &m); err != nil {
			if kind.Name == "tests" {
				continue // one malformed review marker is skipped, not the day's whole spend (ReviewRuns leaves it out the same way)
			}
			return nil, fmt.Errorf("a %s marker in a comment of %s is not JSON", kind.Name, c.CreatedAt)
		}
		if kind.Name == "merges" && m.RunID == "" && m.CostUSD == nil && strings.HasPrefix(c.Body, "**Landed**") {
			continue // The PR merged; the pod run already left its own marker.
		}
		m.At = c.CreatedAt
		found = append(found, m)
	}
	return found, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ReviewRun is one review run's comment (its cost marker) with the pull request it was said on (0 when the comment names none).
type ReviewRun struct {
	Marker
	PR int
}

// ReviewRuns is every review run the landing's or a session's App reported: the marker and the pull request from the comment's issue_url.
// A marker that is not JSON is left out: one bad comment must not hide the rest (the day's spend, which counts it, refuses it in DaySpend).
func ReviewRuns(comments []Comment, bots Bots) []ReviewRun {
	var found []ReviewRun
	kind := bots.Kinds()[1]
	for _, c := range comments {
		if kind.Marker == nil {
			break
		}
		match := kind.Marker.FindStringSubmatch(c.Body)
		if match == nil || !contains(kind.Posters, c.User.Login) {
			continue
		}
		var m Marker
		if json.Unmarshal([]byte(match[1]), &m) != nil {
			continue
		}
		m.At = c.CreatedAt
		number, _ := strconv.Atoi(c.IssueURL[strings.LastIndex(c.IssueURL, "/")+1:])
		found = append(found, ReviewRun{Marker: m, PR: number})
	}
	return found
}

// Spend is one kind's cost and number of runs on a day.
type Spend struct {
	Kind string
	Cost float64
	Runs int
}

// DaySpend is the day's (YYYY-MM-DD, UTC) pod runs by kind, from the Apps' comments: every run of a kind counts, failed ones and
// ones with no cost too. scheduled (when not nil) are the job records of the scheduled full runs, which no comment names; they
// add a "scheduled" kind.
func DaySpend(day string, comments []Comment, scheduled []Record, bots Bots) ([]Spend, error) {
	var out []Spend
	for _, kind := range bots.Kinds() {
		found, err := markers(comments, kind)
		if err != nil {
			return nil, err
		}
		sum, runs := dayTotal(found, day)
		out = append(out, Spend{kind.Name, round6(sum), runs})
	}
	if scheduled != nil {
		sum, runs := 0.0, 0
		for _, r := range scheduled {
			if r.Day() == day {
				runs++
				sum += r.CostUSD
			}
		}
		out = append(out, Spend{"scheduled", round6(sum), runs})
	}
	return out, nil
}

// dayTotal is the cost and number of the markers of the day (YYYY-MM-DD, UTC); a marker with no cost is a run of none.
func dayTotal(found []Marker, day string) (sum float64, runs int) {
	for _, m := range found {
		if len(m.At) >= 10 && m.At[:10] == day {
			runs++
			if m.CostUSD != nil {
				sum += *m.CostUSD
			}
		}
	}
	return sum, runs
}

// Total is the cost of every kind.
func Total(spend []Spend) float64 {
	sum := 0.0
	for _, s := range spend {
		sum += s.Cost
	}
	return round6(sum)
}

func round6(x float64) float64 { return math.Round(x*1e6) / 1e6 }

// Record is a scheduled full run's job record on ci-logs, as far as the day's spend reads it.
type Record struct {
	StartedUTC string  `json:"started_utc"`
	RunID      string  `json:"run_id"`
	CostUSD    float64 `json:"cost_usd"`
	Scheduled  bool    `json:"scheduled"`

	// A map caretaker's sweep record adds what its model cost, which is not in CostUSD (its pod's alone, but the whole of an older
	// record that cannot be split). Audit is false for a run that rented no pod.
	Audit    bool     `json:"-"`
	ModelUSD *float64 `json:"-"` // nil: not known
	Harness  string   `json:"-"`
	Model    string   `json:"-"`
}

var runDay = regexp.MustCompile(`^(\d{4})(\d{2})(\d{2})-\d{6}-`)

// Day is the YYYY-MM-DD (UTC) the run started: its started_utc, else the day its run id starts with (an older record); empty when
// neither is readable.
func (r Record) Day() string {
	if at, err := time.Parse(time.RFC3339, r.StartedUTC); err == nil {
		return at.UTC().Format("2006-01-02")
	}
	if m := runDay.FindStringSubmatch(r.RunID); m != nil {
		return m[1] + "-" + m[2] + "-" + m[3]
	}
	return ""
}

// LandingResult is one landing's result the landing's App reported.
type LandingResult struct {
	Marker
	At      string
	PR      int // 0 when the comment names none
	Outcome string
	Cause   string
}

// LandingResults is every landing result the landing's App reported: the marker with the pull request it was said on (from the
// comment's issue_url) and the outcome and cause read back from its text.
func LandingResults(comments []Comment, bots Bots) ([]LandingResult, error) {
	var found []LandingResult
	landing := bots.Kinds()[0]
	for _, c := range comments {
		if landing.Marker == nil {
			break
		}
		match := landing.Marker.FindStringSubmatch(c.Body)
		if match == nil || c.User.Login != bots.Landing {
			continue
		}
		var m Marker
		if err := json.Unmarshal([]byte(match[1]), &m); err != nil {
			return nil, fmt.Errorf("a landing marker in a comment of %s is not JSON", c.CreatedAt)
		}
		outcome, cause := ResultOutcome(c.Body)
		number, _ := strconv.Atoi(c.IssueURL[strings.LastIndex(c.IssueURL, "/")+1:])
		found = append(found, LandingResult{Marker: m, At: c.CreatedAt, PR: number, Outcome: outcome, Cause: cause})
	}
	return found, nil
}

var (
	headline = regexp.MustCompile(`^\*\*(Landed red|Landed|Tests passed|Dry run|Verified|Outcome unknown|Not landed \((\w+)\))\*\*`)
	causeRe  = regexp.MustCompile(`(?m)^- Cause: ([^(.\n]+)`)
	words    = map[string]string{"Landed": "landed", "Landed red": "landed_red", "Tests passed": "tested", "Dry run": "dry_run", "Verified": "verified", "Outcome unknown": "unknown"}
)

// ResultOutcome is the outcome and cause read back from a result comment's text: landed, landed_red, tested, dry_run, verified, unknown
// or the word in "Not landed (<word>)", and the cause's name. Both are empty for a comment that is not a result.
func ResultOutcome(body string) (outcome, cause string) {
	head := headline.FindStringSubmatch(body)
	if head == nil {
		return "", ""
	}
	outcome = words[head[1]]
	if outcome == "" {
		outcome = head[2]
	}
	if c := causeRe.FindStringSubmatch(body); c != nil {
		cause = strings.TrimSpace(c[1])
	}
	return outcome, cause
}

var planRef = regexp.MustCompile(`^wip/([a-z0-9][a-z0-9-]*)$`)

// PlanSlug is the plan of a pull request's head branch wip/<plan>; empty for any other shape.
func PlanSlug(ref string) string {
	if m := planRef.FindStringSubmatch(ref); m != nil {
		return m[1]
	}
	return ""
}

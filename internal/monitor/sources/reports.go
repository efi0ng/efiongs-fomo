package sources

import (
	"encoding/json"
	"strings"
	"time"
)

// The pods' own reports: `cistore.reports` on the MONITOR login, asked every minute. cistore keeps the last report of
// each job; a dev pod sends its guard's state and its project's status line every minute. The words (which state a session is in)
// are decided in package words; this reads the shape and nothing else. Everything a pod sends is data: a report that is not the
// shape expected is kept as unreadable (Body nil), never guessed at.
const (
	reportsEvery   = 60 * time.Second
	reportsSubject = "cistore.reports"
	reportKind     = "dev"
	maxDetail      = 6   // lines of unpushed detail kept
	maxDetailChars = 160 // characters of one line
)

// PodBody is what one dev pod's report says. Turn and Unpushed are as the pod told them: "" and nil when it did not know.
type PodBody struct {
	Working  bool     // the guard sees a program of the session's user at work
	IdleS    int64    // as of the moment the report was sent
	Unpushed *bool    // nil: not known
	Detail   []string // what the pod says is unpushed, a line each (at most maxDetail lines of maxDetailChars characters); text, never markup
	GoesInS  *int64   // when the guard removes the pod; nil when it is not counting down
	Removing bool     // the guard is removing the pod
	Turn     string   // "asking", "over", "running", or "" when the harness' files could not be read
	Tests    bool     // a pr-watch runs: the session waits for the pull request's tests
	ModelUSD *float64 // the session's model cost; nil without a price for every model it used
	Stopped  string   // why the turn ended, as the pod says: "login" (the ChatGPT login was refused), "limit" (the plan's limit) or ""
	OnPlan   bool     // the session runs on a subscription; also the mark of a provider entry that has none of its own (see PlanOf)

	Harness   string                           // "claude", "pi" or "opencode"; "" when the line does not say
	Providers map[string]ModelSpend            // the session's model cost by provider (anthropic, openai, other); nil when the line has none
	Days      map[string]map[string]ModelSpend // the same for today and yesterday (UTC), by day (YYYY-MM-DD); nil when the line has none
}

// ModelSpend is one provider's model cost in dollars; Unpriced is a model of it with no price, so USD is only part of it. Plan says the
// cost is a subscription's use, not money; nil when the report does not say.
type ModelSpend struct {
	USD      float64 `json:"usd"`
	Unpriced bool    `json:"unpriced"`
	Plan     *bool   `json:"plan"`
}

// PodReport is the last report of one job. Body is nil when the report is not one this reader understands.
type PodReport struct {
	Job       string
	ReceivedS int64 // how long ago cistore got it
	Body      *PodBody
}

// Reports is every dev pod's last report, and with a box file the boxes' health.
type Reports struct {
	Pods  []PodReport
	Boxes BoxReadings
}

// Of is the report of the job, nil when there is none.
func (r Reports) Of(job string) *PodReport {
	for i := range r.Pods {
		if r.Pods[i].Job == job {
			return &r.Pods[i]
		}
	}
	return nil
}

type reportsReply struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Reports []struct {
		Job       string          `json:"job"`
		Kind      string          `json:"kind"`
		ReceivedS int64           `json:"received_s"`
		Report    json.RawMessage `json:"report"`
	} `json:"reports"`
	Boxes json.RawMessage `json:"boxes"`
}

// ReportsSource asks cistore for the pods' reports, and for the boxes' health when boxes is given. No login, no broker, no answer or
// an answer that is not ok is "can't tell"; the boxes' readings already held are kept.
func ReportsSource(d PoolDeps, boxes *BoxStore) Source {
	return Named{N: "reports", L: "Pod reports", Do: func() (any, error) {
		var reports Reports
		var field json.RawMessage
		data, err := d.ask(reportsSubject, "the pods' reports")
		if err == nil {
			reports, field, err = parseReports(data)
		}
		if boxes != nil {
			reports.Boxes = boxes.take(field)
		}
		return reports, err
	}}
}

func parseReports(data []byte) (Reports, json.RawMessage, error) {
	var reply reportsReply
	if json.Unmarshal(data, &reply) != nil {
		return Reports{}, nil, unavailable("the pods' reports weren't understood")
	}
	if !reply.OK {
		return Reports{}, nil, unavailableBecause(reply.Error, "the pods' reports could not be listed")
	}
	out := Reports{Pods: []PodReport{}}
	for _, r := range reply.Reports {
		if r.Kind != reportKind {
			continue
		}
		out.Pods = append(out.Pods, PodReport{Job: r.Job, ReceivedS: r.ReceivedS, Body: podBody(r.Report)})
	}
	return out, reply.Boxes, nil
}

// podBody is the report's body, nil when the report is not the version-1 dev report with a state and an idle time that make sense.
func podBody(raw json.RawMessage) *PodBody {
	var report struct {
		V    int    `json:"v"`
		Kind string `json:"kind"`
		Body struct {
			State    string          `json:"state"`
			IdleS    *int64          `json:"idle_s"`
			Unpushed *bool           `json:"unpushed"`
			Detail   []string        `json:"unpushed_detail"`
			GoesInS  *int64          `json:"goes_in_s"`
			Removing bool            `json:"removing"`
			Status   json.RawMessage `json:"status"`
		} `json:"body"`
	}
	b := &report.Body
	if json.Unmarshal(raw, &report) != nil || report.V != 1 || report.Kind != reportKind ||
		(b.State != "working" && b.State != "idle") || b.IdleS == nil || *b.IdleS < 0 {
		return nil
	}
	body := &PodBody{Working: b.State == "working", IdleS: *b.IdleS, Unpushed: b.Unpushed, Detail: detailLines(b.Detail), GoesInS: b.GoesInS, Removing: b.Removing}
	podStatus(b.Status, body)
	return body
}

// podStatus fills the body's status-line fields: what the line does not say, or says in another shape, stays "" (turn, harness), false
// (tests, plan, stopped) and nil (cost, providers, days), as if there were no status line. A line from before the harness and providers were
// written reads as it did.
func podStatus(raw json.RawMessage, body *PodBody) {
	var status struct {
		Turn    *string `json:"turn"`
		Tests   *bool   `json:"tests"`
		Stopped *string `json:"stopped"`
		Plan    *bool   `json:"plan"`
		Model   *struct {
			USD       *float64                         `json:"usd"`
			Unpriced  []string                         `json:"unpriced"`
			Harness   string                           `json:"harness"`
			Providers map[string]ModelSpend            `json:"providers"`
			Days      map[string]map[string]ModelSpend `json:"days"`
		} `json:"model"`
	}
	if json.Unmarshal(raw, &status) != nil {
		return
	}
	if status.Turn != nil && (*status.Turn == "asking" || *status.Turn == "over" || *status.Turn == "running") {
		body.Turn = *status.Turn
	}
	body.Tests = status.Tests != nil && *status.Tests
	body.OnPlan = status.Plan != nil && *status.Plan
	if status.Stopped != nil && (*status.Stopped == "login" || *status.Stopped == "limit") {
		body.Stopped = *status.Stopped
	}
	if m := status.Model; m != nil {
		if len(m.Unpriced) == 0 && m.USD != nil && *m.USD >= 0 {
			body.ModelUSD = m.USD
		}
		if m.Harness == "claude" || m.Harness == "pi" || m.Harness == "opencode" {
			body.Harness = m.Harness
		}
		body.Providers, body.Days = m.Providers, m.Days
	}
}

// detailLines are the pod's own words on its unpushed work, kept short: the empty ones are dropped, the rest cut.
func detailLines(raw []string) []string {
	var lines []string
	for _, line := range raw {
		line = strings.Join(strings.Fields(line), " ")
		if r := []rune(line); len(r) > maxDetailChars {
			line = string(r[:maxDetailChars-1]) + "…"
		}
		if line != "" && len(lines) < maxDetail {
			lines = append(lines, line)
		}
	}
	return lines
}

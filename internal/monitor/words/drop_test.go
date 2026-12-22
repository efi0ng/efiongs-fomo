package words

import (
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func dropIDs(view View) string {
	var ids []string
	for id := range view.Offers() {
		if strings.HasPrefix(id, "drop") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, " ")
}

func exit(n int) *int { return &n }

// endedDrop is the newest command: the pod's plain drop, ended with this code and last line.
func endedDrop(action string, code int, last string) sources.Result {
	return ok("activity", "Last command", sources.Activity{Found: true, Action: action, Title: "Drop", ExitCode: exit(code), LastLine: last})
}

// A recorded `dev-pod drop --json` refusal: the JSON on stdout, then the stderr line, which is what the log ends on.
const (
	unpushedJSON = `{"name":"sample-dev-1","dropped":false,"refused":"unpushed","lines":["sample-dev-1 holds unpushed work: wip/x"]}`
	stderrLine   = "dev-pod: sample-dev-1 holds unpushed work: wip/x; `drop --force` removes it anyway"
)

// endedDropLog is the newest command, read from the log text the wrapper writes: lines the command printed, then its exit line.
func endedDropLog(action string, code int, printed ...string) sources.Result {
	text := "# {\"action\":\"" + action + "\"}\n# pid 1\n" + strings.Join(printed, "\n") + "\n# exit " + strconv.Itoa(code) + "\n"
	a, err := sources.ParseLog(text, func(int) bool { return false }, 0)
	if err != nil {
		panic(err)
	}
	return ok("activity", "Last command", a)
}

func podWith(report *sources.PodReport) []sources.Result {
	readings := []sources.Result{machines(sessionPod("sample-dev-1", 3600)), poolOf(leased("sample-dev-1", "plan-930-prune-cards", 3600)), reportsOf()}
	if report != nil {
		report.Job = "sample-dev-1"
		readings[2] = reportsOf(*report)
	}
	return readings
}

func TestForceIsOfferedOnlyBehindTheSecondQuestionAndARefusalCountsOnlyForThisPodAndThisPress(t *testing.T) {
	pushed := &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: 60, Unpushed: yes(false), Turn: "over"})}
	unpushed := &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: 60, Unpushed: yes(true), Turn: "over"})}
	shown := func(report *sources.PodReport, more ...sources.Result) View {
		return decide(append(podWith(report), more...)...)
	}

	one := shown(pushed)
	a := one.Now.Pods.Rows[0].Drop
	if dropIDs(one) != "drop:sample-dev-1" || a == nil || a.Ask.Question != "Drop this pod?" || a.Ask.Detail != "plan-930-prune-cards." || a.Then != nil || a.AskNow {
		t.Errorf("everything pushed: one question, and its yes runs the plain drop, which looks again: %+v", a)
	}
	for name, report := range map[string]*sources.PodReport{"unpushed": unpushed, "no report": nil, "a stale report": {ReceivedS: 600, Body: unpushed.Body}} {
		a := shown(report).Now.Pods.Rows[0].Drop
		if got := dropIDs(shown(report)); got != "drop_force:sample-dev-1" || a.Ask.Question != "Drop this pod?" || a.Then == nil || a.Then.Question != "Are you sure?" ||
			a.Then.Confirm != "Drop anyway" || a.AskNow {
			t.Errorf("%s: the first yes asks the second question, and only its yes forces: %q %+v", name, got, a)
		}
	}
	if then := shown(unpushed).Now.Pods.Rows[0].Drop.Then; then.Detail != "There's unpushed work on the pod. It will be lost." {
		t.Errorf("unpushed words: %q", then.Detail)
	}
	if then := shown(nil).Now.Pods.Rows[0].Drop.Then; then.Detail != "Can't tell if there's unpushed work on the pod." {
		t.Errorf("can't tell words: %q", then.Detail)
	}

	refused := shown(pushed, endedDropLog("drop:sample-dev-1", 1, unpushedJSON, stderrLine))
	a = refused.Now.Pods.Rows[0].Drop
	if dropIDs(refused) != "drop_force:sample-dev-1" || a.Ask.Question != "Are you sure?" || !a.AskNow || a.Then != nil {
		t.Errorf("a plain drop that ended refused for this pod: the second question opens, behind drop_force alone: %q %+v", dropIDs(refused), a)
	}
	for reason, want := range map[string]string{
		"unpushed":    "There's unpushed work on the pod. It will be lost.",
		"look_failed": "Couldn't look for unpushed work on the pod.",
		"no_answer":   "The pod didn't answer, so there's no telling if it has unpushed work.",
	} {
		json := `{"name":"sample-dev-1","dropped":false,"refused":"` + reason + `","lines":["x"]}`
		v := shown(pushed, endedDropLog("drop:sample-dev-1", 1, json, stderrLine))
		if got := v.Now.Pods.Rows[0].Drop; dropIDs(v) != "drop_force:sample-dev-1" || !got.AskNow || got.Ask.Detail != want {
			t.Errorf("%s: want the second question open with %q: %q %+v", reason, want, dropIDs(v), got)
		}
	}
	dropped := decide(machines(), poolOf(leased("sample-dev-1", "plan-930-prune-cards", 3600)), reportsOf(sources.PodReport{Job: "sample-dev-1", Body: pushed.Body}), endedDropLog("drop:sample-dev-1", 0, `{"name":"sample-dev-1","dropped":true,"refused":null,"lines":["removed"]}`))
	if row := dropped.Now.Pods.Rows[0]; row.Sub != "Session · dropped" || row.Drop != nil {
		t.Errorf("a drop that worked reads dropped: %+v", row)
	}
	for name, last := range map[string]sources.Result{
		"another pod's refusal":                  endedDropLog("drop:sample-dev-1", 1, `{"name":"sample-dev-2","dropped":false,"refused":"unpushed","lines":[]}`, stderrLine),
		"a pod whose name only starts like it":   endedDropLog("drop:sample-dev-1", 1, `{"name":"sample-dev-12","dropped":false,"refused":"unpushed","lines":[]}`, stderrLine),
		"another pod's press":                    endedDropLog("drop:sample-dev-2", 1, unpushedJSON, stderrLine),
		"a reason it does not know":              endedDropLog("drop:sample-dev-1", 1, `{"name":"sample-dev-1","dropped":false,"refused":"other","lines":[]}`),
		"no reason":                              endedDropLog("drop:sample-dev-1", 1, `{"name":"sample-dev-1","dropped":false,"refused":null,"lines":[]}`),
		"exit 1 and a crash, no JSON":            endedDropLog("drop:sample-dev-1", 1, "Traceback: ValueError"),
		"exit 1 and a stderr line only":          endedDropLog("drop:sample-dev-1", 1, stderrLine),
		"exit 1 and a JSON line cut short":       endedDropLog("drop:sample-dev-1", 1, `{"name":"sample-dev-1","refused":"unpu`),
		"exit 2, a wrong command line":           endedDropLog("drop:sample-dev-1", 2, "usage: dev-pod drop [--config F] NAME [--force] [--json]"),
		"exit 3 though the JSON says refused":    endedDropLog("drop:sample-dev-1", 3, unpushedJSON, stderrLine),
		"exit 3, stopped for another cause":      endedDropLog("drop:sample-dev-1", 3, `{"name":"sample-dev-1","dropped":false,"refused":null,"lines":["pool down"]}`, "dev-pod: pool down"),
		"a later press of something else":        endedDropLog("stop:droplet", 1, unpushedJSON, stderrLine),
		"the force press itself, never repeated": endedDropLog("drop_force:sample-dev-1", 1, unpushedJSON, stderrLine),
	} {
		if got := dropIDs(shown(pushed, last)); got != "drop:sample-dev-1" {
			t.Errorf("%s is not this pod's refusal, so no force is offered: %q", name, got)
		}
	}

	running := ok("activity", "Last command", sources.Activity{Found: true, Action: "drop:sample-dev-1", Running: true, LastLine: stderrLine, LastJSON: unpushedJSON})
	if got := dropIDs(shown(pushed, running)); got != "" {
		t.Errorf("a drop that runs offers no button, and is not a refusal: %q", got)
	}

	bad := machines(sessionPod("sample-dev-A b; rm", 3600))
	if got := dropIDs(decide(bad, reportsOf())); got != "" {
		t.Errorf("a name that is not a pod's shape goes on no command line: %q", got)
	}
	readOnly := listed
	readOnly.ReadOnly = true
	none := Decide(with(podWith(pushed)...), now, 0, readOnly)
	if got := dropIDs(none); got != "" || none.Now.Pods.Rows[0].Drop != nil {
		t.Errorf("where no command runs there is no Drop: %q", got)
	}
}

func TestAPodDroppedAndGoneFromTheProvidersReadsDroppedWithNoButtonAndNoWarning(t *testing.T) {
	report := sources.PodReport{Job: "sample-dev-1", Body: bodyOf(sources.PodBody{IdleS: 52 * 60, Unpushed: yes(false), Turn: "over"})}
	shown := func(listed sources.Result, last sources.Result) View {
		return decide(listed, poolOf(leased("sample-dev-1", "plan-728-agent-pages", 3600)), reportsOf(report), last)
	}
	for _, kind := range []string{"drop", "drop_force"} {
		view := shown(machines(), endedDrop(kind+":sample-dev-1", 0, ""))
		row := view.Now.Pods.Rows[0]
		if row.Sub != "Session · dropped" || row.Dot != "" || row.Tone != "" || row.Drop != nil || dropIDs(view) != "" || strings.Join(row.Detail, "|") != "Not in the provider's list" {
			t.Errorf("%s ended well and the provider has let it go: %+v", kind, row)
		}
		for _, w := range view.Warnings {
			for _, a := range w.Actions {
				t.Errorf("%s: a dropped pod is warned of: %+v", kind, a)
			}
		}
	}
	const usual = "Session · idle 52m · not removed"
	for name, view := range map[string]View{
		"a provider still lists it":    shown(machines(sessionPod("sample-dev-1", 3600)), endedDrop("drop:sample-dev-1", 0, "")),
		"the drop failed":              shown(machines(), endedDrop("drop:sample-dev-1", 3, "dev_pod: STOPPED: x")),
		"another pod was dropped":      shown(machines(), endedDrop("drop:sample-dev-2", 0, "")),
		"another command ended well":   shown(machines(), endedDrop("stop:droplet", 0, "")),
		"its drop has no known ending": shown(machines(), ok("activity", "Last command", sources.Activity{Found: true, Action: "drop:sample-dev-1"})),
	} {
		if row := view.Now.Pods.Rows[0]; row.Sub != usual || row.Drop == nil {
			t.Errorf("%s: the row stays as it was, with its Drop: %+v", name, row)
		}
	}
}

func TestSeveralPodsInOneRedBannerEachHaveTheirOwnDropAndASessionWithUnpushedWorkHasNoneThere(t *testing.T) {
	long := &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: 52 * 60, Unpushed: yes(false), Turn: "over"})}
	view := decide(machines(sessionPod("sample-dev-1", 7200), sessionPod("sample-dev-2", 7200)), reportsOf(
		sources.PodReport{Job: "sample-dev-1", Body: long.Body}, sources.PodReport{Job: "sample-dev-2", Body: bodyOf(sources.PodBody{IdleS: 70 * 60, Unpushed: yes(true), Turn: "over"})}),
		poolOf(leased("sample-dev-1", "plan-930-prune-cards", 7200), leased("sample-dev-2", "plan-817-pod-progress", 7200)))
	var red, amber []Action
	for _, w := range view.Warnings {
		if w.Level == Red {
			red = append(red, w.Actions...)
		} else {
			amber = append(amber, w.Actions...)
		}
	}
	if len(red) != 1 || red[0].Label != "Drop…" || len(amber) != 0 {
		t.Errorf("the pushed one is named red with a Drop, the unpushed one amber with none: %+v %+v", red, amber)
	}
	both := decide(machines(sessionPod("sample-dev-1", 7200), sessionPod("sample-dev-2", 7200)), reportsOf(
		sources.PodReport{Job: "sample-dev-1", Body: long.Body}, sources.PodReport{Job: "sample-dev-2", Body: long.Body}),
		poolOf(leased("sample-dev-1", "plan-930-prune-cards", 7200), leased("sample-dev-2", "plan-817-pod-progress", 7200)))
	var labels []string
	for _, a := range both.Warnings[0].Actions {
		labels = append(labels, a.Label)
	}
	if strings.Join(labels, " ") != "Drop plan-930-prune-cards… Drop plan-817-pod-progress…" {
		t.Errorf("with several pods one Drop for each, labelled by name: %q", labels)
	}
	open := both.Now.Pods.Rows[0]
	if open.Key != "sample-dev-1" || len(open.Detail) != 2 || open.Detail[0] != "CPU pod · RunPod · $0.13/h" || open.Detail[1] != "Everything is pushed" {
		t.Errorf("the open row says machine, provider and price, and the unpushed work: %+v", open)
	}
}

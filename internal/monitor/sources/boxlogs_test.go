package sources

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

// logDeps are the Monitor's readings for these listed repositories (each project named as its repository's last part), with
// GitHub saying nothing was spent in any comment, so a day's spend is what the log store says.
func logDeps(t *testing.T, repositories ...string) Deps {
	t.Helper()
	routes := map[string]recorded{"POST " + apiRoot + "/app/installations/7/access_tokens": okReply(`{"token": "ghs_secrettoken", "expires_at": "2026-12-04T11:00:00Z"}`)}
	var listed []Project
	for _, repo := range repositories {
		routes["GET "+apiRoot+"/repos/"+repo+"/installation"] = okReply(`{"id": 7}`)
		routes["GET "+apiRoot+"/repos/"+repo+"/issues/comments?since="+now.Format("2006-01-02")+"T00:00:00Z&per_page=100&page=1"] = okReply("[]")
		listed = append(listed, Project{Project: settings.Project{Name: repo[strings.LastIndex(repo, "/")+1:], Repository: repo, Landing: new(bool)}})
	}
	h := &fakeHTTP{routes: routes}
	return Deps{Projects: listed, HTTP: h.client(), Now: func() time.Time { return now },
		Secrets: secretsOf(map[string]string{keyGitHubClient: "Iv1.abc", keyGitHubKeyFile: keyFile(t), keyGitHubOwner: "owner"})}
}

// logReadings reads every source of the log store and of the day's spend, by name.
func logReadings(d Deps) map[string]Result {
	out := map[string]Result{}
	for _, s := range Sources(d) {
		if kind, _ := KindOf(s.Source.Name()); kind == "sweeps" || kind == "pod_records" || kind == "spend" {
			out[s.Source.Name()] = ReadSafely(s.Source)
		}
	}
	return out
}

// logOf is a place in the log store with one scheduled run and one map caretaker pass of today, at these costs.
func logOf(f *fakeGit, place, sweep, job, pass string) {
	day, id := now.Format("2006-01-02"), now.Format("20060102")+"-010000"
	f.answers["list "+place+"scheduled/"] = place + "scheduled/" + id + "-a/job.json\t9"
	f.answers["get "+place+"scheduled/"+id+"-a/job.json"] = `{"run_id": "` + id + `-a", "started_utc": "` + day + `T01:00:00Z", "cost_usd": ` + job + `, "scheduled": true}`
	f.answers["list "+place+"sweeps/"] = place + "sweeps/" + sweep + "/" + id + ".json\t9"
	f.answers["get "+place+"sweeps/"+sweep+"/"+id+".json"] = `{"sweep": "` + sweep + `", "task": "map-caretaker", "run_id": "` + id + `", "started": "` + day + `T01:00:00Z", "result": "ok", "cost_usd": ` + pass + `}`
}

func TestEachProductsSweepsAndScheduledSpendCountForItsOwnProjectOnly(t *testing.T) {
	f := &fakeGit{answers: map[string]string{}}
	logOf(f, "ci-logs/", "root-map", "0.25", "0.5")
	logOf(f, "ci-logs/second/", "second-map", "2", "4")
	logOf(f, "ci-logs/unlisted/", "unlisted-map", "64", "128")
	// The listing is recursive: a product placed at "sweeps" has its records below the root product's sweeps folder.
	f.answers["list ci-logs/sweeps/"] += "\nci-logs/sweeps/sweeps/root-map/" + now.Format("20060102") + "-010000.json\t9"
	d := logDeps(t, "acme/app", "Acme/Other", "acme/plain")
	d.Store = f.store
	d.Central = &project.Box{Products: []project.Product{{Repository: "acme/app", LogPrefix: "."},
		{Repository: "acme/other", LogPrefix: "second"}, {Repository: "acme/nobody", LogPrefix: "unlisted"}}}
	got := logReadings(d)
	for name, want := range map[string]struct {
		sweep string
		spent float64
	}{"app": {"root-map", 0.75}, "Other": {"second-map", 6}} {
		sweeps, _ := Value[Sweeps](got[SourceName("sweeps", name)])
		spend, ok := Value[SpendToday](got[SourceName("spend", name)])
		if len(sweeps.Records) != 1 || sweeps.Records[0].Sweep != want.sweep || sweeps.Project != name || !ok || spend.Spent != want.spent || spend.ScheduledUnread {
			t.Errorf("%s: sweeps %+v, spend %+v", name, sweeps, got[SourceName("spend", name)])
		}
	}
	plain, ok := Value[SpendToday](got[SourceName("spend", "plain")])
	if _, read := got[SourceName("sweeps", "plain")]; read || !ok || plain.Spent != 0 || plain.ScheduledUnread {
		t.Errorf("a project that is no product reads no log: %+v", plain)
	}
	if calls := strings.Join(f.calls, "\n"); strings.Contains(calls, "unlisted") {
		t.Errorf("a product with no listed project is read: %s", calls)
	}
}

func TestPodRecordsAreReadOnceAndAPullRequestLinksOnlyWhereTheBoxFileHasOneProduct(t *testing.T) {
	month := "list ci-logs/pods/" + now.Format("2006-01") + "/" // the first month records can exist in: the only one asked
	for name, c := range map[string]struct {
		products []project.Product
		repo     string
	}{
		"one product":      {[]project.Product{{Repository: "acme/app", LogPrefix: "place"}}, "acme/app"},
		"several products": {[]project.Product{{Repository: "acme/app", LogPrefix: "."}, {Repository: "acme/other", LogPrefix: "place"}}, ""},
	} {
		f := &fakeGit{answers: map[string]string{month: ""}}
		d := logDeps(t, "acme/app", "acme/other")
		d.Store, d.Central = f.store, &project.Box{Products: c.products}
		records, ok := Value[PodRecords](logReadings(d)["pod_records"])
		if !ok || records.Repo != c.repo {
			t.Errorf("%s: %+v, want the repository %q", name, records, c.repo)
		}
		if n := strings.Count(strings.Join(f.calls, "\n")+"\n", month+"\n"); n != 1 {
			t.Errorf("%s: the records are listed %d times", name, n)
		}
	}
}

func TestABoxFileOrALogStoreThatCannotBeReadIsCantTellAndTodaysSpendIsNeverShownAsComplete(t *testing.T) {
	box := &project.Box{Products: []project.Product{{Repository: "acme/app", LogPrefix: "."}}}
	for name, broken := range map[string]Deps{
		"box file":  {CentralErr: errors.New("the box file cannot be read")},
		"log store": {Central: box, Store: func(...string) (int, string) { return 1, "no answer" }},
	} {
		d := logDeps(t, "acme/app")
		d.Central, d.CentralErr, d.Store = broken.Central, broken.CentralErr, broken.Store
		got := logReadings(d)
		if !got["sweeps:app"].CantTell || !got["pod_records"].CantTell {
			t.Errorf("%s: sweeps %+v, pods %+v", name, got["sweeps:app"], got["pod_records"])
		}
		if spend, ok := Value[SpendToday](got["spend:app"]); !ok || !spend.ScheduledUnread {
			t.Errorf("%s: the spend is shown as complete: %+v", name, got["spend:app"])
		}
	}
	got := logReadings(logDeps(t, "acme/app"))
	if spend, ok := Value[SpendToday](got["spend:app"]); len(got) != 1 || !ok || spend.ScheduledUnread {
		t.Errorf("a computer with no box file has no such readings: %+v", got)
	}
}

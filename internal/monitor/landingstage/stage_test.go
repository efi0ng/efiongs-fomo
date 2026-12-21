package landingstage

import (
	"testing"
	"time"
)

func TestStepWordsReadTheRecordsOfTheLandingStageTests(t *testing.T) {
	at := time.Date(2026, 11, 25, 12, 6, 0, 0, time.UTC)
	started := "2026-11-25T12:00:00+00:00"
	wait := Waiting + "RTX PRO 4000"
	cases := []struct{ name, record, want string }{
		{"percent and run time", `{"stage":"running the tests","progress":45,"started":"` + started + `"}`, "running the tests, 45% · 6 min"},
		{"a whole record", `{"pr":42,"plan":"sample-plan","head":"0123456789abcdef","kind":"pod","started":"` + started + `","stage":"running the tests","stage_started":"2026-11-25T12:02:00+00:00","progress":45}`, "running the tests, 45% · 6 min"},
		{"first minute", `{"stage":"renting a GPU machine","started":"2026-11-25T12:05:40+00:00"}`, "renting a GPU machine · under 1 min"},
		{"hours", `{"stage":"merging","started":"2026-11-25T10:50:00+00:00"}`, "merging · 1 h 16 min"},
		{"no start", `{"stage":"running the tests","progress":3}`, "running the tests, 3%"},
		{"a float is no percent", `{"stage":"running the tests","progress":45.0}`, "running the tests"},
		{"no stage", `{"pr":5,"started":"` + started + `"}`, ""},
		{"wait under a minute", `{"stage":"` + wait + `","stage_started":"2026-11-25T12:05:30+00:00","started":"` + started + `"}`, wait + " (under 1 min) · 6 min"},
		{"wait one minute", `{"stage":"` + wait + `","stage_started":"2026-11-25T12:05:00+00:00","started":"` + started + `"}`, wait + " (1 min) · 6 min"},
		{"wait two minutes", `{"stage":"` + wait + `","stage_started":"2026-11-25T12:04:00+00:00","started":"` + started + `"}`, wait + " (2 min) · 6 min"},
		{"a clock behind is clamped", `{"stage":"` + wait + `","stage_started":"2026-11-25T12:09:00+00:00","started":"` + started + `"}`, wait + " (under 1 min) · 6 min"},
		{"a naive time gives no minutes", `{"stage":"` + wait + `","stage_started":"2026-11-25T12:04:00","started":"` + started + `"}`, wait + " · 6 min"},
		{"no stage_started gives no minutes", `{"stage":"` + wait + `","started":"` + started + `"}`, wait + " · 6 min"},
		{"only a wait has minutes", `{"stage":"merging","stage_started":"2026-11-25T12:04:00+00:00","started":"` + started + `"}`, "merging · 6 min"},
	}
	for _, c := range cases {
		rec, err := Decode([]byte(c.record))
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got := StepWords(rec, at); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if _, err := Decode([]byte(`"text"`)); err == nil {
		t.Error("a string is not a record")
	}
	if _, err := Decode([]byte(`null`)); err == nil {
		t.Error("null is not a record")
	}
}

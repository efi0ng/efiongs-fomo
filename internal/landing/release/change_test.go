package release

import (
	"reflect"
	"strings"
	"testing"
)

func TestNextTagTakesTheLargestStepOfTheNewestTagByNumber(t *testing.T) {
	cases := []struct {
		tags  []string
		steps []string
		want  string
	}{
		{nil, []string{"MAJOR"}, "t-v1.0.0"},
		{[]string{"t-v1.2.3", "t-v1.10.0", "t-v1.9.9"}, []string{"PATCH"}, "t-v1.10.1"},
		{[]string{"t-v1.2.3"}, []string{"PATCH", "MINOR", "PATCH"}, "t-v1.3.0"},
		{[]string{"t-v1.2.3"}, []string{"MINOR", "MAJOR"}, "t-v2.0.0"},
		{[]string{"v5.0.0", "t-v1.2.3-rc1", "xt-v9.0.0"}, []string{"PATCH"}, "t-v1.0.0"},
	}
	for _, tc := range cases {
		if got, _ := toolsLine.NextTag(tc.tags, tc.steps); got != tc.want {
			t.Errorf("%v %v: %s, want %s", tc.tags, tc.steps, got, tc.want)
		}
	}
}

func TestMakeWritesTheSectionAboveTheNewestAndNamesWhatItUsed(t *testing.T) {
	texts := map[string]string{"chg/b-plan.md": "\xef\xbb\xbfMINOR\n\nSecond.\n", "chg/a-plan.md": "PATCH\r\nFirst.\r\n", "chg/README.md": "not one", "chg/sub/x.md": "not one", "other/y.md": "PATCH\nn\n"}
	made, err := toolsLine.Make([]string{"t-v1.4.2"}, texts, "# Changes\n\n## t-v1.4.2 — 2026-01-01\n\nold\n", "2026-12-19")
	if err != nil {
		t.Fatal(err)
	}
	wantLog := "# Changes\n\n## t-v1.5.0 — 2026-12-19\n\nShipped: a-plan, b-plan.\n\nFirst.\n\nSecond.\n\nRollback: `t-v1.4.2`.\n\n## t-v1.4.2 — 2026-01-01\n\nold\n"
	if made.Tag != "t-v1.5.0" || made.Changelog != wantLog || !reflect.DeepEqual(made.Delete, []string{"chg/a-plan.md", "chg/b-plan.md"}) ||
		made.TagMessage != "t-v1.5.0\n\nShips: a-plan, b-plan.\nRollback target: t-v1.4.2.\n" {
		t.Errorf("%+v", made)
	}
	if none, err := toolsLine.Make(nil, map[string]string{"chg/README.md": "x"}, "", "2026-12-19"); none != nil || err != nil {
		t.Errorf("nothing waits: %v %v", none, err)
	}
}

func TestAChangeFileThatIsNotWellFormedIsRefusedByPath(t *testing.T) {
	for text, want := range map[string]string{"": "not ''.", "BIG\nx": "not 'BIG'.", "PATCH\n  \n": "no notes below the PATCH line."} {
		if _, err := ParseChangeFile("chg/p.md", text); err == nil || !strings.HasPrefix(err.Error(), "chg/p.md: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestMissingChangeFilesNamesOnePathForEachLineTouchedWithoutItsOwn(t *testing.T) {
	lines := []Line{toolsLine, shippedLine}
	got := MissingChangeFiles(lines, []string{"src/a.go", `app\b.go`, "ship/plan-x.md", "docs/x.md"}, "plan-x")
	if !reflect.DeepEqual(got, []string{"chg/plan-x.md"}) {
		t.Errorf("%v", got)
	}
	if got := MissingChangeFiles(lines, []string{"src/a.go", "app/b.go", "chg/plan-x.md", "ship/plan-x.md"}, "plan-x"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

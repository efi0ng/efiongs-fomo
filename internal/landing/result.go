package landing

import (
	"encoding/json"
	"sort"
)

// ExitCodes are what the pod's script reports, one outcome per way a run can end, and the exit status each gives. The
// start script is told them as EXIT_<OUTCOME>, so the numbers live only here.
var ExitCodes = map[string]int{"landed": 0, "suite_red": 10, "gate_red": 11, "static_red": 13, "master_moved": 12, "git_failed": 14,
	"setup_failed": 20, "merge_conflict": 15, "head_moved": 16, "verified": 17, "tested": 18}

func sortedOutcomes() []string {
	names := make([]string, 0, len(ExitCodes))
	for name := range ExitCodes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

var (
	resultInts      = []string{"suite_rc", "static_rc", "gate_rc", "rerun_rc"}                   // exit statuses, when the result has them
	resultTestLists = []string{"failed_tests", "flaky_accepted", "rerun_passed", "rerun_failed"} // lists of node ids, when it has them
)

// ResultProblem is why text is no result, or "" when it is one: valid JSON, an object with a known outcome, and the
// types the verdict reads. Whether a result counts is the verdict's.
func ResultProblem(text []byte) string {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(text, &doc); err != nil {
		if json.Valid(text) {
			return "it is not an object"
		}
		return err.Error()
	}
	if doc == nil {
		return "it is not an object"
	}
	var outcome string
	if json.Unmarshal(doc["outcome"], &outcome) != nil {
		return "it has no known outcome"
	}
	if _, known := ExitCodes[outcome]; !known {
		return "it has no known outcome"
	}
	for _, name := range resultInts {
		if raw, has := doc[name]; has {
			var n int // 5.0 and 1e2 are numbers but not the integers a pod writes
			if isNull(raw) || json.Unmarshal(raw, &n) != nil {
				return name + " is not an integer"
			}
		}
	}
	lists := map[string]map[string]bool{}
	for _, name := range resultTestLists {
		raw, has := doc[name]
		if !has {
			continue
		}
		tests, ok := stringList(raw)
		if !ok {
			return name + " is not a list of test ids"
		}
		lists[name] = map[string]bool{}
		for _, t := range tests {
			lists[name][t] = true
		}
	}
	if raw, has := doc["commit"]; has {
		var s string
		if isNull(raw) || json.Unmarshal(raw, &s) != nil {
			return "commit is not text"
		}
	}
	for t := range lists["rerun_passed"] {
		if lists["rerun_failed"][t] {
			return "a test is named as both passed and failed on the rerun"
		}
	}
	return ""
}

func isNull(raw json.RawMessage) bool { return string(raw) == "null" }

// stringList is a JSON list of text; ok is false for anything else, a null element and a null list included (a Go
// string would take null as "").
func stringList(raw json.RawMessage) (list []string, ok bool) {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return nil, false
	}
	list = make([]string, len(items))
	for i, item := range items {
		if !isText(item) || json.Unmarshal(item, &list[i]) != nil {
			return nil, false
		}
	}
	return list, true
}

// isText is a JSON string: not null, which a Go string would take as "".
func isText(raw json.RawMessage) bool { return len(raw) > 0 && raw[0] == '"' }

package pytest

import (
	"reflect"
	"strings"
	"testing"
)

// innerRun is what a failed test that ran pytest inside itself leaves in the outer run's FAILURES section.
const innerRun = `----------------------------- Captured stdout call -----------------------------
============================= test session starts ==============================
=================================== FAILURES ===================================
inner failure text
=========================== short test summary info ============================
FAILED test_inner.py::test_user[2] - RuntimeError
ERROR test_inner.py::test_user[2] - AssertionError
=============== 1 failed, 1 passed, 1 error in 0.10s ================
`

const outerRun = `============================= test session starts ==============================
=================================== FAILURES ===================================
__________________________________ test_one ___________________________________
first failure text
` + innerRun + `__________________________________ test_two ___________________________________
second failure text
` + innerRun + `=========================== short test summary info ============================
FAILED catch/test_a.py::test_one - assert 1 == 2
FAILED catch/test_a.py::test_two
ERROR catch/test_a.py::test_three - OSError
======================== 2 failed, 1 error in 12.79s ========================
`

func TestTheFailedTestsAreTheOuterRunsWhenATestRunsPytestInsideItself(t *testing.T) {
	want := []string{"catch/test_a.py::test_one", "catch/test_a.py::test_two", "catch/test_a.py::test_three"}
	if got := Failed(outerRun); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q, want %q", got, want)
	}
}

func TestTheFailureTextGoesPastAnInnerRunsSummaryAndStopsAtTheOuterOne(t *testing.T) {
	got := FailureOutput(outerRun, 20000)
	for _, want := range []string{"first failure text", "second failure text"} {
		if !strings.Contains(got, want) {
			t.Errorf("the failure text lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "FAILED catch/") {
		t.Errorf("the failure text holds the outer summary:\n%s", got)
	}
}

func TestOutputWithOneSummaryOrNoneIsReadAsBefore(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		want []string
	}{
		"one summary, a log line above it": {"ERROR a captured log line\n=== short test summary info ===\nFAILED t::a - x\nFAILED t::a - x\nERROR t::b\n=== 1 failed, 1 error in 1.00s ===\nFAILED t::after\n", []string{"t::a", "t::b"}},
		"no summary":                       {"FAILED t::a - x\nsome text\nERROR t::b\n", []string{"t::a", "t::b"}},
		"nothing failed":                   {"=== 2 passed in 1.00s ===\n", nil},
	} {
		if got := Failed(c.out); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Failed = %q, want %q", name, got, c.want)
		}
	}
}

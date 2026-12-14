package domain

import "testing"

func TestManualExecution(t *testing.T) {
	for _, tc := range []struct {
		overall, step, comment string
		valid                  bool
	}{
		{"passed", "passed", "", true}, {"passed", "failed", "", false}, {"passed", "blocked", "why", false}, {"failed", "failed", "", true}, {"blocked", "blocked", " ", false}, {"blocked", "blocked", "offline", true}, {"skipped", "untested", "", true}, {"untested", "passed", "", false}, {"passed", "other", "", false},
	} {
		r := ManualResult{Status: tc.overall, Steps: []StepResult{{Status: tc.step, Comment: tc.comment}}}
		if (r.Validate(1) == nil) != tc.valid || r.Validate(0) == nil {
			t.Errorf("invalid validation for %+v", tc)
		}
	}
	r := ManualResult{Status: "passed", DurationMs: -1, Steps: []StepResult{}}
	if r.Validate(0) == nil {
		t.Fatal("negative duration")
	}
	first := CurrentResult{Sequence: 1, Status: "failed", DurationMs: 100}
	next := first.Supersede(ManualResult{Status: "passed", DurationMs: 45})
	p := ProgressOf([]CurrentResult{next, {Status: "skipped", Sequence: 1}, {}})
	if first.Status != "failed" || next.Sequence != 2 || next.Status != "passed" || p.DurationMs != 45 || p.Executed != 2 || p.BasisPoints != 6667 {
		t.Fatal(first, next, p)
	}
	if !Negative("blocked") || !Negative("failed") || Negative("skipped") || Negative("passed") || !DefectTransition("open", "resolved") || !DefectTransition("resolved", "open") || DefectTransition("open", "open") || DefectTransition("open", "lost") {
		t.Fatal("defect lifecycle")
	}
}

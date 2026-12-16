package domain

import "testing"

func TestRunReport(t *testing.T) {
	empty := Counts{}.Metrics()
	if empty.Progress != nil || empty.PassRate != nil || empty.Total != 0 {
		t.Fatal(empty)
	}
	skipped := Counts{Skipped: 2}.Metrics()
	if skipped.PassRate != nil || *skipped.Progress != 10000 {
		t.Fatal(skipped)
	}
	partial := Counts{Passed: 1, Failed: 1, Blocked: 1, Skipped: 1, Untested: 2}.Metrics()
	if partial.Total != 6 || *partial.Progress != 6667 || *partial.PassRate != 3333 {
		t.Fatal(partial)
	}
	if got := *(Counts{Passed: 1, Failed: 31}.Metrics().PassRate); got != 313 {
		t.Fatal(got)
	}
	var counts Counts
	counts.Add("passed", 1, 50, 1)
	counts.Add("blocked", 1, 100, 0)
	if counts.RetryCount != 1 || counts.DurationMS != 150 || counts.Failed != 0 || *counts.Metrics().PassRate != 5000 {
		t.Fatal(counts)
	}
}

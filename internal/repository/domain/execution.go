package domain

import "strings"

type StepResult struct {
	Status  string `json:"status"`
	Comment string `json:"comment"`
}

type ManualResult struct {
	Status     string       `json:"status"`
	DurationMs int64        `json:"durationMs"`
	Comment    string       `json:"comment"`
	Steps      []StepResult `json:"steps"`
}

func Negative(status string) bool { return status == "failed" || status == "blocked" }
func finalStatus(status string) bool {
	return Negative(status) || status == "passed" || status == "skipped"
}

func (r ManualResult) Validate(count int) error {
	// Even a 100-case sum must fit an exact JavaScript integer.
	if !finalStatus(r.Status) || r.DurationMs < 0 || r.DurationMs > 90071992547409 || !validText(r.Comment, MaxTextRunes) || len(r.Steps) != count {
		return ErrInvalidInput
	}
	size := len(r.Comment)
	for _, step := range r.Steps {
		size += len(step.Comment)
		if !validText(step.Comment, MaxTextRunes) || size > MaxDocumentTextBytes || (!finalStatus(step.Status) && step.Status != "untested") ||
			(step.Status == "blocked" && strings.TrimSpace(step.Comment) == "") ||
			(r.Status == "passed" && Negative(step.Status)) {
			return ErrInvalidInput
		}
	}
	return nil
}

type CurrentResult struct {
	Sequence   int32  `json:"sequence"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
}

func (c CurrentResult) Supersede(r ManualResult) CurrentResult {
	return CurrentResult{Sequence: c.Sequence + 1, Status: r.Status, DurationMs: r.DurationMs}
}

type Progress struct {
	Executed    int   `json:"executed"`
	BasisPoints int   `json:"basisPoints"`
	DurationMs  int64 `json:"durationMs"`
}

func ProgressOf(cases []CurrentResult) Progress {
	var p Progress
	for _, c := range cases {
		if c.Sequence > 0 {
			p.Executed++
			p.DurationMs += c.DurationMs
		}
	}
	if n := len(cases); n > 0 {
		p.BasisPoints = (p.Executed*10000 + n/2) / n
	}
	return p
}
func DefectTransition(from, to string) bool {
	return from == "open" && to == "resolved" || from == "resolved" && to == "open"
}

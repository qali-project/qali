package domain

type Counts struct {
	Passed     int   `json:"passed"`
	Failed     int   `json:"failed"`
	Blocked    int   `json:"blocked"`
	Skipped    int   `json:"skipped"`
	Untested   int   `json:"untested"`
	DurationMS int64 `json:"durationMs"`
	RetryCount int   `json:"retryCount"`
}

type Metrics struct {
	Counts
	Total    int  `json:"total"`
	Progress *int `json:"progress"`
	PassRate *int `json:"passRate"`
}

// Add consumes a group of current results and the number of superseded attempts.
func (c *Counts) Add(status string, n int, ms int64, retries int) {
	switch status {
	case "passed":
		c.Passed += n
	case "failed":
		c.Failed += n
	case "blocked":
		c.Blocked += n
	case "skipped":
		c.Skipped += n
	case "untested":
		c.Untested += n
	}
	c.DurationMS += ms
	c.RetryCount += retries
}

func rate(n, d int) *int {
	if d == 0 {
		return nil
	}
	bp := (n*10000 + d/2) / d
	return &bp
}

func (c Counts) Metrics() Metrics {
	scored := c.Passed + c.Failed + c.Blocked
	executed := scored + c.Skipped
	total := executed + c.Untested
	return Metrics{Counts: c, Total: total, Progress: rate(executed, total), PassRate: rate(c.Passed, scored)}
}

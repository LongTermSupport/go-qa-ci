package runners

import "time"

// OverShare is the packages whose time is over a third of limit, longest first.
func (t Timings) OverShare(limit time.Duration) []Timing {
	return nil
}

// judgeTime says what the run's package times mean for the limit in effect.
func (p TestPlan) judgeTime(timings Timings) (string, error) {
	return "", nil
}

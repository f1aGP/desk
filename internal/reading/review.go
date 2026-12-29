package reading

import "time"

// Review is a local reminder, not an estimate of ability. Replaying dated
// attempts makes a disputed grade reversible without maintaining a second log.
type Review struct {
	Streak int   `json:"streak"`
	Due    int64 `json:"due"` // Unix seconds. Zero = no dated practice yet.
}

func (c StudyCard) ReviewPlan() *Review {
	if c.Memory == "" || c.Stale || c.Resolved {
		return nil
	}
	intervals := [...]int{1, 3, 7, 14, 30}
	var plan Review
	for _, a := range c.Attempts {
		switch a.Result {
		case "match":
			days := intervals[min(plan.Streak, len(intervals)-1)]
			plan.Streak++
			plan.Due = a.AnsweredAt
			if a.AnsweredAt > 0 {
				plan.Due = time.Unix(a.AnsweredAt, 0).AddDate(0, 0, days).Unix()
			}
		case "retry", "unsure":
			plan = Review{Due: a.AnsweredAt}
		}
	}
	return &plan
}

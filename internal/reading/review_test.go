package reading

import (
	"testing"
	"time"
)

func TestReviewReplaysEvidence(t *testing.T) {
	c := StudyCard{}
	if c.ReviewPlan() != nil {
		t.Fatal("reminder without confirmation")
	}
	c.Memory = "process scheduling"
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.Local)
	for i, days := range []int{1, 3, 7, 14, 30, 30} {
		c.Attempts = append(c.Attempts, StudyQuiz{AnsweredAt: now.Unix(), Result: "match"})
		now = now.AddDate(0, 0, days)
		if got := c.ReviewPlan(); got.Streak != i+1 || got.Due != now.Unix() {
			t.Fatal(got)
		}
	}
	c.Attempts = append(c.Attempts, StudyQuiz{AnsweredAt: now.Unix(), Result: "unsure"})
	if got := c.ReviewPlan(); got.Streak != 0 || got.Due != now.Unix() {
		t.Fatal(got)
	}
	c.Attempts[len(c.Attempts)-1].Result = "disputed"
	if c.ReviewPlan().Streak != 6 {
		t.Fatal("disputed answer changed reminder")
	}
	c.Resolved = true
	if c.ReviewPlan() != nil {
		t.Fatal("resolved reminder still active")
	}
}

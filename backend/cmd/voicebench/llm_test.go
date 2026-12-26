package main

import (
	"testing"
	"time"
)

func TestRuleBreaks(t *testing.T) {
	if got := ruleBreaks("What did you own in that migration?"); len(got) != 0 {
		t.Errorf("clean reply flagged: %v", got)
	}
	if got := ruleBreaks("Why Kafka? And why not SQS?"); len(got) != 1 || got[0] != "several questions" {
		t.Errorf("got %v", got)
	}
	if got := ruleBreaks("**Great**, tell me more."); len(got) != 1 {
		t.Errorf("markdown not flagged: %v", got)
	}
	long := ""
	for i := 0; i < 50; i++ {
		long += "word "
	}
	if got := ruleBreaks(long); len(got) != 1 {
		t.Errorf("long reply not flagged: %v", got)
	}
}

func TestHasSentence(t *testing.T) {
	if hasSentence("What was your") || !hasSentence("What was your part in it? And") {
		t.Error("sentence detection wrong")
	}
}

func TestStats(t *testing.T) {
	var s stats
	for i := 1; i <= 100; i++ {
		s.add(time.Duration(i) * time.Millisecond)
	}
	if s.pct(50) != 50*time.Millisecond || s.pct(95) != 95*time.Millisecond {
		t.Errorf("p50 %v p95 %v", s.pct(50), s.pct(95))
	}
}

package voice

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestUnfinished(t *testing.T) {
	for _, s := range []string{"I led the migration and", "We chose Kafka because", "So, um", "Then I...", "It went well,", "The team was"} {
		if !Unfinished(s) {
			t.Errorf("%q should look unfinished", s)
		}
	}
	for _, s := range []string{"", "I led the migration.", "Did it work?", "It cut latency in half", "That is all!", "We shipped in March"} {
		if Unfinished(s) {
			t.Errorf("%q should look finished", s)
		}
	}
	if EndWait("I think that", DefaultEndWait, DefaultEndWaitLong) != DefaultEndWaitLong || EndWait("Done.", DefaultEndWait, DefaultEndWaitLong) != DefaultEndWait {
		t.Error("EndWait picks the wrong wait")
	}
	_ = time.Second
}

func push(s *Splitter, pieces ...string) []string {
	var out []string
	for _, p := range pieces {
		out = append(out, s.Push(p)...)
	}
	if f := s.Flush(); f != "" {
		out = append(out, f)
	}
	return out
}

func TestSplitterSentencesAcrossPieces(t *testing.T) {
	got := push(&Splitter{}, "Thanks for that. What was ", "your own part in the mig", "ration? And how did you measure it")
	want := []string{"Thanks for that.", "What was your own part in the migration?", "And how did you measure it"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestSplitterFirstPhraseGoesEarlyAtComma(t *testing.T) {
	var s Splitter
	got := s.Push("That migration sounds like a big step, and I would like to hear about the risks. Next")
	if len(got) != 2 || got[0] != "That migration sounds like a big step," {
		t.Fatalf("got %q", got)
	}
	// Only the first phrase is split early.
	got = s.Push(" thing, here we go, one two three four five six seven, ok. Done.")
	if len(got) != 1 || got[0] != "Next thing, here we go, one two three four five six seven, ok." {
		t.Fatalf("later phrases must wait for a sentence end: %q", got)
	}
}

func TestSplitterKeepsDecimalsAndAbbreviations(t *testing.T) {
	got := push(&Splitter{}, "It dropped to 3.5 seconds, e.g. after caching. Mr. Rao agreed.")
	want := []string{"It dropped to 3.5 seconds, e.g. after caching.", "Mr. Rao agreed."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestSplitterNeverSpeaksMarkdown(t *testing.T) {
	got := push(&Splitter{}, "**Great.** Tell me more about `Kafka`.\n- first point\n- second point")
	for _, c := range got {
		if strings.ContainsAny(c, "*`#") || strings.HasPrefix(c, "-") {
			t.Errorf("markdown in speech: %q", c)
		}
	}
	if len(push(&Splitter{}, "```\n---\n")) != 0 {
		t.Error("a chunk with no words must be dropped")
	}
}

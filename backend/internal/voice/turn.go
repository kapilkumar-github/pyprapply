package voice

import (
	"strings"
	"time"
	"unicode"
)

// Turn-taking (PRD section 6.6). Cutting someone off mid-thought is worse than replying half a second late.

const (
	DefaultEndWait     = 700 * time.Millisecond
	DefaultEndWaitLong = 2500 * time.Millisecond
)

var trailing = map[string]bool{
	"and": true, "so": true, "but": true, "because": true, "or": true, "then": true, "which": true, "that": true, "if": true,
	"to": true, "the": true, "a": true, "an": true, "of": true, "with": true, "for": true, "in": true, "on": true, "like": true,
	"um": true, "uh": true, "umm": true, "uhh": true, "er": true, "well": true, "actually": true, "basically": true, "i": true,
	"we": true, "my": true, "is": true, "was": true, "are": true, "when": true, "where": true, "while": true, "as": true,
}

// Unfinished says whether the text so far looks like the speaker is mid-thought.
func Unfinished(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if strings.HasSuffix(t, "...") || strings.HasSuffix(t, "…") || strings.HasSuffix(t, ",") || strings.HasSuffix(t, "-") {
		return true
	}
	words := strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' })
	if len(words) == 0 {
		return false
	}
	last := words[len(words)-1]
	if strings.HasSuffix(t, ".") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, "!") {
		return false
	}
	return trailing[last]
}

// EndWait is how long to wait in silence before treating the answer as finished.
func EndWait(text string, short, long time.Duration) time.Duration {
	if Unfinished(text) {
		return long
	}
	return short
}

// Sentence splitting for speech. Text arrives from the model in small pieces; Kokoro wants whole phrases. The first phrase goes out
// early, at a comma after enough words, because the time to first audio grows with its length (docs/ai-interviewer.md).

const firstPhraseWords = 6

var abbreviations = map[string]bool{"e.g": true, "i.e": true, "mr": true, "mrs": true, "ms": true, "dr": true, "vs": true, "etc": true, "approx": true}

type Splitter struct {
	buf   string
	count int // phrases emitted so far
}

// Push adds model text and returns the phrases that are complete.
func (s *Splitter) Push(piece string) []string {
	s.buf += piece
	var out []string
	for {
		i := s.boundary()
		if i < 0 {
			return out
		}
		chunk := strings.TrimSpace(s.buf[:i])
		s.buf = strings.TrimLeft(s.buf[i:], " \t\n")
		if c := speakable(chunk); c != "" {
			out = append(out, c)
			s.count++
		}
	}
}

// Flush returns whatever is left at the end of the reply.
func (s *Splitter) Flush() string {
	c := speakable(strings.TrimSpace(s.buf))
	s.buf = ""
	return c
}

// boundary is the index just after the next phrase end, or -1.
func (s *Splitter) boundary() int {
	r := []rune(s.buf)
	byteAt := func(n int) int { return len(string(r[:n])) }
	for i, c := range r {
		next := rune(0)
		if i+1 < len(r) {
			next = r[i+1]
		}
		switch c {
		case '.', '?', '!':
			if next == 0 || !unicode.IsSpace(next) {
				continue // "3.5", or the end of the text so far: wait for more
			}
			if c == '.' && abbreviations[lastWord(string(r[:i]))] {
				continue
			}
			return byteAt(i + 1)
		case ',', ';', ':', '—':
			if s.count == 0 && next != 0 && unicode.IsSpace(next) && len(strings.Fields(string(r[:i]))) >= firstPhraseWords {
				return byteAt(i + 1)
			}
		case '\n':
			if i > 0 {
				return byteAt(i + 1)
			}
		}
	}
	return -1
}

func lastWord(s string) string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return unicode.IsSpace(r) })
	if len(f) == 0 {
		return ""
	}
	return strings.Trim(f[len(f)-1], "(\"'")
}

// speakable removes what must never be read aloud: markdown marks, code fences and list bullets.
func speakable(s string) string {
	s = strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "*", "").Replace(s)
	s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "-•> "))
	if !strings.ContainsFunc(s, unicode.IsLetter) {
		return ""
	}
	return s
}

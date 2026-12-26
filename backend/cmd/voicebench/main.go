// Command voicebench measures the parts of the AI interviewer before they are built (slice 0 of docs/ai-interviewer-prd.md).
// It writes nothing to the database and never prints keys, prompts or user data.
//
//	go run ./cmd/voicebench banks                       count checked problems by round and level
//	go run ./cmd/voicebench ffmpeg                      ffmpeg start-up and per-chunk delay
//	go run ./cmd/voicebench speech --models DIR         VAD, Whisper and Kokoro speed and accuracy
//	go run ./cmd/voicebench load   --models DIR         many calls at once: where reply time breaks
//	go run ./cmd/voicebench llm --max-usd 0.50          streamed replies from the two models (needs INTERVIEW_OPENROUTER_API_KEY)
//
// Every subcommand prints a markdown table, ready to paste into docs/ai-interviewer.md.
package main

import (
	"fmt"
	"math"
	"os"
	"sort"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "banks":
		err = runBanks(args)
	case "ffmpeg":
		err = runFFmpeg(args)
	case "speech":
		err = runSpeech(args)
	case "load":
		err = runLoad(args)
	case "llm":
		err = runLLM(args)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "voicebench:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: voicebench banks|ffmpeg|speech|load|llm [flags]")
	os.Exit(2)
}

// stats summarises durations. Percentiles use the nearest-rank method.
type stats struct{ ds []time.Duration }

func (s *stats) add(d time.Duration) { s.ds = append(s.ds, d) }

func (s *stats) pct(p float64) time.Duration {
	if len(s.ds) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), s.ds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	return sorted[max(0, min(rank, len(sorted)-1))]
}

func (s *stats) n() int { return len(s.ds) }

func ms(d time.Duration) string { return fmt.Sprintf("%d", d.Milliseconds()) }

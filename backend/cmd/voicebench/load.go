//go:build cgo

package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"
)

type session struct {
	stt *sherpa.OfflineRecognizer
	tts *sherpa.OfflineTts
	vad *sherpa.VoiceActivityDetector
}

// runLoad runs several simulated calls at once on this machine. Each call keeps Silero listening in real time, then
// transcribes a spoken answer and starts speaking a reply, with a pause for the reply to be heard. It reports how reply
// time grows with the number of calls, which sets INTERVIEW_MAX_CALLS (PRD sections 9.2 and 16).
func runLoad(args []string) error {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	models := fs.String("models", "", "directory with the downloaded speech models")
	callsList := fs.String("calls", "1,2,3,4", "numbers of calls at once, comma separated")
	turns := fs.Int("turns", 4, "turns per call")
	threads := fs.Int("threads", 1, "threads for each engine in each call")
	stt := fs.String("stt", "base.en:int8", "Whisper model as name:quant")
	ttsVariant := fs.String("tts", "int8", "Kokoro variant")
	fs.Parse(args)
	if *models == "" {
		return errors.New("--models is required")
	}
	var levels []int
	for _, p := range splitList(*callsList) {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 {
			return fmt.Errorf("bad --calls %q", p)
		}
		levels = append(levels, n)
	}
	maxCalls := 0
	for _, n := range levels {
		maxCalls = max(maxCalls, n)
	}
	name, quant, _ := strings.Cut(*stt, ":")
	if quant == "full" {
		quant = ""
	}

	// One set of engines for each simultaneous call, as the voice service would have.
	sessions := make([]session, maxCalls)
	for i := range sessions {
		var err error
		if sessions[i].stt, err = loadSTT(*models, name, quant, *threads); err != nil {
			return err
		}
		if sessions[i].tts, err = loadTTS(*models, *ttsVariant, *threads); err != nil {
			return err
		}
		if sessions[i].vad, err = loadVAD(*models, 1); err != nil {
			return err
		}
	}
	clips, err := makeClips(sessions[0].tts, techSentences[:8], benchSpeakers[:1])
	if err != nil {
		return err
	}
	var background []float32 // what each call's VAD keeps listening to
	for _, c := range clips {
		background = append(background, c.pcm16k...)
		background = append(background, make([]float32, 8000)...)
	}

	fmt.Printf("Each call: Whisper %s, Kokoro %s, Silero; %d thread(s) per engine; %d turns; machine has %d logical CPUs available.\n\n", *stt, *ttsVariant, *threads, *turns, numCPU())
	fmt.Println("| Calls at once | Transcribe median / p95 (ms) | First reply audio median / p95 (ms) | Both median / p95 (ms) | Slowest speech speed (audio s per s of work) | Voice activity detection keeps up |")
	fmt.Println("|---|---|---|---|---|---|")
	sustained, broken := 0, false
	for _, k := range levels {
		var mu sync.Mutex
		var sttS, ttsS, both stats
		slowest := 1e9
		vadLate := false
		var wg sync.WaitGroup
		done := make(chan struct{})
		for i := 0; i < k; i++ {
			s := sessions[i]
			// Voice activity detection, paced like a microphone: 16 windows of 512 samples every 512 ms.
			go func() {
				const window = 512
				tick := time.NewTicker(512 * time.Millisecond)
				defer tick.Stop()
				pos := 0
				for {
					select {
					case <-done:
						return
					case <-tick.C:
						t0 := time.Now()
						for w := 0; w < 16; w++ {
							if pos+window > len(background) {
								pos = 0
							}
							s.vad.AcceptWaveform(background[pos : pos+window])
							pos += window
							for !s.vad.IsEmpty() {
								s.vad.Pop()
							}
						}
						if time.Since(t0) > 512*time.Millisecond {
							mu.Lock()
							vadLate = true
							mu.Unlock()
						}
					}
				}
			}()
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				for t := 0; t < *turns; t++ {
					c := clips[(i*3+t)%len(clips)]
					_, dSTT := transcribe(s.stt, c.pcm16k)
					reply, first, total := synth(s.tts, techSentences[(i+t+8)%len(techSentences)].text, 1)
					audioSec := float64(len(reply)) / float64(s.tts.SampleRate())
					mu.Lock()
					sttS.add(dSTT)
					ttsS.add(first)
					both.add(dSTT + first)
					if total.Seconds() > 0 {
						slowest = min(slowest, audioSec/total.Seconds())
					}
					mu.Unlock()
					time.Sleep(time.Duration(audioSec*float64(time.Second)) + time.Second) // the reply is heard, then the user answers
				}
			}(i)
		}
		wg.Wait()
		close(done)
		keeps := "yes"
		if vadLate {
			keeps = "no"
		}
		// A level is sustained when speech is never slower than real time and voice detection keeps up; stop at the first failure.
		if !broken && slowest >= 1.0 && !vadLate {
			sustained = k
		} else {
			broken = true
		}
		fmt.Printf("| %d | %s / %s | %s / %s | %s / %s | %.1f | %s |\n", k, ms(sttS.pct(50)), ms(sttS.pct(95)), ms(ttsS.pct(50)), ms(ttsS.pct(95)), ms(both.pct(50)), ms(both.pct(95)), slowest, keeps)
	}
	fmt.Printf("\nMost calls at once with speech never slower than real time and voice detection keeping up: %d (of %d tried).\n", sustained, maxCalls)
	return nil
}

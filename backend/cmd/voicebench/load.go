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
	// sttMu and ttsMu are shared by calls that share one engine; each engine then serves one request at a time.
	sttMu, ttsMu *sync.Mutex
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
	fs.StringVar(&provider, "provider", "cpu", `"cpu" or "cuda"`)
	fs.StringVar(&sttProvider, "stt-provider", "", `provider for Whisper only; default is --provider`)
	sttOnly := fs.Bool("stt-only", false, "measure Whisper and voice detection only (the machine that does speech to text and nothing else)")
	share := fs.Bool("share", false, "all calls share one Whisper and one Kokoro, used one request at a time (needed on a GPU with little memory)")
	fs.Parse(args)
	if *models == "" {
		return errors.New("--models is required")
	}
	var err error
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
	var sharedSTT *sherpa.OfflineRecognizer
	var sharedTTS *sherpa.OfflineTts
	sttMu, ttsMu := &sync.Mutex{}, &sync.Mutex{}
	// Whisper on a different provider than Kokoro is not shared: each call gets its own CPU copy, and only Kokoro is shared.
	shareSTT := *share && (sttProvider == "" || sttProvider == provider)
	for i := range sessions {
		var err error
		if *share && i > 0 {
			sessions[i].tts, sessions[i].ttsMu = sharedTTS, ttsMu
			if shareSTT {
				sessions[i].stt, sessions[i].sttMu = sharedSTT, sttMu
			}
		} else if *sttOnly {
			// No Kokoro per call. One is loaded below, only to make the test audio.
		} else if sessions[i].tts, err = loadTTS(*models, *ttsVariant, *threads); err != nil {
			return err
		} else if *share {
			sharedTTS, sessions[i].ttsMu = sessions[i].tts, ttsMu
		}
		if sessions[i].stt == nil {
			if sessions[i].stt, err = loadSTT(*models, name, quant, *threads); err != nil {
				return err
			}
			if shareSTT {
				sharedSTT, sessions[i].sttMu = sessions[i].stt, sttMu
			}
		}
		if sessions[i].vad, err = loadVAD(*models, 1); err != nil {
			return err
		}
	}
	clipTTS := sessions[0].tts
	if *sttOnly {
		if clipTTS, err = loadTTS(*models, *ttsVariant, 4); err != nil {
			return err
		}
	}
	clips, err := makeClips(clipTTS, techSentences[:8], benchSpeakers[:1])
	if err != nil {
		return err
	}
	if *sttOnly {
		sherpa.DeleteOfflineTts(clipTTS)
	}
	var background []float32 // what each call's VAD keeps listening to
	for _, c := range clips {
		background = append(background, c.pcm16k...)
		background = append(background, make([]float32, 8000)...)
	}

	if *sttOnly {
		fmt.Printf("Each call: Whisper %s and Silero only; %d thread(s) per engine; %d turns; machine has %d logical CPUs available.\n\n", *stt, *threads, *turns, numCPU())
	} else {
		fmt.Printf("Each call: Whisper %s, Kokoro %s, Silero; %d thread(s) per engine; %d turns; machine has %d logical CPUs available.\n\n", *stt, *ttsVariant, *threads, *turns, numCPU())
	}
	if *sttOnly {
		fmt.Println("| Calls at once | Transcribe one segment median / p95 (ms) | Slowest Whisper speed (audio s per s of work) | Voice activity detection keeps up |")
		fmt.Println("|---|---|---|---|")
	} else {
		fmt.Println("| Calls at once | Transcribe median / p95 (ms) | First reply audio median / p95 (ms) | Both median / p95 (ms) | Slowest speech speed (audio s per s of work) | Voice activity detection keeps up |")
		fmt.Println("|---|---|---|---|---|---|")
	}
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
					// Waiting for a shared engine counts: it is time the caller would wait too.
					t0 := time.Now()
					if s.sttMu != nil {
						s.sttMu.Lock()
					}
					_, _ = transcribe(s.stt, c.pcm16k)
					if s.sttMu != nil {
						s.sttMu.Unlock()
					}
					dSTT := time.Since(t0)
					if *sttOnly {
						mu.Lock()
						sttS.add(dSTT)
						slowest = min(slowest, c.seconds/dSTT.Seconds())
						mu.Unlock()
						// The user speaks the next answer, and the interviewer replies, before the next segment arrives.
						time.Sleep(time.Duration(c.seconds*float64(time.Second)) + 8*time.Second)
						continue
					}
					t1 := time.Now()
					if s.ttsMu != nil {
						s.ttsMu.Lock()
					}
					reply, first, total := synth(s.tts, techSentences[(i+t+8)%len(techSentences)].text, 1)
					if s.ttsMu != nil {
						s.ttsMu.Unlock()
					}
					first += time.Since(t1) - total // queueing before the engine started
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
		if *sttOnly {
			// Speech to text only: a level holds when the slowest 5% of segments still decode in 2.5 s and voice detection keeps up.
			if !broken && sttS.pct(95) < 2500*time.Millisecond && !vadLate {
				sustained = k
			} else {
				broken = true
			}
			fmt.Printf("| %d | %s / %s | %.1f | %s |\n", k, ms(sttS.pct(50)), ms(sttS.pct(95)), slowest, keeps)
			continue
		}
		if !broken && slowest >= 1.0 && !vadLate {
			sustained = k
		} else {
			broken = true
		}
		fmt.Printf("| %d | %s / %s | %s / %s | %s / %s | %.1f | %s |\n", k, ms(sttS.pct(50)), ms(sttS.pct(95)), ms(ttsS.pct(50)), ms(ttsS.pct(95)), ms(both.pct(50)), ms(both.pct(95)), slowest, keeps)
	}
	if *sttOnly {
		fmt.Printf("\nMost calls at once with the slowest 5%% of segments under 2.5 s and voice detection keeping up: %d (of %d tried).\n", sustained, maxCalls)
		return nil
	}
	fmt.Printf("\nMost calls at once with speech never slower than real time and voice detection keeping up: %d (of %d tried).\n", sustained, maxCalls)
	return nil
}

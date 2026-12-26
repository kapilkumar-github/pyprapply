//go:build cgo

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"
)

// Voices from Kokoro v0.19: af_bella, am_adam, bm_george. Three voices, so accuracy isn't tuned to one.
var benchSpeakers = []int{1, 5, 9}

// provider is the onnxruntime execution provider for Whisper and Kokoro: "cpu", or "cuda" with a CUDA build of the libraries.
var provider = "cpu"

// sttProvider overrides provider for Whisper only, so speech to text can stay on the CPU while Kokoro uses the GPU. Empty means the same as provider.
var sttProvider string

// loadSTT loads Whisper from models/sherpa-onnx-whisper-<name>. quant is "int8" or "" for full precision.
func loadSTT(models, name, quant string, threads int) (*sherpa.OfflineRecognizer, error) {
	dir := filepath.Join(models, "sherpa-onnx-whisper-"+name)
	suffix := ".onnx"
	if quant == "int8" {
		suffix = ".int8.onnx"
	}
	cfg := sherpa.OfflineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{SampleRate: 16000, FeatureDim: 80},
		ModelConfig: sherpa.OfflineModelConfig{
			Whisper: sherpa.OfflineWhisperModelConfig{
				Encoder:  filepath.Join(dir, name+"-encoder"+suffix),
				Decoder:  filepath.Join(dir, name+"-decoder"+suffix),
				Language: "en",
				Task:     "transcribe",
			},
			Tokens:     filepath.Join(dir, name+"-tokens.txt"),
			NumThreads: threads,
			Provider:   firstNonEmpty(sttProvider, provider),
		},
		DecodingMethod: "greedy_search",
	}
	for _, f := range []string{cfg.ModelConfig.Whisper.Encoder, cfg.ModelConfig.Whisper.Decoder, cfg.ModelConfig.Tokens} {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("whisper %s: %w", name, err)
		}
	}
	rec := sherpa.NewOfflineRecognizer(&cfg)
	if rec == nil {
		return nil, fmt.Errorf("whisper %s: could not load", name)
	}
	return rec, nil
}

// loadTTS loads Kokoro v0.19 English: variant "int8" or "fp32".
func loadTTS(models, variant string, threads int) (*sherpa.OfflineTts, error) {
	dir, model := filepath.Join(models, "kokoro-int8-en-v0_19"), "model.int8.onnx"
	if variant == "fp32" {
		dir, model = filepath.Join(models, "kokoro-en-v0_19"), "model.onnx"
	}
	cfg := sherpa.OfflineTtsConfig{
		Model: sherpa.OfflineTtsModelConfig{
			Kokoro: sherpa.OfflineTtsKokoroModelConfig{
				Model:       filepath.Join(dir, model),
				Voices:      filepath.Join(dir, "voices.bin"),
				Tokens:      filepath.Join(dir, "tokens.txt"),
				DataDir:     filepath.Join(dir, "espeak-ng-data"),
				LengthScale: 1.0,
			},
			NumThreads: threads,
			Provider:   provider,
		},
		MaxNumSentences: 1,
	}
	for _, f := range []string{cfg.Model.Kokoro.Model, cfg.Model.Kokoro.Voices, cfg.Model.Kokoro.Tokens} {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("kokoro %s: %w", variant, err)
		}
	}
	tts := sherpa.NewOfflineTts(&cfg)
	if tts == nil {
		return nil, fmt.Errorf("kokoro %s: could not load", variant)
	}
	return tts, nil
}

func loadVAD(models string, threads int) (*sherpa.VoiceActivityDetector, error) {
	model := filepath.Join(models, "silero_vad.onnx")
	if _, err := os.Stat(model); err != nil {
		return nil, fmt.Errorf("silero: %w", err)
	}
	vad := sherpa.NewVoiceActivityDetector(&sherpa.VadModelConfig{
		SileroVad:  sherpa.SileroVadModelConfig{Model: model, Threshold: 0.5, MinSilenceDuration: 0.3, MinSpeechDuration: 0.25, WindowSize: 512, MaxSpeechDuration: 30},
		SampleRate: 16000, NumThreads: 1, Provider: "cpu",
	}, 60)
	if vad == nil {
		return nil, errors.New("silero: could not load")
	}
	return vad, nil
}

// transcribe decodes one 16 kHz segment and returns the text and how long Decode took.
func transcribe(rec *sherpa.OfflineRecognizer, pcm []float32) (string, time.Duration) {
	s := sherpa.NewOfflineStream(rec)
	defer sherpa.DeleteOfflineStream(s)
	s.AcceptWaveform(16000, pcm)
	start := time.Now()
	rec.Decode(s)
	d := time.Since(start)
	return strings.TrimSpace(s.GetResult().Text), d
}

// synth speaks text and returns the audio, the time to the first audio chunk and the total time.
func synth(tts *sherpa.OfflineTts, text string, sid int) (audio []float32, first, total time.Duration) {
	start := time.Now()
	g := tts.GenerateWithCallback(text, sid, 1.0, func(samples []float32) bool {
		if first == 0 {
			first = time.Since(start)
		}
		return true
	})
	total = time.Since(start)
	if g != nil {
		audio = g.Samples
	}
	return audio, first, total
}

// resample converts mono float32 audio between rates with ffmpeg, so the benchmark doesn't add its own resampling errors.
func resample(in []float32, from, to int) ([]float32, error) {
	var raw bytes.Buffer
	_ = binary.Write(&raw, binary.LittleEndian, in)
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "f32le", "-ar", fmt.Sprint(from), "-ac", "1", "-i", "pipe:0", "-ar", fmt.Sprint(to), "-ac", "1", "-f", "f32le", "pipe:1")
	cmd.Stdin = &raw
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg resample: %w", err)
	}
	res := make([]float32, out.Len()/4)
	_ = binary.Read(&out, binary.LittleEndian, res)
	return res, nil
}

type clip struct {
	sentence sentence
	sid      int
	pcm16k   []float32
	seconds  float64
}

// makeClips speaks every benchmark sentence with each voice and returns 16 kHz audio ready for Whisper.
func makeClips(tts *sherpa.OfflineTts, sentences []sentence, speakers []int) ([]clip, error) {
	var clips []clip
	for _, s := range sentences {
		for _, sid := range speakers {
			audio, _, _ := synth(tts, s.text, sid)
			if len(audio) == 0 {
				return nil, fmt.Errorf("no audio for %q", s.text)
			}
			pcm, err := resample(audio, tts.SampleRate(), 16000)
			if err != nil {
				return nil, err
			}
			clips = append(clips, clip{s, sid, pcm, float64(len(pcm)) / 16000})
		}
	}
	return clips, nil
}

// normalize lowercases and keeps letters and digits, so "PostgreSQL," and "postgresql" match.
func normalize(s string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

// wordErrors returns the edit distance between two word lists and the length of the reference.
func wordErrors(ref, hyp []string) (int, int) {
	prev := make([]int, len(hyp)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ref); i++ {
		cur := make([]int, len(hyp)+1)
		cur[0] = i
		for j := 1; j <= len(hyp); j++ {
			cost := 1
			if ref[i-1] == hyp[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(hyp)], len(ref)
}

// hasTerm reports whether the hypothesis contains the term, ignoring case, spaces and punctuation.
func hasTerm(hyp, term string) bool {
	return strings.Contains(strings.Join(normalize(hyp), ""), strings.Join(normalize(term), ""))
}

func runSpeech(args []string) error {
	fs := flag.NewFlagSet("speech", flag.ExitOnError)
	models := fs.String("models", "", "directory with the downloaded speech models (scripts/voice-models.sh)")
	threads := fs.Int("threads", 2, "threads for each engine")
	sttList := fs.String("stt", "base.en:int8,small.en:int8", "Whisper models as name:quant, quant is int8 or full")
	ttsList := fs.String("tts", "int8,fp32", "Kokoro variants")
	fs.StringVar(&provider, "provider", "cpu", `"cpu", or "cuda" (needs the CUDA build of the sherpa-onnx libraries on LD_LIBRARY_PATH)`)
	count := fs.Int("sentences", len(techSentences), "use only the first N benchmark sentences")
	fs.Parse(args)
	if *models == "" {
		return errors.New("--models is required")
	}
	techSentences := techSentences[:min(*count, len(techSentences))]

	fmt.Printf("Threads per engine: %d. Sentences: %d, voices: %d, clips: %d.\n\n", *threads, len(techSentences), len(benchSpeakers), len(techSentences)*len(benchSpeakers))

	// Kokoro
	fmt.Println("### Kokoro (text to speech)")
	fmt.Println("| Variant | Load (ms) | Long sentence, first audio median / p95 (ms) | Short phrase, first audio median (ms) | Speed (audio seconds per second of work) |")
	fmt.Println("|---|---|---|---|---|")
	var clips []clip
	for _, v := range splitList(*ttsList) {
		loadStart := time.Now()
		tts, err := loadTTS(*models, v, *threads)
		if err != nil {
			return err
		}
		load := time.Since(loadStart)
		progress("kokoro %s loaded in %dms", v, load.Milliseconds())
		synth(tts, "Warm up.", 1) // the first call pays one-time costs
		var first, total stats
		var audioSec, workSec float64
		for _, s := range techSentences {
			audio, f, t := synth(tts, s.text, 1)
			first.add(f)
			total.add(t)
			audioSec += float64(len(audio)) / float64(tts.SampleRate())
			workSec += t.Seconds()
		}
		var short stats // the first words of a reply can go out as a phrase of their own (PRD section 6.5, step 3)
		for i := 0; i < 5; i++ {
			_, f, _ := synth(tts, "That is interesting, tell me more.", 1)
			short.add(f)
		}
		fmt.Printf("| %s | %s | %s / %s | %s | %.1f |\n", v, ms(load), ms(first.pct(50)), ms(first.pct(95)), ms(short.pct(50)), audioSec/workSec)
		if clips == nil { // the first variant makes the audio Whisper is tested on
			if clips, err = makeClips(tts, techSentences, benchSpeakers); err != nil {
				return err
			}
		}
		sherpa.DeleteOfflineTts(tts)
	}

	// Whisper
	fmt.Println("\n### Whisper (speech to text)")
	fmt.Println("| Model | Load (ms) | Time per segment median / p95 (ms) | Speed (audio seconds per second of work) | Word error rate | Technical terms heard right |")
	fmt.Println("|---|---|---|---|---|---|")
	for _, spec := range splitList(*sttList) {
		name, quant, _ := strings.Cut(spec, ":")
		if quant == "full" {
			quant = ""
		}
		loadStart := time.Now()
		rec, err := loadSTT(*models, name, quant, *threads)
		if err != nil {
			return err
		}
		load := time.Since(loadStart)
		progress("whisper %s loaded in %dms, decoding %d clips", spec, load.Milliseconds(), len(clips))
		transcribe(rec, clips[0].pcm16k) // warm up
		var dec stats
		var audioSec, workSec float64
		var errs, refs, termsOK, terms int
		for _, c := range clips {
			text, d := transcribe(rec, c.pcm16k)
			dec.add(d)
			audioSec += c.seconds
			workSec += d.Seconds()
			e, n := wordErrors(normalize(c.sentence.text), normalize(text))
			errs += e
			refs += n
			for _, t := range c.sentence.terms {
				terms++
				if hasTerm(text, t) {
					termsOK++
				}
			}
		}
		label := name + " " + map[bool]string{true: "int8", false: "full"}[quant == "int8"]
		fmt.Printf("| %s | %s | %s / %s | %.1f | %.1f%% | %d of %d (%.0f%%) |\n", label, ms(load), ms(dec.pct(50)), ms(dec.pct(95)),
			audioSec/workSec, 100*float64(errs)/float64(refs), termsOK, terms, 100*float64(termsOK)/float64(terms))
		sherpa.DeleteOfflineRecognizer(rec)
	}

	// Silero
	fmt.Println("\n### Silero voice activity detection")
	vad, err := loadVAD(*models, 1)
	if err != nil {
		return err
	}
	defer sherpa.DeleteVoiceActivityDetector(vad)
	var stream []float32
	silence := make([]float32, 16000) // one second between sentences
	segmentsWanted := 0
	for i, c := range clips {
		if i%len(benchSpeakers) != 0 {
			continue
		}
		stream = append(stream, c.pcm16k...)
		stream = append(stream, silence...)
		segmentsWanted++
	}
	start := time.Now()
	segments := 0
	for off := 0; off+512 <= len(stream); off += 512 {
		vad.AcceptWaveform(stream[off : off+512])
		for !vad.IsEmpty() {
			segments++
			vad.Pop()
		}
	}
	vad.Flush()
	for !vad.IsEmpty() {
		segments++
		vad.Pop()
	}
	work := time.Since(start).Seconds()
	audio := float64(len(stream)) / 16000
	fmt.Println("| Audio (s) | Work (s) | Speed (audio seconds per second of work) | Sentences | Segments found |")
	fmt.Println("|---|---|---|---|---|")
	fmt.Printf("| %.0f | %.2f | %.0f | %d | %d |\n", audio, work, audio/math.Max(work, 1e-9), segmentsWanted, segments)
	return nil
}

func numCPU() int { return runtime.NumCPU() }

// progress prints a line to stderr, so a long run shows it is alive while the tables go to stdout.
func progress(format string, args ...any) {
	fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+format+"\n", args...)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

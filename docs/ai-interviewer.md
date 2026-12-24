# AI interviewer: how it works and what was measured

The brief is `docs/ai-interviewer-prd.md`. This file records what was built and measured, slice by slice. Update it as each slice lands.

## Slice 0: measurements

Tool: `backend/cmd/voicebench` (`banks`, `ffmpeg`, `speech`, `load`, `llm`). Models come from `scripts/voice-models.sh`, which checks every file against `scripts/voice-models.sha256`. Run `go run ./cmd/voicebench <subcommand> --help` for flags.

**Hardware:** a 4-core Intel Core i5 from 2017 (AVX2, no VNNI), 7.5 GB of RAM, no GPU.

**Test audio:** 12 technical sentences (Kafka, PostgreSQL, idempotent, sharded, p99, Kubernetes and similar) spoken by Kokoro in three voices, so 36 clips. Generated speech is easier to recognise than people, and it has no Indian English accent. Every accuracy figure is therefore an upper bound. Real recordings are still needed (PRD section 16).

### Result in one paragraph

The runtime works: sherpa-onnx through its Go module runs Silero, Whisper and Kokoro in one process. **The 1.7 s reply target in PRD section 6.7 is not reachable on this CPU.** Kokoro is the cause. Speech to text and voice detection are fast enough. A reply that begins with a short phrase takes about 1.4 s to start speaking, and a full sentence takes about 3 s, before any LLM time. Two calls at once already drop below real-time speech. Set `INTERVIEW_MAX_CALLS=1` on hardware like this.

### ffmpeg

Raw 48 kHz PCM in 20 ms frames, paced like a microphone, out as 16 kHz mono PCM.

| ffmpeg filters | Start to first output (ms) | Added delay median (ms) | p95 (ms) | CPU time per audio second (ms) |
|---|---|---|---|---|
| resample only | 140 | 40 | 60 | 30 |
| high-pass | 68 | 40 | 60 | 23 |
| high-pass + light denoise | 63 | 41 | 61 | 35 |

The delay figures are limited by the 20 ms frame pacing. The finding that matters: **with ffmpeg's default input probing, the first output arrives about 1.1 s late** (every variant, measured before the fix). The voice service must pass `-fflags nobuffer -probesize 32 -analyzeduration 0`, as `voicebench` does. Light denoise adds no measurable delay.

### Kokoro (text to speech), 4 threads

| Variant | Long sentence, first audio median / p95 (ms) | Short phrase, first audio median (ms) | Speed (audio seconds per second of work) |
|---|---|---|---|
| fp32 | 2850 / 4110 | 1438 | 1.6 |
| int8 | 7370 / 10122 | 3646 | 0.6 |

- **Use fp32.** On this CPU int8 is 2.6 times slower, because it has no VNNI instructions. Don't pick int8 for its size alone.
- First audio arrives only when the whole requested text is done, so first-audio time grows with sentence length. Sending the first clause as its own request is the main lever.
- With fp32 and 4 threads a single call speaks faster than real time (1.6), but with 2 threads it falls to 1.3.

### Whisper (speech to text), 4 threads, 36 clips of about 5 to 9 s

| Model | Time per segment median / p95 (ms) | Speed (audio s per s of work) | Word error rate | Technical terms heard right |
|---|---|---|---|---|
| base.en int8 | 871 / 1328 | 5.4 | 11.7% | 46 of 51 (90%) |
| base.en full | 989 / 2924 | 3.9 | 11.9% | 45 of 51 (88%) |
| small.en int8 | 2972 / 4071 | 1.5 | 7.6% | 48 of 51 (94%) |
| small.en full | 3729 / 4723 | 1.3 | 7.6% | 48 of 51 (94%) |

- The word error rate is inflated: Whisper writes "200" where the test text says "two hundred", and the scorer doesn't convert. Compare models with each other, and use the technical-terms column as the cleaner figure.
- **base.en int8** is the live choice: 0.9 s for a segment, and the small gain from small.en costs three times as much. Only the final segment of an answer is waiting at the end of a turn (PRD section 6.5), so this is mostly hidden.
- Whisper models in sherpa-onnx were not tested for biasing toward a word list. The hotword setting in the recognizer config is documented for transducer models. Check before relying on it.
- Hinglish speech was not measured: only the English `.en` models were downloaded.

### Silero voice activity detection

71 s of speech and silence took 0.41 s: 173 times faster than real time. It found all 12 sentences as 12 segments.

### Calls at once

Each call has its own Whisper base.en int8, Kokoro fp32 and Silero, with 2 threads for each engine. Three turns per call. Silero listens in real time during the test.

| Calls at once | Transcribe median / p95 (ms) | First reply audio median / p95 (ms) | Both median / p95 (ms) | Slowest speech speed | Voice detection keeps up |
|---|---|---|---|---|---|
| 1 | 979 / 1361 | 3726 / 4700 | 5088 / 5679 | 1.3 | yes |
| 2 | 1235 / 7725 | 4336 / 9378 | 5697 / 13511 | 0.5 | no |
| 3 | 1700 / 2830 | 5129 / 8130 | 6830 / 10961 | 0.6 | yes |

At two calls, speech is slower than real time and voice detection fell behind once, so audio would stutter. Three to nine turns per row is a small sample so the p95 values are noisy. The direction is clear: one call at a time.

### What this means for the targets

| Stage in PRD section 6.7 | Target | Measured here |
|---|---|---|
| Deciding the answer has ended | 700 ms | not measured (a rule, not a model) |
| Finishing the transcript | 250 ms | about 900 ms for a whole segment; less if only the last segment is left |
| First LLM words | 500 ms | not measured (needs the interview key) |
| First Kokoro audio | 250 ms | about 1.4 s for a short phrase, about 3 s for a sentence |

A realistic total today is about 3.5 to 5 s from the end of speech to the first sound, not 1.7 s. Options, none of them tested here:

1. **A smaller text-to-speech model** from the same sherpa-onnx runtime (for example a low-quality Piper voice). This is the cheapest next measurement, and it changes the voice, which the owner chose.
2. **A faster CPU or more cores for the voice service.** More cores should help, but that wasn't measured.
3. **A hosted text-to-speech API.** It meets the target but changes the privacy notice in PRD section 3.2 (the voice would leave the server).
4. **Keep Kokoro and accept about 4 s replies**, with a visible "thinking" state and a short spoken lead-in sent as its own phrase.

This needs the owner's decision before slice 1.

### Problem banks (read only)

| Bank | Language | Easy | Medium | Hard | Total |
|---|---|---|---|---|---|
| DSA (`code_problems`, `kind = 'dsa'`) | stdin/stdout | 6 | 10 | 4 | 20 |
| Machine coding and LLD (`mc_problems`) | Node.js | 0 | 9 | 7 | 16 |

- The PRD says 30 machine coding problems; production holds 16. There are none at easy level, so a junior machine coding interview has nothing to ask. LLD problems aren't tagged, so the number usable for LLD is unknown.
- 20 DSA problems is thin for avoiding repeats. Run `cmd/codegen` and `cmd/mcgen` before slice 7.
- HLD has 12 prompts in `web/components/design/prompts.ts`, not in the database.

### Language models: not run

`voicebench llm` is written, and its stream reading is tested on synthetic streams, but **no benchmark was run**, so there are no model numbers. It needs `INTERVIEW_OPENROUTER_API_KEY` (a separate key with a daily cap, PRD section 9.1) and refuses to start without `--max-usd`. It prints an estimate first and stops when the limit is reached. The estimate for the default run (2 models, 60 replies each at the 160-token cap) is under $0.01 at the prices in PRD section 7.1. Run it with `--out replies.json`, then score the replies blind against the rubric in PRD section 7.3. Each of the 10 English and 10 Hinglish turns runs 3 times, which gives 30 replies per language and model.

### Also added in this slice

`internal/openrouter` gained `Client.Stream`: streamed replies with usage, error chunks inside a 200 response, keep-alive comment lines and a cut-off stream handled and tested. `ChatJSON` is unchanged.

## What one thread costs

Measured on a 4-core Intel Core i5 from 2017 (Geekbench 6 about 1,100 single-core), no GPU.

| Engine, 1 thread | Speed (audio s per s of work) | Core-seconds per audio second |
|---|---|---|
| Kokoro fp32 | 0.8 | 1.25 |
| Kokoro int8 | 0.5 | 2.0 |
| Whisper base.en int8 | 4.3 | 0.23 |
| Whisper small.en int8 | 1.1 | 0.9 |
| Silero | 180 | 0.006 |

- Threads scale badly: Kokoro fp32 gets 0.8, 1.3 and 1.6 with 1, 2 and 4 threads. One thread per call is the efficient setting, so capacity depends on how many calls speak at the same moment and how fast one core is.
- A speaking call needs one core that runs Kokoro faster than real time. A core about 1.5 times faster than the one above is the minimum; 2.5 times or more gives headroom.
- One call held about 1 GB of memory (peak resident, including test audio), so plan about 1 GB per concurrent call.

`scripts/hw-check.sh` runs the same measurements on any machine and ends with the most calls that kept speech faster than real time. The capacity estimate depends on the speed ratio between machines, which has to be checked by running it.

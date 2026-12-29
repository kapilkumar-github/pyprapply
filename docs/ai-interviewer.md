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

## Slice 1: the first spoken interview

What exists now. The hiring manager round, 15 or 30 minutes, with the whole path from the start panel to a stored transcript. It is off unless `INTERVIEW_ENABLED=true`, and `INTERVIEW_ALLOW_EMAILS` can limit it to named accounts.

**Backend** (`backend/internal/interview`)

- `rounds.go`: rounds as data (section 4.7 of the PRD). All seven are listed. Only a round with parts for every length it offers can be started, and `INTERVIEW_ROUNDS` picks which of those are open.
- `level.go`: level from the latest job title and the years of dated experience, overlaps counted once. The title wins over years.
- `resumetext.go`: the resume as the interviewer sees it. Contact details, links and anything marked hidden never leave the server, and emails, phone numbers and links in free text are removed.
- `plan.go`: the parts of an interview and their minutes come from the round, never from a model. A model (if a key is set) only adds topics to dig into and what a strong answer shows. On any failure the built-in plan is used, so an interview always starts.
- `store.go`, `handler.go`: every query is scoped to the signed-in user, and someone else's interview reads as 404, including its events. A one-time ticket (60 seconds, only its hash stored) opens the live call.
- Migration `00017` (it was `00016` until the production database turned out to have a different `00016_feedback` applied; later interview migrations moved up with it): sessions, turns, tool snapshots, events and tickets, all behind row level security like the other tables.

**Voice service** (`backend/cmd/voice`, `backend/internal/voice`)

- A WebSocket call with a ticket as the very first message, an origin check, size limits, a queue when all call slots are busy, and `/healthz` (with a cached `?deep=1` self-test).
- `session.go` holds the call. The server owns the clock, which starts when the ticket is accepted and only moves on a reconnect or a second tab if the first one is gone. It also handles the wait after an answer (longer when the sentence sounds unfinished), "I'm done", "Give me a moment", interruptions by speaking over the interviewer, typed answers, the five- and one-minute notices, and the closing line at the time limit without cutting anyone off mid-sentence.
- What the interviewer said is stored as what was heard: an interrupted reply is saved up to the point it stopped (estimated from the audio sent).
- Engines sit behind small interfaces. `VOICE_ENGINE=fake` runs everything with no models and no key. `VOICE_ENGINE=sherpa` uses Silero, Whisper and Kokoro through sherpa-onnx on `cpu` or `cuda`, ffmpeg for the browser's audio, and OpenRouter (streamed, with a backup model) for the interviewer's words.
- Events (`speech_end`, `stt_done`, `llm_first_token`, `tts_first_audio`, `interrupted` and others) are timed on one clock, stored in batches, and also sent to the browser. Writes to the database never sit in the audio path.

**Web** (`web/components/interview`, `web/lib/interview`)

- Mock interview page with the list, the Start panel (resume, round, length, level, company, job description), the interview screen outside the app shell with a preparation state (what it covers, a microphone check, the privacy notice, Start), the live call (the interviewer's presence, captions, clock, notes, mute, "I'm done", "Give me a moment", typed answers, End with a confirmation, reconnect) and an ending screen with the transcript.
- The microphone uses the browser's own echo cancellation and noise suppression. Replies play from a queue that can be dropped at once. Motion follows the real audio level and stops with reduced motion.

**Tested**

- Unit tests for levels, resume text, plans, phrase splitting, turn-taking and the session loop, run with the race detector. Two-account tests against a real Postgres for every route, ticket and write. A WebSocket test of the whole call against the real store.
- The real speech models through the real adapters, on CPU and on a GPU (`VOICE_MODELS_DIR=... go test -run Sherpa ./internal/voice`).
- The whole flow in a real browser (Chromium with a fake microphone) at desktop and phone sizes in light and dark: list, Start panel, preparation, microphone, live call, notes, ending, list again. That run found a crash in the voice service when a browser keeps streaming audio while the interview closes, now fixed and covered by a test.

**Not done yet** (later slices of the PRD)

- Timing against real people and a real language model: the OpenRouter conductor is written and its stream parsing is tested, but it has not run against the live service because no interview key was available. The reply-time figures in the PRD are still unmeasured end to end.
- Interviews that are left open (a closed tab, a crash) are not closed by a timer yet; they can be resumed.
- Credits and limits, the interview report, the tour, the camera, other rounds, the whiteboard and code tools, and removing the old features.

## Slice 2: a natural conversation

- **HR round** (15 or 30 minutes) as data in `rounds.go`, with the HR limits from the PRD in its style (no questions about age, marriage, children, religion, caste, health or politics; no salary figures from the interviewer).
- **Reconnect.** A dropped call is retried twice on its own, then the person can press Reconnect. The interview stays open, the clock only runs while a call is connected, and an interview nobody comes back to is ended and settled after three minutes without a sign of life.
- **Fallback model.** If the first model gives no word within 2.5 seconds, or fails, the backup answers, once. After the first word has gone to the speaker, the first answer stands. Tested against fake providers.
- **Engine room** on the call and as a replay on the report page: which stage is working, a bar for each reply (end-of-answer wait, speech to text, model and voice to the first sound), interruptions, errors, model, tokens and cost. Built only from the events the voice service records; a missing value says "not reported". Timings are the server's, so they leave out the network.
- **Optional camera.** It only shows the person to themselves, in a small mirrored tile that can be moved and hidden. It is asked for only when switched on, stopped when switched off or when the page is left, and an ESLint rule keeps `MediaRecorder`, `RTCPeerConnection`, `captureStream` and friends out of the interview code. A browser run checked that nothing larger than a microphone frame goes over any socket.
- **Tour**, a five-step walk over a copy of the real call screen (the same components, sample captions, nothing connected or counted). It opens by itself once for someone who has never finished an interview, and can be replayed.
- Phones: the rail becomes a bottom bar, the layout was run at 390 px in light and dark.

## Slice 3: whiteboard rounds

- **Rounds:** high-level design (30, 45 or 60 minutes), low-level design (30, 45, 60) and AI engineer (15, 30), as data. A round opens only when it is built and listed in `INTERVIEW_ROUNDS`.
- **Questions** (`questions.go`, `questions_hld.go`): the 12 system design prompts moved from the browser to Go, so what a good answer covers (the numbers, the non-functional goals, the needed parts) never reaches the browser; eight class design problems; three AI engineer problems. A person gets a question they haven't had when there is one. The browser sees only the title and the statement.
- **The whiteboard is the standard Excalidraw**, unchanged: its own toolbar, menus and shortcuts. Only image insertion and its text-to-diagram AI are off. Its fonts are served from this site (`scripts/copy-excalidraw-assets.mjs`), so a drawing never causes a request to another site (a browser run counted zero). The scene is loaded only when the tool is first opened, and stays mounted when the person switches away: a pixel comparison before and after showed an identical drawing.
- **Reading a drawing** (`board.go`): the server builds components, connections, class members (text grouped with a shape), notes, and what it can't read (freehand strokes, arrows attached at one end), from the scene alone. Nobody has to draw a special way. An arrow that stops beside a shape is read as connected and marked as a guess. A scene is validated and cleaned before it is stored: deleted elements, images and embeds are dropped, and it is cut off at 1 MB and 3,000 elements.
- **Rules** (`checks.go`): unlabelled boxes, boxes connected to nothing, loose arrows, duplicate names; for system design, parts the question needs (with accepted alternatives), no path from the client to the data, and a component on every path drawn once (a question for a front door, a risk otherwise); for class design, missing entities, classes with no relationship, lines with no meaning, classes with no members, and inheritance loops (a real error). Tests include a good design drawn with different words and a sound class model with different names, which must not be marked down.
- **In the call:** the latest version of each tool goes to the interviewer as text, only when it changed or is in use, with at most five questions from the rules. Typing and drawing count as activity: a pause in editing isn't the end of an answer. If someone is quiet for about 90 seconds the interviewer gets a prompt to say one gentle line, and then at least two minutes pass before another. The interviewer may reply with `<silent/>` to say nothing, and may end a reply with `[[tool:board]]` to suggest a tool: the rail icon is highlighted and the person decides.
- **Report:** the final board is shown read-only with numbered markers on the parts that checks and notes are about. The model's design notes must name a label that is on the board (or say what is missing); anything else is dropped.
- A code scratchpad (CodeMirror) is on the rail for every round. Nothing runs in it yet.

Known console noise: Excalidraw still listens for `unload`, which Chrome reports as a permissions policy violation. It comes from the library.

## Slice 7: code rounds (DSA and machine coding)

- **The code runner is its own service** (`cmd/runner`, `internal/sandbox`). The API never runs a candidate's program and never needs the Docker socket: with `CODE_RUNNER=remote`, `RUNNER_URL` and `RUNNER_TOKEN` it sends the source and the inputs to the service (`internal/runner/remote.go`). The service holds no secrets, no database access and no user data. With no runner configured, the DSA and machine coding rounds stay shut ("Soon"), and with the runner down a run answers "offline" and the interview continues as a discussion.
- **Languages:** Python, JavaScript, TypeScript, C++, Go and Java. What a particular service offers is asked from its `/healthz`, so a missing toolchain just removes that language. A compiled program is built once for all of its tests.
- **How a program is run:** a fresh directory and its own user id for every run; limits on wall time, CPU time, memory (watched, because address-space limits break Node, Go and Java), processes (per user id), file size, open files, disk used and output; a clean environment; one program at a time. After each run every process of that user id is killed and its files in shared places are removed. Endless output stops the program.
- **It fails closed.** The service refuses to run code unless it is root (so each program can have its own user id) and the network is closed, which it checks. A limit that can't be set stops the run instead of silently not applying.
- **Hostile-program tests** (`internal/sandbox/hostile_test.go`): fork bombs in Python and C++, memory hogs in three languages, disk fillers, a network call, reading other processes' environments for the service's token, files left in shared places, endless output, a spin loop, signalling everything, a daemonised child, regaining root, writing outside its place. They are skipped on a normal machine and run as root in a container with no network and an init process: `SANDBOX_HOSTILE_TESTS=1 go test -run Hostile ./internal/sandbox` (a `--network none --init` container with Go and every language). All pass, and the tests found three real faults while they were written: a process limit that didn't apply (the shell took only one limit per call), zombie processes counted as alive, and a kill that could have signalled process 1.
- **The problem:** DSA problems come from the checked bank (`code_problems`, kind `dsa`), machine coding from the staged problems (`mc_problems`). Difficulty follows the level and the length (a shorter DSA interview is one step easier, a longer one a step harder), and a person doesn't get a problem they already had while the bank has another. Nothing is made up live.
- **Run and Submit:** Run checks the visible tests, Submit checks all of them, and a hidden test shows only "Hidden test: passed or failed", never its input or output (tested by searching the response for what the hidden tests contain). A compile error shows the compiler's message. Starter code reads standard input and calls `solve`, so a person writes only the function.
- **Machine coding stages** open one at a time: the next opens only when a Submit passes every test of the stage before. A run of the visible tests never clears a stage.
- **What the interviewer is told comes from the server.** The API stores each run from its own judge's result; the voice service reads those rows. The browser can't claim a result. The interviewer is told the counts, the names of failing visible tests, a compile error, and how many hidden tests fail, and is told never to say what a hidden test checks. When a run lands and the candidate isn't mid-sentence, it says one thing about it; after a cleared stage it introduces the next.
- **Hints** are marked by the interviewer (`[[hint]]`, never spoken), counted, and reported.
- **Report:** runs, submits, best submit, stages cleared, hints and whether it was solved are counted by the server and shown on the report; the assessor is told not to contradict them.
- The browser run (Chromium, a real runner container with no internet) covers choosing a language, a wrong answer, a right answer, a submit that checks hidden tests without showing them, a C++ compile error, and the report.

Java and Go ran in the hostile-test container. On the development machine only Python, Node, TypeScript, C++ and Go are installed, so Java is covered by that container run and not by the ordinary `go test`.

## Slice 6: motion and polish

- **Motion tokens** are in `web/app/globals.css` (two curves, three durations) and documented in `design.md` under "Motion", with the rules: transform and opacity only, everything interruptible, only real signals move things, reduced motion keeps fades and removes movement.
- **Shared elements use React's `<ViewTransition>`** (no config and no animation library in Next 16 / React 19.3; browsers without support just skip the animation). Each one is named once per screen, has `default="none"`, and its state change runs in `startTransition`, because a plain `setState` doesn't start one:
  - the highlight on the round picker slides between cards, while length and level update in place;
  - the highlight on the tool rail slides to the tool just chosen, and the interviewer's shape moves from centre stage to the side column as one object, while the tool itself appears at once (the page root is set not to crossfade);
  - the small shape beside the title on the preparation screen becomes the interviewer when the call screen opens. The screen opens as a transition once the call is really live: the page waits for the server's "ready" first, because a screen that fills in later arrives outside a transition and can't be animated into.
- **CSS only, behind `motion-safe`:** captions fade in as lines arrive and darken as they are confirmed, without moving lines already being read; test results settle in one after another and a fully passing submit gets one ring; the engine room's pulse runs along the arrow into the stage that a real event made active, and a reply's timing bar draws when it first appears; the call header slides in when the clock starts; a report's score bars draw in and then the quotes appear, **once per device** (a second visit shows everything at once).
- **Nothing blocks a click:** `::view-transition { pointer-events: none }`. A browser run switched tools nine times in under half a second and ended on the last one, with a single interviewer shape on the page.
- A first version used a filled highlight for the moving element, and the browser run showed it painting over the card's text while it moved (a shared element is drawn above the page). The moving part is now an outline and the fill changes at once.
- Reduced motion: view-transition groups don't animate, CSS animations aren't applied, and the interviewer's shape keeps no movement (checked: no animation running).
- **Landing page:** a section about the mock interviews, and the feature cards, hero text and profession strip follow two settings read when the site is built: `LEGACY_FEATURES` (not `false` keeps the page as it was) and `INTERVIEWS_PUBLIC=true` (turns "Coming soon" into the real description and shows the section). Rebuild the site to change them.

Checked in a real browser in light and dark at 1440 px and 390 px, and with reduced motion: no console errors, no requests to other sites. A walk-through is recorded in both themes (`.webm`, kept outside the repository).

Not done: the owner's sign-off on the recording, and the optional third-party motion skills from section 12.4 of the PRD (I judged the work by hand against `design.md` and the browser runs instead of installing code from the internet). On a phone the whiteboard shares the screen with the interviewer's panel and gets about half of it; it scrolls, but a dedicated phone layout would be better. The tour's highlight still animates position and size (it is a small overlay that isn't during a call). Landing page hero text still uses the existing gradient headline.

## Slice 8: removing the old features

Decision: workspaces, practice tests, coding practice, machine coding practice, design boards, the job tracker and job match are deleted together with their data. No hide step, no notice and no export, because nobody used them.

What went:
- Backend: `internal/workspace`, `tracker`, `jobmatch`, `design`, `mcq`, `export`, `cmd/kbgen`, the practice handlers in `codeprob` and `machine`, the `LEGACY_FEATURES` setting and `/api/features`.
- Web: the workspace, job tracker, job match, test, code, machine and design pages and components, the legacy notice, "Job keyword match" in the builder's Check panel, the "Prepare for a role" links, the React Flow dependency, and the landing page conditions.
- The Chrome extension: the `extension/` project, `auth/ext.go` (`/api/ext/*`), bearer-token sign-in, the `/extension/connect` page, the dev download route, the `EXTENSION_IDS` setting and `docs/extension.md`.
- Data: migration `00021_remove_legacy.sql` drops the 24 tables and one function, the `extension_codes` table, the extension sessions and `sessions.kind`. It cannot be reversed: its down step stops with an error. `code_problems.topic_key` loses its foreign key and stays as text.

What stays: resumes, the interview tables, the credit tables, `code_problems` and `mc_problems` (the banks that coding rounds use) and `internal/jobs` (resume import).

How it was checked: the production database was dumped read-only, restored into a fresh Postgres, every table's row count matched, and migrations 00017 to 00021 were applied to a copy of that restore. Users, resumes, versions, sessions, downloads and feedback had the same counts afterwards.

## Demo: try an interview without an account

`/demo-interview` is a public page for people who open the owner's resume and want to try the product. It is the hiring manager round, two minutes, with the interviewer asking about a resume. No login, no report.

**Settings** (all off or at the defaults below unless set; see `backend/.env.example`). The demo needs `INTERVIEW_ENABLED=true` and the voice service. If either is off it shows "The demo is offline right now". `VOICE_HEALTH_URL` (the voice service's `/healthz`) lets the API notice a stopped voice service; without it the demo assumes the service is up.

| Setting | Default | Meaning |
|---|---|---|
| `DEMO_ENABLED` | `false` | Switch |
| `DEMO_OWNER_EMAIL` | none | Whose resume is the sample: that account's most recently updated resume |
| `DEMO_RESUME_ID` | none | Pins one resume instead. It must belong to `DEMO_OWNER_EMAIL`, or the sample is not offered |
| `DEMO_MAX_CONCURRENT` | 1 | Calls at once, demos and real interviews together |
| `DEMO_PER_VISITOR_DAY` | 3 | Demos one browser can start in 24 hours |
| `DEMO_PER_IP_DAY` | 10 | Demos one network address can start in 24 hours |
| `DEMO_UPLOADS_PER_VISITOR_DAY` | 2 | Resume uploads one browser can make in 24 hours |
| `DEMO_STARTS_PER_DAY` | 50 | Demos in total, per UTC day |
| `DEMO_UPLOADS_PER_DAY` | 30 | Uploads in total, per UTC day |

The owner's name, email and resume are never in the code, tests or docs: the repository is public.

**Visitors.** A visitor with no account gets a temporary guest user (`users.is_guest`, an address ending in `.invalid`, a password that is not a valid hash, never a login session) and a cookie of its own, `pypr_demo` (HttpOnly, Secure in production, SameSite=Lax, path `/api/demo`, one day). Only its SHA-256 hash is stored (`demo_visitors`). Only `/api/demo/*` reads it; `RequireUser` never accepts it, `UserByEmail` and `UserBySession` skip guests, and `CreateSession` refuses them. Interview queries keep their `user_id` scope, so the ticket and the voice service work as they do for an account. The guest and its transcript, notes, events and usage rows are deleted within an hour of the call ending (`demo.Cleanup`, every five minutes), an unused guest after a day. The visitor row stays for the day, so deleting the guest doesn't reset its tries. Daily totals (`demo_days`: starts, uploads, finished, seconds, model cost) are written when a call ends and are kept. Guests and demos are left out of every user, interview, reply-time and spend figure in the admin pages (`/api/admin/stats` and `/api/admin/watch` have a separate `demo` block).

**Routes**, all under `/api/demo`: `GET options`, `POST resume-imports`, `GET resume-imports/{id}`, `POST interviews`, `GET interviews/{id}`, `POST interviews/{id}/ticket`. `options` is public and makes no visitor. It says only the display name of the sample resume, made from its full name (letters, spaces and a few marks, at most 60 characters), and how many demos the visitor has left. A request can't choose the round, the length, a level or a resume id: unknown fields are refused, and the resume is the fixed word `owner` or `upload`.

**The sample resume** is read with `ResumeContext`, which already leaves out contact details, links and hidden entries and removes emails, phone numbers and links from free text. The session has no `resume_id`. The interviewer's instructions say to decline a request for contact details or for the resume read out, and the contact details are not in the prompt at all.

**An uploaded resume** goes through the same file types and size limit as the normal import (`resume.ReadUpload`, `resume.ParseUpload`). The file is never saved and no `resumes` row is made. What the parser read is held in memory, owned by the guest, until the interview is made from it; then `ResumeFromParsed` and `ResumeContext` turn it into contact-free text in the session, which is cleared when the call ends. The browser is told only a display name.

**The two minutes are the server's.** The interview row has `chosen_minutes = 2` and `demo = true`; a database check (migration `00022`) allows 2 only for a demo and keeps 5 to 60 for everything else, and the rounds' real lengths are unchanged, so signed-in people are never offered 2. The first ticket fixes `limit_seconds = 120`; the call's start is set once, when the voice service accepts the ticket, from the database clock. Every later call (a refresh, a reconnect, a second tab, a changed request) works out its deadline from that same start time (`Call.Deadline`), so it can't add time, and past two minutes the call can't be opened (`ErrExpired`, answered "demo over"). In the call:

- from 25 seconds left (about 1:35) the interviewer is told to ask nothing new;
- at 12 seconds left (about 1:48) it stops what it was saying and the fixed closing line plays, from audio made once when the voice service starts (`Server.WarmDemo`; the call fetches it as it begins, so no speech is made while it is needed) and ends the call right after the last word;
- at 2:00 the call ends, whatever is happening: the interviewer talking, the visitor talking, a held answer or a lost connection. Two timers of the session's own do this, so it doesn't wait for the one-second tick.

There is no `LimitGrace` for a demo. Replies are told to be one or two short sentences, at most 25 words, and the opening is one greeting and one specific question about the strongest project. The plan (`interview.DemoPlan`) is built in, with no model call, so a demo is ready at once. A demo's code and whiteboard artifacts are refused by the voice service; the page shows only Conversation, Notes and Engine room.

**Tries and "busy".** A try is counted when the first ticket is made (a reconnect doesn't count again), in one transaction that holds an advisory lock, so two visitors can't both take the last place. In order: a demo or a real interview on the call (seen in the last 45 seconds, or a ticket made and not yet used) makes it busy, and that answer ("Someone else is using the demo right now. Try again in about 2 minutes.") uses no try; then the per-visitor, per-address and daily limits; then the day's model budget (the demo holds `WorstCaseUSD` for two minutes against `INTERVIEW_DAILY_BUDGET_USD`, and the real cost replaces it when the call ends). A real interview that starts during a demo waits in the voice service's existing queue for at most what is left of it. Totals are counted in Postgres, so a restart or a cleared cookie doesn't reset them. The address is known only when the connection comes from this machine or a private network, where `CF-Connecting-IP` is believed; the web app's rewrite passes that header on unchanged (checked with an echo server behind a Next dev server) and Cloudflare sets it to the visitor's address. It is stored only as a keyed hash (`demo_secret`, made once and kept in the database; an IPv6 address by its /64), for two days.

**The page** (`web/app/demo-interview`, `web/components/demo`). The form is shown on the page: the sample resume selected, "Upload yours instead" (and back), and the round and length shown as fixed. The preparation screen, the live call and their states are the shared `Prep`, `Live`, `Controls` and `InterviewRoom`; what differs (API path, the tools on the rail, where "back" goes, the notice, the privacy text, the end screen) comes from `InterviewMode` (`web/lib/interview/mode.tsx`), a context that defaults to the signed-in values. After the call the page shows the transcript, "Create an account" and "Try again". The tab keeps the demo's id in `sessionStorage`, so a refresh comes back to it; the clock is the server's. The page is `noindex`.

**Tested**

- Go: `internal/demo` (two visitors never reach each other's interview, import, ticket or transcript; the guest cookie and the session cookie are refused by every normal route; guests can't log in, reset a password or get a login session; no demo response holds the owner's email, phone, links, resume id, title or text, or the guest's, searched over full bodies with made-up data; a pinned resume of another account is refused; another round, a longer time or a resume id is refused; every limit, busy answers use no try; one place for two visitors at once; the budget; cleanup removes a guest and nothing else; admin numbers don't move), `internal/voice/demo_test.go` (the call ends by the deadline while the interviewer is speaking, while the visitor is speaking, after a reconnect and with two tabs, with only the session's own timers able to end it on time; the prompt), and the existing suites unchanged. These use short real clocks: a call whose deadline is a second or two away, with the closing time scaled to match.
- Browser (Chromium with a fake microphone, a real runner, the real speech models and a real language model): the form, preparation and call at 1440 and 390 px in light and dark; the sample resume, an upload and switching back; a refused microphone and typed answers; a busy server; used-up tries; a refresh in the middle of a call; the end screen. One complete spoken call is timed below.

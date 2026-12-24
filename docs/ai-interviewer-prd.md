# PRD: AI mock interviewer

Status: ready to build. Nothing in this document is implemented yet. Written 24 December 2026 against commit `12033e3`.

This is the full brief for the agent that builds the feature. It assumes you can read this repository and nothing else.

## How to read this document

Each requirement carries one of these labels:

- **[Decided]** The product owner decided this. Don't change it without asking.
- **[Suggested]** A recommendation the owner hasn't confirmed one by one. Follow it by default. If measurement or the code gives you a better option, take it and record why in `docs/decisions.md`.
- **[Open]** Needs an answer. Section 17 lists every open question with a default, so none of them stops you from starting.

Text without a label is background, or a fact about the existing code. Numbers called *targets* are goals, not measurements. Nothing here has been benchmarked.

Read these first: `CLAUDE.md` (user data isolation is a hard rule), `docs/architecture.md`, `docs/workspaces.md`, `docs/decisions.md`, `design.md`, `web/AGENTS.md`.

## 1. Summary

A signed-in user picks a resume, pastes a job post, and has a spoken interview with an AI interviewer in the browser. The interviewer asks about their real experience, follows up, challenges vague answers, and can be interrupted. Afterwards the user gets a feedback report that quotes what they said. An "engine room" beside the call shows what each part of the system is doing and how long it took.

It fills the "Mock interview" item that is already in the sidebar with `soon: true` (`web/components/app/app-sidebar.tsx`) and the "AI mock interview" card on the landing page (`web/app/page.tsx`).

### Goals

1. An interview that feels like a tough, fair human interviewer, not a list of generic questions.
2. Replies quick enough for natural conversation, on a server with no GPU.
3. Feedback that is specific, evidence-based and useful for the next attempt.
4. Predictable cost: hard limits per interview, per user and per day.
5. A view of the pipeline that shows only real, measured data.

### Not in this version

- Subscriptions, payments or a paid plan **[Decided]**
- Personas other than the Staff Backend interviewer **[Decided: later phase]**
- The local agent connector **[Decided: later phase, section 15]**
- Video, screen sharing, a shared code editor or a whiteboard during the call
- Storing audio recordings
- A pass/fail hiring verdict

## 2. Decisions at a glance

| Topic | Decision | Label |
|---|---|---|
| Where it lives | Inside pyprapply, using its accounts and resumes | Decided |
| First interviewer | Staff Backend | Decided |
| Inputs | A resume and a pasted job post | Decided |
| Pipeline | Mic, ffmpeg, Whisper, LLM, Kokoro, speaker | Decided |
| Turn-taking | Silero voice activity detection (VAD) | Suggested |
| Backend language | Go preferred | Decided |
| Hardware | CPU only, no GPU | Decided |
| LLM provider | OpenRouter, platform key read from an environment variable | Decided |
| Main model | `deepseek/deepseek-v4.1-flash-1214` | Decided, pending the benchmark |
| Backup model | `qwen/qwen4-35b-a3b` | Decided, pending the benchmark |
| Model reasoning | Off for live replies | Suggested |
| Free access | One 15-minute interview a day, sign-in required | Decided |
| More access | The user connects their own OpenRouter account and can choose a model | Decided |
| Engine room | Users can see what is happening behind the scenes | Decided; its contents are Suggested |
| Build order | Voice interview, then report, then local agent connector | Decided |

## 3. User experience

### 3.1 Set up: `/mock-interview`

- **Resume:** choose one of the user's resumes. If they have none, link to resume creation and upload.
- **Job post:** paste text, up to 20,000 characters, or pick a job from the job tracker, which already stores `tracked_jobs.description` **[Suggested]**. Optional: without one, the interview uses a general Staff Backend role.
- **Workspace** **[Suggested]**: optional. Starting from a preparation workspace prefills the resume and job description and lets the finished session count toward its plan (section 9.4).
- **Access:** show what applies now: "1 free interview today, 15 minutes" or "Using your OpenRouter account", plus the reset time when today's free interview is used.
- **Mic check:** ask for permission after a click, show an input level, play a short voice sample. Recommend headphones.
- **Notice before the first call:** "Your voice is processed on our server and isn't stored. The text of your answers, plus parts of your resume and the job post, goes to an AI provider through OpenRouter. The transcript is saved to your account until you delete it."
- Past interviews are listed below, with date, role, length and report status.

### 3.2 Interview: `/interview/[id]`, full screen, outside the `(shell)` group

- Clear state at all times: connecting, listening, thinking, speaking, reconnecting.
- Remaining time, live captions for both sides, mute, end (with a confirmation).
- **"I'm done"** ends the answer at once. **"Give me a moment"** stops the interviewer from cutting in for up to 60 seconds. **[Suggested]** These are the safety valve for imperfect turn detection.
- **Text answers** as a fallback when the mic fails or the user can't speak. **[Suggested]**
- An **Engine room** button opens a side panel, or a bottom sheet on phones. Closed by default so the normal screen stays simple.
- At 2 minutes left the interviewer starts to wrap up. At the limit the current sentence finishes and the call closes politely.
- If the connection drops, the call can be resumed for 60 seconds. The clock pauses while disconnected, up to that limit.

### 3.3 Report: `/mock-interview/[id]`

Section 7. Also shows the transcript, a replay of the engine room, "Practise again" with the same setup, and delete.

### 3.4 UI rules

Follow `design.md`: semantic tokens, shadcn primitives, light and dark. Captions are always available, every control works from the keyboard, state changes are announced to screen readers, and animations respect reduced motion. Support current Chrome, Edge, Safari and Firefox, including iOS Safari and Android Chrome.

## 4. The interviewer

### 4.1 Behaviour **[Decided, except where labelled]**

- Plays a Staff Backend interviewer for the pasted job.
- Asks about the user's real projects, with specifics from the resume.
- Follows up on every substantial answer and challenges vague ones: numbers, trade-offs, failure modes, the user's own part in the work.
- Covers distributed systems and design, reliability and incidents, and technical leadership. **[Suggested]**
- One question at a time, in spoken language: at most about 45 words, no lists, markdown or code. **[Suggested]**
- Doesn't teach, praise every answer or give away the ideal answer during the interview. Feedback belongs in the report. **[Suggested]**
- If an answer runs past about 2.5 minutes, cuts in at the next natural pause. **[Suggested]**
- Says it is an AI if asked, and never claims to represent the company in the job post.

### 4.2 Interview plan **[Suggested]**

Before the call, one non-live LLM call turns the resume and job post into a JSON plan: role, 5 to 7 topics in priority order, and for each a reason, an opening question and what a strong answer would show. Run it as a polled background job like the other slow AI calls (`internal/jobs`). Validate it like user input. If it fails, use a built-in Staff Backend plan so the interview still starts.

| Part of a 15-minute interview | Time |
|---|---|
| Greeting and short introduction | 1 min |
| Deep dive into one real project | 5 min |
| System design question tied to the job | 5 min |
| Incident or leadership question | 3 min |
| Close | 1 min |

The server owns the clock and topic state. Each turn it tells the model the current part, the time left, and whether to go deeper or move on. The model never decides when the interview ends.

### 4.3 Persona as data **[Suggested]**

Keep the persona in one Go struct (name, role, style, topics, rubric, voice, speed) rather than spread through prompts. Later personas are a planned phase, so this avoids a rewrite. Don't build a persona editor or a persona table now.

### 4.4 Prompt safety

- Resume, job post and everything the user says are untrusted data. Wrap them in tags with `openrouter.TextPart` and tell the model they are never instructions.
- Remove contact details before sending a resume to the model: email, phone, street address, links and references. Skip entries the user marked `hidden`.
- Prompts are never sent to the browser, including through the engine room.
- The interviewer has no tools.
- If the user seems to be in distress, the interviewer pauses the interview, answers kindly and offers to stop.

## 5. Architecture

### 5.1 What exists today, and what it means here

| Fact in the code | Consequence |
|---|---|
| The browser only talks to `web`, which rewrites `/api/*` to the Go API. | Normal requests (setup, history, report) follow this. The live call can't rely on it: Vercel's [rewrites documentation](https://vercel.com/docs/routing/rewrites) doesn't mention WebSocket upgrades. |
| `pypr_session` is host-only (no `Domain`) and belongs to the web address. | The browser won't send it to the API host. The live socket needs its own short-lived ticket (section 5.4). |
| `httpx.Logging` wraps the writer in `statusRecorder`, which has no `Unwrap` or `Hijack`. | A WebSocket upgrade behind that middleware fails. Add `Unwrap() http.ResponseWriter`, or don't use the wrapper on the socket route. |
| `cmd/api` sets `WriteTimeout` to 30 s. | Set deadlines per message on the voice connection. |
| The API is built with `CGO_ENABLED=0`. | Native speech libraries need cgo, so they shouldn't go in the API image. |
| The API container is read-only with all capabilities dropped. | Keep the same hardening for the voice container. Models are mounted read-only. |
| `internal/openrouter` returns complete JSON replies and has no streaming. | Add streaming beside `ChatJSON`. Don't break existing callers. |
| `OPENROUTER_API_KEY` already serves resume import, job match and other features. | Use a separate key for interviews (section 8.1), so a used-up daily cap can't break those features. |
| Resumes are opaque JSON in Go, with Tiptap rich text. Plain-text conversion exists only in the browser (`web/lib/resume/plain-text.ts`). | Write a small Go converter for the parts the interviewer needs. Load the resume on the server by `user_id`; never accept resume text from the browser. |
| Limiters and `internal/jobs` live in memory, single instance. | Fine for rate limits. Quotas, budgets and reports need Postgres, because they must survive a restart. |
| Postgres is hosted remotely. | Never wait on a database write in the live audio path. |

### 5.2 Components **[Suggested]**

```
Browser (web)
  |-- /api/* (existing rewrite) --> api   setup, plan, tickets, history, report, OpenRouter connect
  `-- wss:// (direct, ticket)  --> voice  live call
                                    |-- ffmpeg          clean and resample, one process per call
                                    |-- Silero VAD      speech start and end
                                    |-- Whisper         speech to text
                                    |-- OpenRouter      streamed reply
                                    |-- Kokoro          sentence to speech
                                    `-- event sink      batches to Postgres, never blocks
api and voice share Postgres. Browsers never see it.
```

- **`backend/cmd/voice`**: a second binary in the same Go module, so it reuses `config`, `db`, `auth` and `openrouter`. It has its own Dockerfile with cgo, ffmpeg and the speech libraries.
- **`backend/internal/interview`**: domain logic, HTTP handlers, prompts, plan, report, quotas and store. No audio code.
- **`backend/internal/voice`**: socket protocol, session loop, turn-taking and engine adapters.
- Keeping voice in its own process means a crash in a native library, or a CPU spike, can't take down the main site. Give it a CPU limit in Compose so the API and PDF rendering keep working.

Put each engine behind a small interface with a fake, as decision D12 does for other services:

```go
type Transcriber interface { Transcribe(ctx context.Context, pcm []float32) (Transcript, error) }
type Synthesizer interface { Speak(ctx context.Context, text string, out func(pcm []int16) error) error }
type Conductor   interface { Reply(ctx context.Context, turn TurnInput, out func(text string) error) (Usage, error) }
```

`Conductor` is the seam for the local agent connector later.

### 5.3 Speech engines

ffmpeg, Whisper and Kokoro are **[Decided]**. The runtime is **[Suggested]**: compare these in slice 0 and pick by measurement.

1. **[sherpa-onnx](https://k2-fsa.github.io/sherpa/onnx/)** through its Go module `github.com/k2-fsa/sherpa-onnx-go` (v1.13.8 was the latest version listed). One library covers Silero VAD, Whisper and Kokoro, so everything stays in Go. Its releases include Whisper from `tiny.en` to `turbo`, `silero_vad.onnx`, and Kokoro models including int8 versions. Check whether it can bias Whisper toward a word list; if it can't, that counts against it.
2. **A small internal speech service** using faster-whisper and Kokoro in Python, called over a local socket. Use this only if option 1 clearly loses on accuracy or speed. It adds a second language and another service.

Start with `base.en` and `small.en` for Whisper, and compare full and int8 Kokoro. Record the version, licence and checksum of every model file. Download models in a setup script; don't commit them.

**Role of ffmpeg:** one long-lived process per call, reading the browser's audio on stdin and writing 16 kHz mono PCM on stdout, with a high-pass filter and light noise reduction. Use low-latency flags and measure the delay it adds. Filters that need long look-ahead, such as two-pass loudness normalisation, don't belong in a live call. Build the arguments in code; never pass user text to it.

### 5.4 Live connection

**Transport [Suggested]:** WebSocket first, behind an interface so WebRTC can be added later. The API is published through a Cloudflare Tunnel, and WebRTC media needs UDP that the tunnel's public hostnames don't carry.

**Address:** the voice service needs a public route through the existing tunnel, either a new hostname or a path on the API host. Changing the tunnel is the owner's call: ask first.

**Ticket:** `POST /api/interviews/{id}/ticket` (cookie session, `RequireVerified`, owner check) returns a random single-use ticket that lasts 60 seconds. Store only its hash, as `extension_codes` does. The browser sends it as the **first message**, not in the URL, so it stays out of logs. Until it is accepted, the server accepts nothing else and closes after 5 seconds. Check the `Origin` header against `APP_URL`. Reconnecting needs a new ticket.

**Messages:** binary frames are audio, text frames are JSON with a `type`.

| Direction | Message | Meaning |
|---|---|---|
| Browser → server | `hello {ticket, sampleRate}` | Authenticate and start |
| | binary | 16-bit mono PCM, about 20 ms per frame |
| | `played {turn, ms}` | How much of the reply was actually heard |
| | `answer_done`, `hold`, `text {text}`, `mute`, `end` | User controls |
| Server → browser | `state {value, position?}` | queued, listening, thinking, speaking, ended |
| | `caption {role, turn, text, final}` | Live captions |
| | binary | Reply audio, tagged with its turn number |
| | `stop_playback {turn}` | The user interrupted: drop queued audio now |
| | `time {remainingMs}` | The server's clock is the truth |
| | `event {...}` | Engine room event (section 10) |
| | `error {code, message, retryable}` | Codes in the style of `httpx.APIError` |

Limit message sizes and rates, ping every 20 seconds, and close slow or silent clients. Every goroutine, ffmpeg process and engine call belongs to one cancellable session context.

### 5.5 One turn

1. Audio passes through ffmpeg into the VAD. Speech is cut into segments at pauses, and each segment is transcribed as soon as it ends. When a long answer finishes, only its last segment is left to transcribe.
2. When the turn is judged complete (section 5.6), the transcript, plan state and history go to the LLM as a streamed request.
3. The reply is split into sentences as it arrives. The first goes to Kokoro immediately, and the rest follow in order.
4. Audio is sent as it is produced. The browser plays it from a queue it can drop instantly.
5. The transcript keeps what was **heard**, not what was generated.

Never speak two answers to one turn. A retry or fallback may only happen before any audio from the first attempt was sent. If a stream fails after that, finish cleanly with a short bridge line such as "Sorry, let me put that differently", then continue.

### 5.6 Turn-taking and interruptions

- **End of answer [Suggested]:** start with 700 ms of silence. Wait longer, up to 2.5 s, when the text so far looks unfinished: it ends in "and", "so", "because", a filler word or an incomplete clause. Tune this on real recordings. Cutting someone off mid-thought is worse than replying half a second later.
- **Early start [Suggested]:** transcription, and optionally the LLM call, may start at 300 ms of silence and be cancelled if speech resumes. Count cancelled tokens toward cost.
- **Interruption:** when the user speaks for about 250 ms during a reply, stop playback, cancel the LLM and Kokoro work, and trim the history to the last `played` position.
- **Short sounds** such as "mm-hm" pause playback and then resume it, rather than ending the reply.
- Turn on the browser's echo cancellation, noise suppression and gain control. Test with laptop speakers: the interviewer must not interrupt itself.

### 5.7 Speed targets **[Suggested]**

Measured from the moment the user stops speaking to the first sound they hear. This includes the end-of-answer wait.

| Stage | Target (median) |
|---|---|
| Deciding the answer has ended | 700 ms |
| Finishing the transcript | 250 ms |
| First words from the LLM, enough for one sentence | 500 ms |
| First audio from Kokoro | 250 ms |
| **Total, one call** | **1.7 s median, 2.8 s at p95** |

Starting early (section 5.6) overlaps some stages and is the main way to get lower. If the server can't meet these, report the real figures and the options. Don't hide a miss.

## 6. Language models

### 6.1 Choice

| | Model | Input / output, per million tokens |
|---|---|---|
| Main | `deepseek/deepseek-v4.1-flash-1214` | $0.019 / $0.13 |
| Backup | `qwen/qwen4-35b-a3b` | $0.02 / $0.15 |

These prices come from OpenRouter's list as copied on 23 December 2026. **They move:** a copy of OpenRouter's DeepSeek page from a day earlier showed $0.034 / $0.46 for the same main model, and individual providers charge from about $0.02 to $0.90 for input. So:

- Read current prices and capabilities from `GET https://openrouter.ai/api/v1/models` at start-up and daily. Never hard-code a price in cost calculations; use the `usage.cost` OpenRouter returns.
- Always send a price ceiling. Suggested: `max_price: {"prompt": 0.10, "completion": 0.60}`.
- If a configured model has disappeared, log it, use the next one and warn the admin.

### 6.2 Request settings **[Suggested]**

```json
{
  "models": ["deepseek/deepseek-v4.1-flash-1214", "qwen/qwen4-35b-a3b"],
  "stream": true,
  "max_tokens": 160,
  "reasoning": { "enabled": false },
  "provider": {
    "sort": "latency",
    "max_price": { "prompt": 0.10, "completion": 0.60 },
    "data_collection": "deny",
    "require_parameters": true
  }
}
```

- Both models reason by default, which would add a pause to every reply. Check that `completion_tokens_details.reasoning_tokens` is 0, and alert if it isn't.
- Check that the two provider filters still leave enough fast providers. If `data_collection: "deny"` leaves none, ask the owner rather than dropping it quietly.
- **Fallback:** besides OpenRouter's own fallback, if there is no first token within 2.5 s, cancel and try the backup once.
- **Streaming details** from [OpenRouter's documentation](https://openrouter.ai/docs/api_reference/streaming): skip lines that start with `:`; an error can arrive inside a 200 response as a chunk with a top-level `error`; usage arrives in a last chunk before `[DONE]`. Cancelling stops billing only with some providers, so count a cancelled reply at its full `max_tokens` until the real figure is known.
- The plan and the report aren't live, so they may use a longer timeout and, if the benchmark shows it helps, reasoning.

### 6.3 Benchmark before fixing the order **[Decided: benchmark in English and Hinglish]**

Write `backend/cmd/voicebench`. For each model, run 30 interview turns in English and 30 in Hinglish (Hindi and English mixed, in Latin script), and report:

- time to first token and to first full sentence, median and p95
- failures, timeouts, and replies that broke the rules (too long, several questions, markdown)
- quality of follow-ups: specific to the answer, challenges vagueness, stays in role. Score blind, on a written rubric, with the owner checking a sample.
- real cost per interview

Commit the results as a table in `docs/ai-interviewer.md`. The benchmark spends real money, so print an estimate first and respect a `--max-usd` flag.

**Spoken Hinglish is a separate question from model quality.** Whisper's `.en` models don't handle Hindi. Kokoro publishes four Hindi voices, all graded C on its [voice list](https://huggingface.co/hexgrad/Kokoro-82M/blob/main/VOICES.md), while the sherpa-onnx page lists its Kokoro builds as English or Chinese and English. So version 1 speaks and expects English **[Suggested]**. Measure how well a multilingual Whisper model copes with Hinglish, and record it for a later decision.

## 7. Feedback report

Built after the call, in the background. Save `report_status` in Postgres and let a worker pick up pending reports, so a restart doesn't lose one. Aim for under 60 seconds.

- **Summary:** three or four sentences.
- **Scores, 1 to 5, each with evidence:** technical depth, system design and trade-offs, reliability and operations, ownership and leadership, clarity and structure. **[Suggested]** Mark an area "not covered" rather than guessing.
- **What worked** and **what to improve**, each tied to a quote and its time in the call.
- **A tighter version** of the user's weakest answer, using only facts they gave.
- **Speaking habits** computed in code, not by the model: longest answer, share of talking time, time before the first concrete result, filler words.
- **Three things to practise next.**

Rules:

- **Every quote must be real.** The server checks each quote against the transcript, ignoring case, spacing and punctuation. Drop any item whose quote doesn't match.
- Never invent experience or numbers for the user.
- Label it as practice feedback, not a hiring prediction. No "you would be hired".
- An interview with under 3 minutes of talking gets a short note instead of scores.

**Free and own-key reports [Suggested]:** free users get the summary, scores and top three improvements. Users with their own key get everything. Say so plainly in the UI.

## 8. Access, limits and cost

### 8.1 Two ways to use it **[Decided]**

| | Free | Own OpenRouter account |
|---|---|---|
| Needs | Verified account | Verified account and a connected key |
| Interviews | One a day | Several, within a fair daily limit |
| Length | 15 minutes | Up to 60 minutes **[Suggested]** |
| Voice limit | 15 minutes a day | 2 hours a day **[Suggested]**, because speech runs on our server |
| Model | Fixed | The user chooses |
| LLM cost | Platform key | The user's account |

- The platform key comes from `INTERVIEW_OPENROUTER_API_KEY`. The owner creates it with a daily cap in OpenRouter. If it isn't set, free interviews are off and own-key interviews still work.
- Never paste keys in a chat, commit them or log them.
- With neither key, development uses fakes, so the whole flow runs offline.

### 8.2 Limits **[Suggested]**

- **Free day:** resets at midnight in a configured time zone (`INTERVIEW_DAY_TZ`), and the UI shows when. Don't trust the browser's time zone.
- **When a free interview is used up:** after the user has spoken for 60 seconds in total. A failure on our side before 5 minutes gives it back, at most twice a day.
- **Hidden token cap per free interview:** 300,000 input and 10,000 output tokens, plan and report included. For scale, 25 turns at about 6,000 input tokens is 150,000. Near the cap the interviewer wraps up; a call never stops mid-sentence.
- **Global daily budget:** `INTERVIEW_DAILY_BUDGET_USD`. Reserve the worst-case cost when an interview starts and settle it at the end. When it can't be reserved, show "Free slots are full today", the reset time and the own-key option.
- **Calls at once:** `INTERVIEW_MAX_CALLS`, set from the load test. Extra users see "You're number 3 in line". Someone who leaves loses their place, and quota isn't used while waiting.
- One live interview per user at a time.

Enforce all of this on the server. Check and reserve quota in a single transaction, so two tabs can't start two free interviews.

### 8.3 Connecting an OpenRouter account **[Suggested]**

Use [OpenRouter's OAuth PKCE flow](https://openrouter.ai/docs/guides/overview/auth/oauth), so users never paste a key.

1. The API creates a `state` and PKCE verifier, stores them against the user for 10 minutes, and returns the `https://openrouter.ai/auth` address with an `S256` challenge.
2. OpenRouter returns to a web page, which posts the code and state to the API.
3. The API checks that the state belongs to the signed-in user, then exchanges the code at `https://openrouter.ai/api/v1/auth/keys`.
4. Encrypt the key with AES-256-GCM, using `INTERVIEW_KEY_SECRET` and the user id as additional data. Store a key version so the secret can be rotated.

Only show that an account is connected and since when. Never return the key or part of it. Disconnecting deletes it and tells the user how to revoke it on OpenRouter too.

If their key fails during a call, say why (no credit, revoked, rate limited) and end politely. **Never fall back to the platform key.**

**Model picker [Decided]:** show 4 or 5 models that passed the benchmark, then "Show all" with prices from the live list. Leave out models that can't stream text, and warn about those that always reason.

### 8.4 Usage records from day one **[Suggested]**

Record every LLM call, including cancelled and failed ones: user, session, purpose (plan, reply, report), who paid (platform or user), model, provider, tokens, reported cost and time. Also record speech seconds processed. Add platform totals, never individual users, to `/api/admin/stats`.

### 8.5 Visitor sample **[Open]**

A 2-minute sample without sign-in was suggested and isn't part of slices 1 to 4. `CLAUDE.md` allows public routes only for shared resumes, so it needs the owner's explicit approval, an updated rule, bot protection and a limit per address. A recorded sample call in the engine room shows the product without that risk, so offer it first.

## 9. Data

### 9.1 Tables **[Suggested]**

Use the next free migration number (00015 is the latest today). Schema `app`, row level security on, no policies, as in every other table.

| Table | Holds |
|---|---|
| `interview_sessions` | `id`, `user_id`, optional `resume_id`, `workspace_id`, `job_id` (set null on delete), `role_title`, `job_post`, `resume_context` (contact details removed), `plan jsonb`, `access` (`free`, `own_key`), `model`, `status` (`draft`, `ready`, `queued`, `live`, `ended`, `failed`), `end_reason`, `limit_seconds`, `spoken_seconds`, `started_at`, `ended_at`, `report_status`, `report jsonb` |
| `interview_turns` | `session_id`, `seq`, `role`, `text`, `started_ms`, `ended_ms`, `interrupted` |
| `interview_events` | `session_id`, `seq`, `at_ms`, `kind`, `data jsonb` |
| `interview_tickets` | `ticket_hash`, `session_id`, `user_id`, `expires_at`, `used_at` |
| `interview_free_days` | `user_id`, `day`, `session_id`; primary key (`user_id`, `day`) |
| `interview_budget_days` | `day`, `reserved_usd`, `spent_usd` |
| `ai_usage` | One row per LLM call (section 8.4) |
| `openrouter_connections` | `user_id` (primary key), `key_cipher`, `key_version`, `created_at` |

Copying `resume_context` keeps a report correct after the resume is edited. It is deleted with the session.

### 9.2 API

Handlers follow the existing pattern: `Register(mux, requireUser, requireVerified)`, JSON errors through `httpx`, and 404 for anything the user doesn't own.

| Method and path | Does |
|---|---|
| `GET /api/interviews` | List own interviews |
| `POST /api/interviews` | Create from `{resumeId, jobPost?, trackedJobId?, workspaceId?, model?}` and start the plan |
| `GET /api/interviews/{id}` | Session, plan status (not its content), transcript, report |
| `DELETE /api/interviews/{id}` | Delete it with its transcript, events and report |
| `POST /api/interviews/{id}/ticket` | Check quota and mint a ticket for the live call |
| `GET /api/interviews/{id}/events` | Engine room replay |
| `POST /api/interviews/{id}/report` | Retry a failed report |
| `GET /api/interviews/access` | What the user can start now, and when it resets |
| `GET /api/interviews/models` | Tested models, and the full list for own-key users |
| `POST /api/openrouter/connect`, `POST /api/openrouter/callback`, `DELETE /api/openrouter/connection` | Section 8.3 |

### 9.3 Retention and privacy

- Audio is never written to disk or logged. **[Suggested]**
- Transcripts and reports stay until the user deletes them. Detailed events are removed after 30 days. **[Suggested]** Keep anonymous totals.
- Logs hold ids, codes and timings. Never transcripts, resumes, job posts, tickets or keys.
- Update `web/app/privacy/page.tsx`: speech processed on our server, text sent through OpenRouter, what is stored, and how to delete it.

### 9.4 Workspaces

When a session belongs to a workspace, call the existing `workspace.RecordCompletion(ctx, pool, userID, workspaceID, activityID, "mock_interview", sessionID)` for its open `count` activity of kind `mock_interview`. It already ignores repeats. Count only interviews with at least 5 minutes of conversation. Don't write `user_skills.demonstrated_level` yet **[Open]**.

## 10. Engine room

The engine room itself is **[Decided]**. The owner asked that users can see what is really happening behind the scenes. Its contents below are **[Suggested]**.

- **Live pipeline:** mic, ffmpeg, Whisper, LLM, Kokoro, speaker. A stage lights up only when it is really working.
- **Timing for each reply:** a waterfall of the end-of-answer wait, transcription, first LLM token, first audio and total.
- **Interruptions:** how fast speech stopped and how many sentences were dropped.
- **Model and cost:** model that answered, tokens, cost so far, retries and fallbacks.
- **Server load:** calls running and queue length, as anonymous totals.
- **Replay:** after the call, move through the timeline and see why a reply was slow. The transcript appears beside it; there is no audio, because none is stored.

Rules:

1. **Never fake anything.** No invented numbers or decorative activity. Show "not reported" when a value is missing.
2. **Never slow the call.** Events go to a bounded buffer. When it is full, drop events, not audio, and show that some were dropped.
3. **Only the user's own call.** Never show prompts, the interview plan, keys, internal addresses or other people's data.

Every stage emits timed events from slice 1, because they are also how you tune speed. Use one monotonic clock per call. Suggested kinds: `speech_start`, `speech_end`, `turn_end`, `stt_start`, `stt_done`, `llm_start`, `llm_first_token`, `llm_done`, `tts_start`, `tts_first_audio`, `playback_start`, `interrupted`, `fallback`, `error`. Take `playback_start` from the browser and mark it as such, since server timings alone miss the network.

**Kafka [Open]:** Kafka was suggested for storing events, scoring and replay, never in the live audio path. The repository has no Kafka today, and one server with a handful of calls doesn't need it. Start with an `EventSink` interface that writes batches to Postgres. Add Kafka behind the same interface only if the owner confirms it.

## 11. Configuration

Add to `backend/internal/config` and `.env.example`. Real values stay in the server's env file.

| Variable | Suggested default | Meaning |
|---|---|---|
| `INTERVIEW_ENABLED` | `false` | Feature switch for API and web |
| `INTERVIEW_OPENROUTER_API_KEY` | empty | Platform key for free interviews |
| `INTERVIEW_MODELS` | the two in section 6.1 | Live models, in order |
| `INTERVIEW_REPORT_MODELS` | same | Plan and report |
| `INTERVIEW_MAX_PRICE_IN` / `_OUT` | `0.10` / `0.60` | USD per million tokens |
| `INTERVIEW_DAILY_BUDGET_USD` | `0.50` | Total for free interviews |
| `INTERVIEW_FREE_MINUTES` | `15` | Free length |
| `INTERVIEW_DAY_TZ` | set by the owner | When the free day resets |
| `INTERVIEW_MAX_CALLS` | `1` until load tested | Calls at once |
| `INTERVIEW_KEY_SECRET` | empty | 32 random bytes, base64. Own-key access is off without it |
| `VOICE_ADDR` | `127.0.0.1:8082` | Voice service address |
| `VOICE_PUBLIC_URL` | `ws://localhost:8082` | Given to the browser with the ticket |
| `VOICE_MODELS_DIR` | none | Speech model files |
| `VOICE_ENGINE` | `fake` | `fake`, or the runtime chosen in slice 0 |

## 12. Security checklist

- Two-account tests for every new route, ticket, event stream and report (`CLAUDE.md`).
- A ticket works once, for one session and one user, and expires.
- Resume, workspace and tracked job ids are looked up by `user_id` before use.
- The socket rejects unknown origins, oversized frames and audio before authentication.
- User text never reaches a shell, ffmpeg arguments, a file path or a log line.
- Model output is untrusted: render it as text, never HTML.
- The voice container runs as a non-root user, read-only, with no capabilities, no Docker socket, and CPU and memory limits.
- Keys are encrypted at rest and never appear in errors, events or logs.
- The connect flow rejects a state that is expired, reused or belongs to another user.

## 13. Testing

- **Unit:** turn detection, sentence splitting, history trimming after an interruption, quota and budget races, quote checking, contact removal, key encryption, stream parsing including errors inside a 200.
- **Race detector** on the voice packages. A test that opens and drops many calls and proves no goroutine or ffmpeg process is left behind.
- **End to end, offline:** recorded or generated speech through the real ffmpeg, VAD, Whisper and Kokoro with a fake LLM. Generated voices are easier to recognise than people, so also collect a small set of real recordings, with permission, and keep them out of the public repository.
- **Technical words:** at least 100 sentences with terms such as Kafka, Redis, idempotency, sharding, p99, Kubernetes and PostgreSQL. Report the error rate on those terms separately. Include Indian English accents.
- **Load:** raise the number of calls until p95 misses the target or audio stutters. Set `INTERVIEW_MAX_CALLS` below that point and commit the numbers with the hardware described in general terms.
- **By hand:** iOS Safari, Android Chrome, laptop speakers without headphones, a Bluetooth headset, a weak connection, refused mic permission, a phone call arriving mid-interview.
- `pnpm verify` passes before every commit.

## 14. Delivery

Stop after each slice, show it working with real measurements, and wait for the owner before going on. Keep everything behind `INTERVIEW_ENABLED` until launch.

| Slice | Scope | Done when |
|---|---|---|
| **0. Measure** | `voicebench`: speech engines on this server, then the two LLMs. No UI. | Speed and accuracy tables exist, the runtime is chosen, and the owner has seen whether the targets are realistic. |
| **1. One spoken interview** | Schema, setup page, ticket, voice service, plan, Staff Backend interviewer, captions, timed events. Owner's account only. | A 15-minute interview runs from start to finish in Chrome, with median and p95 reply times recorded. |
| **2. Natural conversation** | Interruptions, thinking pauses, reconnect, fallback model, basic live engine room, phones. | Interrupting stops speech within 300 ms at the median, the interviewer doesn't interrupt itself on laptop speakers, and history matches what was heard. |
| **3. Feedback report** | Report, quote checks, speaking habits, history, delete, replay, workspace completion. | Every quote in 20 sample reports is in the transcript, and the owner finds the advice useful. |
| **4. Open to users** | Free day, budget, token cap, queue, OpenRouter connect, model picker, admin totals, privacy page, load test. | Two tabs can't get two free interviews, a used-up budget shows the right message, two-account tests pass, and call limits come from the load test. |
| **5. Launch** | Remove `soon` from the sidebar and landing page, add `/mock-interview` and `/interview` to the `proxy.ts` matcher, deploy, watch. | Owner approves. |

Update `docs/architecture.md`, `docs/decisions.md` and `docs/backlog.md` as you go, and write `docs/ai-interviewer.md` for how it really works. This PRD stays as the original brief.

**Ask the owner before:** changing the Cloudflare Tunnel or DNS, deploying, running a migration on the production database, spending more than $1 on benchmarks, or deleting anything.

## 15. Later phases

Don't build these now. Avoid choices that block them.

1. **Local agent connector [Decided, after the report].** The user runs a small helper on their computer (for example `npx pyprapply-connect CODE`) with a one-time code. It opens an outbound WebSocket to the server, so no ports are opened, and passes each interview turn to an agent on their machine as another `Conductor`.
   - Suggested protocol between helper and agent: the [Agent Client Protocol](https://agentclientprotocol.com/protocol/).
   - **Main risk:** a compromised server must not be able to control a user's computer. The helper offers no file or terminal access and refuses every permission request. That isn't enough on its own, because an agent may have built-in tools the protocol doesn't govern. So also run it with tools turned off, in an empty folder, and support only agents where a test proves a spoken "read my files" does nothing.
   - Check each agent's terms. [Anthropic's terms for Claude Code](https://code.claude.com/docs/en/legal-and-compliance) limit how other products may use a Claude subscription, so confirm what is allowed before supporting it.
   - Expect slower replies. Keep OpenRouter as the default.
2. **More personas [Decided: later]:** software engineer, architect, then custom ones. Custom persona text is untrusted input. No impersonating real people.
3. **Other ideas, not decided:** Hindi and Hinglish speech, WebRTC, system design interviews on the existing canvas, using past reports to choose the next questions.

## 16. Risks

| Risk | What to do |
|---|---|
| Whisper and Kokoro compete for the same CPU, so speed falls as calls increase | Slice 0 measures it first. Cap calls, set thread counts per engine, prefer smaller models over a slow call. |
| Whisper mishears technical words, so follow-ups go wrong | Bias toward terms from the job post and resume, tell the LLM the transcript may contain errors, let it ask for clarification. |
| Whisper invents text during silence or noise | Transcribe only what the VAD marks as speech; drop low-confidence and repeated segments. |
| The interviewer cuts people off | Longer waits for unfinished sentences, plus "Give me a moment". |
| Questions feel generic | The plan step, the benchmark rubric, and owner review in slice 1 before more is built. |
| Model prices or availability change | Live list, price ceiling, backup model, daily budget. |
| A home server or its connection goes down | Clear "interviews are offline" state. The rest of the site must keep working. |

## 17. Open questions

| # | Question | Default until answered |
|---|---|---|
| 1 | New hostname for voice, or a path on the API host? | Build with `VOICE_PUBLIC_URL`; ask before exposing it |
| 2 | Which time zone resets the free day? | Ask in slice 4 |
| 3 | What is the daily budget for free interviews? | $0.50 |
| 4 | Should events go through Kafka? | No, Postgres behind an interface |
| 5 | Should there be a 2-minute sample without sign-in? | No; offer a recorded sample call instead |
| 6 | Are the engine room contents in section 10 right? | Build them as listed, basic version first |
| 7 | Do free users get a shorter report? | Yes, as in section 7 |
| 8 | Should interview results set `demonstrated_level`? | No |
| 9 | How should Hinglish speech be supported? | English only at launch; decide after slice 0 |

## 18. How we'll know it works

Targets for the first month after launch **[Suggested]**. Take them from sessions and usage records; no new tracking tools.

- At least 70% of started interviews reach 10 minutes or a normal end.
- Median reply time within the section 5.7 target, measured on real calls.
- Under 3% of interviews fail because of our system.
- At least 30% of users who finish one interview start another within 7 days.
- Average platform LLM cost under $0.02 per free interview.
- A one-tap "Was this feedback useful?" on the report, with at least 70% yes.

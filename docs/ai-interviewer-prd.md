# PRD: resumes and AI mock interviews

Status: ready to build. Nothing in this document is implemented yet. Version 2, 24 December 2026, written against commit `12033e3`.

This is the full brief for the agent that builds the product. It assumes you can read this repository and nothing else.

**What changed since version 1** (the first commit of this file):

- The product is reduced to two things: resumes and mock interviews. Workspaces, the job tracker and job matching go (section 13).
- There are seven interview rounds, including HR, instead of one Staff Backend interviewer. Level now comes from the user's experience.
- Starting an interview opens a side panel (section 3.1).
- The interview screen has a workbench: text editor, code editor and whiteboard, switched from a thin icon rail (section 5).
- HLD and LLD use the standard Excalidraw board, unchanged, so there is no new tool to learn. The design is checked outside the canvas (sections 5.1 and 5.6).
- The user picks the length, with a recommended one already selected: 30, 45 or 60 minutes for DSA, HLD and LLD, and 15 or 30 for the other rounds. The questions fit the chosen length (sections 4.1 and 4.6).
- Use is measured in monthly credits: 1 credit is 1 interview minute, and free users get 90 a month. Paid plans, including using your own OpenRouter key, come in a later phase (sections 9 and 18).
- The interview screen opens with an explanation and a tour. The clock starts only when the user clicks **Start** (section 3.2).
- The user's camera is optional.
- There is a motion and design section with recommended agent skills (section 12).

If you started from version 1, the voice pipeline, models, limits and engine room are the same. The setup flow, persona, data model and delivery slices are not.

## How to read this document

Each requirement carries one of these labels:

- **[Decided]** The product owner decided this. Don't change it without asking.
- **[Suggested]** A recommendation the owner hasn't confirmed one by one. Follow it by default. If measurement or the code gives you a better option, take it and record why in `docs/decisions.md`.
- **[Open]** Needs an answer. Section 20 lists every open question with a default, so none of them stops you from starting.

Text without a label is background, or a fact about the existing code. Numbers called *targets* are goals, not measurements. Nothing here has been benchmarked.

Read these first: `CLAUDE.md` (user data isolation is a hard rule), `docs/architecture.md`, `docs/decisions.md`, `design.md`, `web/AGENTS.md`. For the parts you will reuse, read sections 5 to 7 of `docs/workspaces.md`.

## 1. Summary

pyprapply becomes a focused product: **build a resume, then practise the interviews it gets you.**

A signed-in user clicks **Start interview**. A side panel asks for a resume, a job description, optionally a company, and the round. The interview screen explains what will happen and gives a short tour. When the user clicks **Start**, the clock starts and they have a spoken interview with an AI interviewer who asks about their real experience, follows up and challenges vague answers. When the talk turns to code or design, they switch to a code editor or whiteboard beside the conversation, and the interviewer can see that work and discuss it. Afterwards they get a feedback report that quotes what they said. An "engine room" shows what each part of the system is doing and how long it took.

### Goals

1. An interview that feels like a tough, fair human interviewer for that round, level and job.
2. Replies quick enough for natural conversation, on a server with no GPU.
3. Feedback that is specific, evidence-based and useful for the next attempt.
4. An interface people remember: fluid, polished and clearly part of the existing design.
5. Predictable cost: hard limits per interview, per user and for the whole platform.
6. A view of the pipeline that shows only real, measured data.

### Not in this version

- Payments and paid plans. The credit balance is built now, and paying for more comes later **[Decided]**
- Connecting your own OpenRouter account (later phase, question 17)
- The local agent connector **[Decided: later phase, section 18]**
- Uploading, recording or analysing the user's camera video
- A video avatar for the interviewer
- Storing audio recordings
- A pass/fail hiring verdict

## 2. Decisions at a glance

| Topic | Decision | Label |
|---|---|---|
| Product scope | Resumes and mock interviews only | Decided |
| Removed | Workspaces, job tracker, job matching | Decided; how to remove them is Suggested |
| Start flow | Side panel: resume (choose or upload), job description, optional company, round | Decided |
| Rounds | HR, hiring manager, DSA, LLD, HLD, AI engineer, machine coding | Decided |
| Interview length | The user picks: DSA, HLD, LLD 30, 45 or 60 minutes; other rounds 15 or 30. A recommended length is pre-selected, and the questions and their level fit it | Decided; which length is recommended is Suggested |
| Before the clock | Explanation and tour on the interview screen; the timer and credits start at the Start click | Decided |
| Difficulty | From the user's experience and the market standard | Decided; the level table is Suggested |
| Interview screen | Text editor, LeetCode-style code editor, whiteboard; switch at any time from a thin icon rail | Decided |
| HLD and LLD drawing | A tool people already meet in real interviews, with nothing new to learn; diagrams are checked | Decided; standard Excalidraw, and the way of checking, are Suggested |
| Camera | Optional, only to make it feel real, with a message saying so | Decided |
| Look and feel | Excellent animation, in the existing design language | Decided |
| Pipeline | Mic, ffmpeg, Whisper, LLM, Kokoro, speaker | Decided |
| Turn-taking | Silero voice activity detection (VAD) | Suggested |
| Backend language | Go preferred | Decided |
| Hardware | CPU only, no GPU | Decided |
| LLM provider | OpenRouter, platform key read from an environment variable | Decided |
| Main model | `deepseek/deepseek-v4.1-flash-1214` | Decided, pending the benchmark |
| Backup model | `qwen/qwen4-35b-a3b` | Decided, pending the benchmark |
| Model reasoning | Off for live replies | Suggested |
| Credits | 1 credit is 1 interview minute. Later AI features get their own price in credits | Decided |
| Free plan | 90 credits a month, shown as "1.5 hours of interviews", sign-in required. When they run out, the interview closes and the report is made | Decided; the amount is a starting guess, kept in config |
| Paid plans, later | Pro ₹300 a month with 600 credits, shown as "10 hours of interviews"; own OpenRouter key ₹200 a month with up to 600 voice minutes | Decided; the amounts are starting guesses |
| Engine room | Users can see what is happening behind the scenes | Decided; its contents are Suggested |

## 3. User experience

### 3.1 Start an interview: the side panel **[Decided]**

**Start interview** is the main action on `/mock-interview` and on each resume card, where it replaces "Prepare for a role". It opens a panel from the right, over the page the user is on. Use the existing `Sheet`, wider than its default (about 480 px), full width on phones. From a resume card, that resume is already selected.

| Field | Behaviour |
|---|---|
| **Resume** | Choose from the user's resumes, latest first, or upload one here. `UploadResumeButton` already accepts `onImported`, so the user stays in the panel. Reading a file can take up to a minute, so the other fields stay usable. |
| **Job description** | Paste text, up to 20,000 characters. If it's empty, say that the interview will use a general role for their level. **[Suggested: optional]** |
| **Company** | Optional: "Preparing for a specific company?" Search a short list or type any name (section 4.4). |
| **Round** | Seven cards with an icon and one line on what to expect. |
| **Length** | The lengths this round offers, with the recommended one selected and labelled "Recommended". Changing the round selects that round's recommendation. One line says what the length covers, such as "One problem with a follow-up". |
| **Level** | "Set to Senior, from about 7 years of experience". The user can change it. **[Suggested]** |
| **Credits** | "90 credits left this month", what this interview costs (the chosen minutes), and when credits renew. |

- The primary button is **Start interview**. It works once the required fields are filled, creates the interview, starts preparing the questions and opens the interview screen. **It doesn't start the clock.**
- **[Suggested]** Lengths the user can't cover stay visible but can't be picked, with the reason: "Needs 45 credits, you have 32". If the recommended one is out of reach, select the longest that fits. If none fits, offer "Use your last 12 minutes", another round, or waiting until a shown date. Do the same for the daily maximum (section 9.2). With under 3 credits left, an interview can't start.
- Closing the panel keeps what was entered until the page is reloaded.

### 3.2 Interview: `/interview/[id]`, full screen, outside the `(shell)` group

#### Before the clock starts **[Decided]**

The screen opens in a preparation state. Nothing here uses interview time or credits.

1. **What is going to happen:** the round, the interviewer, the length, the parts of the interview, how to answer, and that a report follows.
2. **Tour:** a short walk over the real screen, pointing at the interviewer, the captions, the rail and each tool, the timer, and the mute, "I'm done" and end buttons. **[Suggested]** About five stops, each one sentence, with Next, Back and Skip. Users who have finished an interview go straight to step 3 and can replay the tour. Point at Excalidraw's toolbar, but don't teach it.
3. **Get ready [Suggested]:** ask for the microphone after a click, show a live level, play a short voice sample and recommend headphones. Offer the optional camera (section 3.3). Meanwhile the server finishes the question plan and prepares the interviewer's first sentence.
4. **Start:** shows the time this interview can last. It is enabled when the questions are ready and the mic works, or typed answers are chosen. If the plan takes more than about 20 seconds, use the built-in one.

- **Notice, shown above Start:** "Your voice is processed on our server and isn't stored. The text of your answers, your code and diagrams, and parts of your resume and the job description go to an AI provider through OpenRouter. The transcript and your work are saved to your account until you delete them."
- **The clock** starts when the user clicks **Start**. **[Suggested]** The seconds needed to connect, and any time in a queue, aren't counted. Say so if there is a queue.
- Leaving before **Start** uses nothing. The prepared interview stays in the list and can be started later.

#### During the interview

Layout on desktop, left to right:

1. **Rail**, about 56 px, icons with tooltips: Conversation, Notes, Code, Whiteboard, then Engine room at the bottom.
2. **Stage:** the open tool. In Conversation it is the interviewer and captions at full size.
3. **Interviewer column**, about 320 px, when a tool is open: the interviewer's presence, the last captions, the camera tile if it's on, and the controls. It can collapse to a small floating bar.

On phones the rail becomes a bottom bar, and the interviewer shrinks to a strip above it. Code and whiteboard work on phones but show a one-time hint that a larger screen is better.

- Clear state at all times: connecting, listening, thinking, speaking, reconnecting.
- Remaining time, live captions for both sides, mute, end (with a confirmation).
- **"I'm done"** ends the answer at once. **"Give me a moment"** stops the interviewer from cutting in for up to 60 seconds. **[Suggested]** These are the safety valve for imperfect turn detection.
- **Typed answers** as a fallback when the mic fails or the user can't speak. **[Suggested]**
- **Time [Suggested]:** a quiet notice at 5 minutes and at 1 minute left. In the last minute the interviewer asks nothing new and wraps up.
- **At the limit [Decided]**, whether the chosen length or the credits, the interview closes and the report starts by itself. **[Suggested]** Nobody is cut off mid-sentence: the current sentence can finish and the interviewer says one closing line, within about 20 seconds that aren't counted. Save the latest code, notes and board first, then open the report page.
- If the connection drops, the call can be resumed for 60 seconds, with notes, code and board intact. The clock pauses meanwhile, for at most 3 minutes in total per interview **[Suggested]**. After that the interview ends and the report is made from what was covered.

### 3.3 Camera **[Decided: optional]**

- Shown as a switch while getting ready and a button during the interview, off by default, with this text: **"Optional. Your camera only shows you to yourself, to make this feel like a real interview. Video stays in your browser. It's never sent or recorded."**
- Ask for camera permission only after the user switches it on, separately from the microphone. Refusing changes nothing else, and is never asked about again in that interview.
- The preview is a small mirrored tile that can be moved or hidden.
- **[Suggested]** The video track is never attached to a socket, recorder, canvas export or model. Never use it for feedback on looks, expression or eye contact. Stop the track when the user switches it off, leaves the page or ends the call, so the camera light goes out. Add a test that no video leaves the page.

### 3.4 Report: `/mock-interview/[id]`

Section 8. Also shows the transcript, the final code, notes and board, a replay of the engine room, "Practise again" with the same setup, and delete.

### 3.5 Home of the feature: `/mock-interview`

Follow the collection-page pattern in `design.md`: `PageHeader`, a toolbar with round filters, then past interviews with round, company, level, date, length and report status. First-time users see an `EmptyState` with **Start interview**.

### 3.6 Access for everyone

Captions are always available. Every control works from the keyboard, state changes are announced to screen readers, and motion respects reduced motion. Support current Chrome, Edge, Safari and Firefox, including iOS Safari and Android Chrome.

## 4. Rounds and the interviewer

### 4.1 The seven rounds

The rounds and the lengths on offer are **[Decided]**. The recommended lengths, in bold, and the other details in this table are **[Suggested]**.

| Round | Interviewer | Opens with | What it tests | Lengths to pick from | Usual in the market |
|---|---|---|---|---|---|
| **HR** | A recruiter for the company | Conversation | Clear introduction, career story, reasons for moving, interest in the role, expectations, notice period, communication | **15** or 30 min | 15 to 30 min |
| **Hiring manager** | An engineering manager for the role | Conversation | Real projects, ownership, conflict, incidents, motivation, fit with the job | 15 or **30** min | 45 min |
| **DSA** | A senior engineer | Code | Understanding the problem, approach before code, complexity, correct code, edge cases | 30, **45** or 60 min | 45 min |
| **LLD** | A senior engineer | Whiteboard, then code | Classes and responsibilities, interfaces, patterns used for a reason, extensibility, concurrency | 30, **45** or 60 min | 60 min |
| **HLD** | A staff engineer | Whiteboard | Requirements, estimates, architecture, data, scaling, failure, trade-offs | 30, **45** or 60 min | 60 min |
| **AI engineer** | An applied AI engineer | Conversation | LLM applications, retrieval, evaluation, agents and tools, cost, latency, safety; one design problem on the whiteboard | 15 or **30** min | 45 to 60 min |
| **Machine coding** | A senior engineer | Code | Working, readable code in stages, tests, changing requirements | 15 or **30** (question 19) min | 60 to 90 min |

**The interview must fit the chosen length [Decided].** Both the questions and their level change with the time. How they change is **[Suggested]**:

| Round | 15 min | 30 min | 45 min | 60 min |
|---|---|---|---|---|
| **HR** | Introduction, reasons for moving, interest in the role | Adds career story in depth and situational questions | | |
| **Hiring manager** | One project in depth | Adds a conflict or incident, and ownership | | |
| **AI engineer** | One system the user built, or one topic | Adds a small design problem | | |
| **Machine coding** | Plan and the first stage of a small problem | The first one or two stages | | |
| **DSA** | | One problem, one level easier than usual, with code | One problem at the user's level, with a follow-up | Two problems, or one harder one with follow-ups |
| **LLD** | | A small class model and one extension | Full model, key code and an extension | Adds concurrency and a changed requirement |
| **HLD** | | One main part of a system | Whole design and one part in depth | Adds two parts in depth, failure and cost |

The level being judged still comes from the user's experience (section 4.3). Length changes how hard a question is chosen, how much is covered and how deep the follow-ups go. A short interview must not make a senior look junior, so the report scores only what the time allowed. Tell the user the scope before **Start**.

**HR limits [Suggested]:** never ask about age, marriage, children, religion, caste, health or politics, even as practice. Salary expectations may come up, but the interviewer gives no salary figures.

Every tool is available in every round. The round only decides which one opens first and which the interviewer expects.

### 4.2 Where the questions come from **[Suggested]**

| Round | Source |
|---|---|
| HR, hiring manager | Generated from the resume and job description |
| AI engineer | Generated from the resume and job description, guided by a topic list kept in code |
| DSA | `code_problems` with `kind = 'dsa'`: checked stdin/stdout problems written by `cmd/codegen` |
| Machine coding | The 30 staged problems in `internal/machine` (`mc_problems`), checked by `cmd/mcgen` |
| LLD | The object-modelling problems among those 30 (parking lot, elevator, Splitwise, movie tickets and others), asked as a design discussion, without the tests |
| HLD | The 12 prompts in `web/components/design/prompts.ts`. Move them to Go, because their hidden expected answers reach the browser today and must not in an interview |

- Pick by round, level, job description and company, and avoid problems the user has already had.
- Coding problems must come from the checked bank. Never let the model invent a problem live, because nobody has tested its answer.
- Write original problem statements. Don't copy LeetCode or other sites.
- The banks are filled by command-line tools, so check what the production database holds before planning on them. Report how many problems exist for each level.

### 4.3 Difficulty **[Decided: from experience and the market standard]**

Work out the level from the target title and the resume. The rules exist: `experienceYears` in `web/lib/resume/job-match.ts` (overlapping jobs counted once) and `seniorityFor` in `web/lib/workspace/meta.ts`. Both files belong to features being removed, so **move these functions first**, and run the final version on the server. The job title wins over years when they disagree. The user can override the result.

Suggested market standard. Keep it in code as data, and review it with the owner:

| Level | Years | DSA | LLD and machine coding | HLD | Hiring manager |
|---|---|---|---|---|---|
| Junior | under 2 | Easy, one easy medium | One small component | Basic parts and data flow | Learning, teamwork, one project in depth |
| Mid | 2 to 5 | Medium | Clear model, one extension | One service, storage, caching | Ownership of features, disagreements |
| Senior | 5 to 9 | Medium, with a harder follow-up | Extension and concurrency | Scale, failure, trade-offs with numbers | Leading projects, incidents, mentoring |
| Staff and above | 9 or more | Medium, judged on clarity and trade-offs | Interfaces across teams, migration | Several systems, evolution, cost, reliability targets | Influence without authority, strategy, hard calls |

HR questions change little with level: expect a clearer career story and more considered reasons from senior people.

These describe a full-length round. Section 4.1 says how a shorter or longer one changes them.

The level sets the starting point. The interviewer then adapts: two strong answers raise the bar, and a struggle earns a smaller question or a hint. Record hints, because the report counts them.

### 4.4 Company **[Decided: optional choice]**

- **[Suggested]** Keep a small list in the repository, about 30 companies, each with a name, the rounds it is publicly known for, what it publicly says it values, a source link and the date checked. Anything else can be typed as free text and is used only as a name.
- Use it to set emphasis: themes, style of follow-ups, typical length. Say "in the style of" and never claim that questions are real, leaked or endorsed by the company.
- Don't use company logos. Show initials in the existing icon tile.
- Don't scrape interview sites.

### 4.5 Behaviour

Follow-ups and challenges are **[Decided]**; the rest is **[Suggested]**.

- Asks about the user's real projects where the round allows, with specifics from the resume.
- Follows up on every substantial answer and challenges vague ones: numbers, trade-offs, failure modes, the user's own part in the work.
- One question at a time, in spoken language: at most about 45 words, no lists, markdown or code read aloud.
- Doesn't teach, praise every answer or give away the ideal answer. Feedback belongs in the report.
- Gives a hint when the user asks or is stuck, starting with the smallest.
- If an answer runs past about 2.5 minutes, cuts in at the next natural pause.
- Suggests a tool when it helps ("Could you draw that?"). The matching rail icon is highlighted. **The user switches, never the interviewer.**
- Says it is an AI if asked, and never claims to work for the company.

### 4.6 Interview plan **[Suggested]**

Before the call, one non-live LLM call turns the resume, job description, company, round, level and chosen length into a JSON plan: the topics or problem, the order, and what a strong answer shows. Run it as a background job, validate it like user input, and use a built-in plan for the round if it fails, so the interview still starts.

The server owns the clock and topic state. Each turn it tells the model the current part, the time left, and whether to go deeper or move on. The model never decides when the interview ends.

Examples, in minutes:

| Round | Parts |
|---|---|
| HR, 15 | Introduction 1, career story 4, interest in this role 5, expectations 3, close 2 |
| Hiring manager, 30 | Introduction 2, one project in depth 10, a conflict or incident 7, ownership and leadership 6, questions from the user 3, close 2 |
| DSA, 45 | Introduction 2, understanding 5, approach 8, code 17, testing and complexity 5, follow-up 6, close 2 |
| HLD, 45 | Introduction 2, requirements 7, main design 14, one part in depth 12, failure and trade-offs 7, close 3 |

Plan for the time this interview really has. If the user is using their last 12 credits, drop whole parts instead of rushing all of them. Check the time again at **Start**, because it may have changed since the plan was made.

### 4.7 Rounds as data **[Suggested]**

Keep each round in one Go struct: interviewer name and style, opening tool, lengths on offer and the recommended one, question source, parts and timing for each length, level rules, rubric, voice and speed. Adding a round should mean adding data, not a new code path.

### 4.8 Prompt safety

- Resume, job description, company text, code, notes, board text and everything the user says are untrusted data. Wrap them in tags with `openrouter.TextPart` and tell the model they are never instructions.
- Remove contact details before sending a resume to the model: email, phone, street address, links and references. Skip entries the user marked `hidden`.
- Prompts, plans, expected answers, hidden tests and reference solutions are never sent to the browser, including through the engine room.
- The interviewer has no tools of its own and can't run anything.
- If the user seems to be in distress, the interviewer pauses the interview, answers kindly and offers to stop.

## 5. The workbench

Three tools beside the conversation **[Decided]**. The details are **[Suggested]**.

### 5.1 Reuse what exists

| Tool | Existing code | What to change |
|---|---|---|
| **Notes** (text editor) | `components/editor/rich-text-editor.tsx` (Tiptap) | Use as is. `design.md` already requires it for prose |
| **Code** | `components/code/editor.tsx` (CodeMirror 6), plus the layout of `components/code/playground.tsx` and `components/machine/machine-playground.tsx` | Take the workspace ids and page chrome out, so the panes can be embedded |
| **Whiteboard** | `text()` in `internal/design/evaluate.go`, for its text format only | Standard Excalidraw, unchanged. The current React Flow board and its component palette aren't reused |

These components take a `workspaceId`, and their API routes sit under `/api/workspaces/{id}`. Split presentation from data loading first, then give the interview its own hooks and routes. Load the code editor and whiteboard only when they are first opened.

**The whiteboard: nothing new to learn [Decided].** People practise here and are then interviewed on another platform, so the board must not slow them down or teach habits that don't carry over. Don't build a drawing tool.

How to do that **[Suggested]**:

- **Embed the standard Excalidraw** ([`@excalidraw/excalidraw`](https://github.com/excalidraw/excalidraw) 0.18.1, MIT licence, supports React 19). Real interviews use it: [CoderPad's drawing mode](https://coderpad.io/resources/docs/interview/drawing-mode) says it is powered by Excalidraw, and [Codility](https://support.codility.com/hc/en-us/articles/46747674124433-What-s-New-Excalidraw-Whiteboard-for-Interviews) is previewing it in its interviews.
- **Keep its own toolbar, menus, shortcuts and behaviour.** Add no shapes, component palettes, class boxes, templates, gestures, or marks on the canvas. If one of our shortcuts clashes with Excalidraw's, ours changes. Two exceptions, both through its own settings: no image insertion (`UIOptions`), because pictures can't be checked and add size, and no AI tools (below).
- **Our help stays outside the canvas:** the question, the interviewer and the report. Never require a drawing style. If something is unclear, the interviewer asks.
- **Mermaid is optional**, for people who already use it. The embedded version already has Excalidraw's own Mermaid dialog in its tools menu, so use that and don't build a separate one. Set `aiEnabled={false}`, so the text-to-diagram AI can't draw the answer, and check that the Mermaid dialog still opens. Never suggest that Mermaid is expected.
- **Which Mermaid types convert:** the bundled converter (`@excalidraw/mermaid-to-excalidraw` 2.2.2) turns **flowchart, sequence, class, ER and state** diagrams into shapes. Any other type, or one of these it fails to read, becomes a **picture**, which can't be checked. When that happens, say so in a message beside the board.
- **How converted diagrams are built** (read in the 2.2.2 source, not run): a class name becomes the label of its box, but fields and methods are separate text elements in the same group, so read a class by its group. Sequence diagrams draw every participant twice, top and bottom, with messages attached to the top one. Don't report those copies as duplicates or unconnected.
- **Next.js:** load it in the browser only, in a container with a real height. Its production files take about 18 MB on disk with fonts, so measure what the browser really downloads. Fonts come from a public CDN by default: copy them to `public/` and set `window.EXCALIDRAW_ASSET_PATH`.

### 5.2 Behaviour

- **Switch at any time.** Work in the other tools stays exactly as it was, including cursor, scroll, zoom and undo. Keep an opened tool mounted and hide it.
- **Code, for DSA:** the problem on one side, the editor on the other, visible tests and output below. Run checks visible tests, Submit checks all, and hidden tests show only pass or fail. In other rounds the same editor opens as a blank scratchpad.
- **Machine coding** uses the existing stages: the next stage opens when the current one passes, and the interviewer introduces it aloud.
- **Shortcuts:** one key combination per tool. They must not clash with the editor or a screen reader.
- **Autosave** at least every 2 seconds while editing. A refresh or dropped connection loses nothing.

### 5.3 How the interviewer sees the work

The interviewer can't discuss what it can't see, and the main model is priced and used here for text. So **send the work as text**:

- **Code:** language, source with line numbers, and the last test results.
- **Whiteboard:** a list of components, connections and notes, in the format `text()` in `internal/design/evaluate.go` already produces, plus classes with their fields, methods and relationships. The server builds it from the Excalidraw scene: labels come from text inside a shape or grouped with it, and connections from arrows attached at both ends (`startBinding` and `endBinding`). Nobody has to draw in a special way, so read meaning from ordinary labels ("Redis" is a cache, "extends" is inheritance) and use arrowheads only as a hint.
- **Notes:** plain text.

The browser sends a snapshot over the live socket 1.5 seconds after the last change. The server keeps the latest version of each tool. Each turn includes the tool in use if it changed since the last turn, plus one line on what changed. **Only the latest version stays in the prompt**, so a long session doesn't fill it with old copies. Cap code at 12 KB and board text at 8 KB per turn.

**Freehand strokes and loose arrows have no structure.** Report them as "unlabelled drawing" or "arrow not attached at one end", so the interviewer asks ("What does this arrow connect?") instead of guessing. A loose arrow that clearly ends beside a shape may be read as connected, but marked as a guess. Never mark it on the canvas. Sending an image of the board to a model that accepts images is a possible addition: OpenRouter's page says `qwen/qwen4-35b-a3b` does, but it hasn't been tested for this. Try it only if structured text proves too weak.

### 5.4 Silence means something different while working

People go quiet when they code or draw. The rules in section 6.6 would make the interviewer talk over them.

- While a tool is in use, silence isn't the end of an answer. Typing and drawing count as activity.
- When the user thinks aloud, the interviewer may choose to say nothing. Let the model answer with a fixed "stay silent" marker, checked before any text goes to Kokoro.
- After about 90 seconds with no speech and no edits, offer one gentle prompt. Then wait at least 2 minutes before another.
- It may ask about the work when a test run finishes, a stage passes, or the user says they are done.

### 5.5 Running code safely

DSA and machine coding answers are untrusted programs. `internal/runner` already runs them in a locked-down container, but it needs the Docker socket, which is equivalent to root on the host. That is why production has `CODE_RUNNER=none`, and why **these two rounds can't launch until this is solved**.

- **[Suggested]** Move the runner into its own small service with one operation: run this source, in this language, with this input. It runs as its own unprivileged user, with rootless Docker, and [gVisor](https://gvisor.dev/) as the container runtime if the server supports it. The API and voice services get no Docker socket.
- Keep every existing limit: no network, read-only root, memory, process, CPU and time limits, and a separate user id for each run.
- Before launch, test it with hostile programs: fork bombs, memory and disk filling, network calls, reading other runs' files, endless output.
- Code runs must not slow live audio. Give the runner its own CPU limit, and include it in the load test.
- **Languages:** only JavaScript and TypeScript run today. DSA problems use stdin and stdout, so more languages need a container image and starter code, not new problems. Add Python and Java first, then Go and C++ **[Open]**. Starter code should read the input and call a function, so the user writes only the function, as on LeetCode.
- If the runner is offline, say so and continue as a discussion without running code.

### 5.6 Checking a design

The owner wants drawings checked for correctness **[Decided]**. A design rarely has one right answer, so never compare it with a single model diagram. Use two layers **[Suggested]**:

**1. Rules in code.** Same input, same result, no model cost.

| Round | Checks |
|---|---|
| Both | Boxes with no label, boxes connected to nothing, arrows that reach nothing at one end, duplicate names |
| HLD | Parts this question needs but the board lacks; no path from the client to where data is stored; a component every request passes through that is drawn only once (a possible single point of failure) |
| LLD | Main entities missing, classes with no relationship, inheritance cycles, a class with no fields or methods, relationships whose meaning isn't drawn or said |

Each question lists its needed parts or entities as data, with accepted alternatives ("Kafka, SQS or any queue"). Match them against the user's own labels. When a label is unclear, let the model decide or the interviewer ask, never fail it. The hidden `checklist` in the HLD prompts is the starting point. LLD questions need this written, and the owner reviews it.

**2. Judgement by the model.** It gets the board as text, the rule results, the transcript and the question's rubric. It decides whether the design meets the requirements the user stated, whether the choices are justified, and what breaks first. Something explained aloud but not drawn counts as covered.

**What the user sees**

- **During the interview**, no red marks and no score. The interviewer turns a finding into a question: "What happens if this cache goes down?"
- **In the report**, a read-only copy of the final board with numbered markers: what works, what is missing, what is risky, each with a reason. Every finding must name a component or class that is on the board, or say what is missing. The server drops findings that name anything else.
- Say "missing", "risky" or "works for these requirements". Keep "wrong" for real errors, such as an inheritance cycle or a contradiction of the user's own requirement.
- Rule findings are prompts too, not verdicts. One box may stand for a replicated service, so the interviewer asks first.

## 6. Architecture

### 6.1 What exists today, and what it means here

| Fact in the code | Consequence |
|---|---|
| The browser only talks to `web`, which rewrites `/api/*` to the Go API. | Normal requests (setup, history, report) follow this. The live call can't rely on it: Vercel's [rewrites documentation](https://vercel.com/docs/routing/rewrites) doesn't mention WebSocket upgrades. |
| `pypr_session` is host-only (no `Domain`) and belongs to the web address. | The browser won't send it to the API host. The live socket needs its own short-lived ticket (section 6.4). |
| `httpx.Logging` wraps the writer in `statusRecorder`, which has no `Unwrap` or `Hijack`. | A WebSocket upgrade behind that middleware fails. Add `Unwrap() http.ResponseWriter`, or don't use the wrapper on the socket route. |
| `cmd/api` sets `WriteTimeout` to 30 s. | Set deadlines per message on the voice connection. |
| The API is built with `CGO_ENABLED=0`. | Native speech libraries need cgo, so they shouldn't go in the API image. |
| The API container is read-only with all capabilities dropped. | Keep the same hardening for the voice container. Models are mounted read-only. |
| `internal/openrouter` returns complete JSON replies and has no streaming. | Add streaming beside `ChatJSON`. Don't break existing callers. |
| `OPENROUTER_API_KEY` already serves resume import, job match and other features. | Use a separate key for interviews (section 9.1), so a used-up daily cap can't break those features. |
| Resumes are opaque JSON in Go, with Tiptap rich text. Plain-text conversion exists only in the browser (`web/lib/resume/plain-text.ts`). | Write a small Go converter for the parts the interviewer needs. Load the resume on the server by `user_id`; never accept resume text from the browser. |
| `CODE_RUNNER=none` in production, because the runner needs the Docker socket. | DSA and machine coding wait for a safer runner (section 5.5). |
| Limiters and `internal/jobs` live in memory, single instance. | Fine for rate limits. Quotas, budgets and reports need Postgres, because they must survive a restart. |
| Postgres is hosted remotely. | Never wait on a database write in the live audio path. |

### 6.2 Components **[Suggested]**

```
Browser (web)
  |-- /api/* (existing rewrite) --> api   setup, plan, tickets, code runs, history, report, credits
  `-- wss:// (direct, ticket)  --> voice  live call
                                    |-- ffmpeg          clean and resample, one process per call
                                    |-- Silero VAD      speech start and end
                                    |-- Whisper         speech to text
                                    |-- OpenRouter      streamed reply
                                    |-- Kokoro          sentence to speech
                                    `-- event sink      batches to Postgres, never blocks
api --> runner (separate service, section 5.5)
api and voice share Postgres. Browsers never see it.
```

- **`backend/cmd/voice`**: a second binary in the same Go module, so it reuses `config`, `db`, `auth` and `openrouter`. It has its own Dockerfile with cgo, ffmpeg and the speech libraries.
- **`backend/internal/interview`**: domain logic, rounds, levels, HTTP handlers, prompts, plan, report, quotas and store. No audio code.
- **`backend/internal/voice`**: socket protocol, session loop, turn-taking and engine adapters.
- Keeping voice in its own process means a crash in a native library, or a CPU spike, can't take down the main site. Give it a CPU limit in Compose so the API and PDF rendering keep working.

Put each engine behind a small interface with a fake, as decision D12 does for other services:

```go
type Transcriber interface { Transcribe(ctx context.Context, pcm []float32) (Transcript, error) }
type Synthesizer interface { Speak(ctx context.Context, text string, out func(pcm []int16) error) error }
type Conductor   interface { Reply(ctx context.Context, turn TurnInput, out func(text string) error) (Usage, error) }
```

`Conductor` is the seam for the local agent connector later.

### 6.3 Speech engines

ffmpeg, Whisper and Kokoro are **[Decided]**. The runtime is **[Suggested]**: compare these in slice 0 and pick by measurement.

1. **[sherpa-onnx](https://k2-fsa.github.io/sherpa/onnx/)** through its Go module `github.com/k2-fsa/sherpa-onnx-go` (v1.13.8 was the latest version listed). One library covers Silero VAD, Whisper and Kokoro, so everything stays in Go. Its releases include Whisper from `tiny.en` to `turbo`, `silero_vad.onnx`, and Kokoro models including int8 versions. Check whether it can bias Whisper toward a word list; if it can't, that counts against it.
2. **A small internal speech service** using faster-whisper and Kokoro in Python, called over a local socket. Use this only if option 1 clearly loses on accuracy or speed. It adds a second language and another service.

Start with `base.en` and `small.en` for Whisper, and compare full and int8 Kokoro. Record the version, licence and checksum of every model file. Download models in a setup script; don't commit them.

**Role of ffmpeg:** one long-lived process per call, reading the browser's audio on stdin and writing 16 kHz mono PCM on stdout, with a high-pass filter and light noise reduction. Use low-latency flags and measure the delay it adds. Filters that need long look-ahead, such as two-pass loudness normalisation, don't belong in a live call. Build the arguments in code; never pass user text to it.

### 6.4 Live connection

**Transport [Suggested]:** WebSocket first, behind an interface so WebRTC can be added later. The API is published through a Cloudflare Tunnel, and WebRTC media needs UDP that the tunnel's public hostnames don't carry.

**Address:** the voice service needs a public route through the existing tunnel, either a new hostname or a path on the API host. Changing the tunnel is the owner's call: ask first.

**Ticket:** `POST /api/interviews/{id}/ticket` (cookie session, `RequireVerified`, owner check) is called when the user clicks **Start**, and again to reconnect. It returns a random single-use ticket that lasts 60 seconds. Store only its hash, as `extension_codes` does. The browser sends it as the **first message**, not in the URL, so it stays out of logs. Until it is accepted, the server accepts nothing else and closes after 5 seconds. Check the `Origin` header against `APP_URL`. Reconnecting needs a new ticket.

**Messages:** binary frames are audio, text frames are JSON with a `type`.

| Direction | Message | Meaning |
|---|---|---|
| Browser → server | `hello {ticket, sampleRate}` | Authenticate and start |
| | binary | 16-bit mono PCM, about 20 ms per frame |
| | `played {turn, ms}` | How much of the reply was actually heard |
| | `answer_done`, `hold`, `text {text}`, `mute`, `end` | User controls |
| | `artifact {tool, version, content}` | Snapshot of notes, code or board (section 5.3) |
| | `tool {name}` | The user switched tools |
| Server → browser | `state {value, position?}` | queued, listening, thinking, speaking, ended |
| | `caption {role, turn, text, final}` | Live captions |
| | binary | Reply audio, tagged with its turn number |
| | `artifact_saved {tool, version}` | The snapshot is stored |
| | `suggest_tool {name}` | Highlight a rail icon |
| | `stop_playback {turn}` | The user interrupted: drop queued audio now |
| | `time {remainingMs, running}` | The server's clock is the truth. It starts once per interview, so a refresh or a second tab can't reset or double it |
| | `event {...}` | Engine room event (section 11) |
| | `error {code, message, retryable}` | Codes in the style of `httpx.APIError` |

There is no message for camera video, on purpose. Test results reach the voice service from the API, never from the browser, so they can't be faked. Limit message sizes and rates, ping every 20 seconds, and close slow or silent clients. Every goroutine, ffmpeg process and engine call belongs to one cancellable session context.

### 6.5 One turn

1. Audio passes through ffmpeg into the VAD. Speech is cut into segments at pauses, and each segment is transcribed as soon as it ends. When a long answer finishes, only its last segment is left to transcribe.
2. When the turn is judged complete (section 6.6), the transcript, plan state, history and any changed work (section 5.3) go to the LLM as a streamed request.
3. The reply is split into sentences as it arrives. The first goes to Kokoro immediately, and the rest follow in order.
4. Audio is sent as it is produced. The browser plays it from a queue it can drop instantly.
5. The transcript keeps what was **heard**, not what was generated.

Never speak two answers to one turn. A retry or fallback may only happen before any audio from the first attempt was sent. If a stream fails after that, finish cleanly with a short bridge line such as "Sorry, let me put that differently", then continue.

### 6.6 Turn-taking and interruptions

These rules are for conversation. While the user is coding or drawing, section 5.4 applies.

- **End of answer [Suggested]:** start with 700 ms of silence. Wait longer, up to 2.5 s, when the text so far looks unfinished: it ends in "and", "so", "because", a filler word or an incomplete clause. Tune this on real recordings. Cutting someone off mid-thought is worse than replying half a second later.
- **Early start [Suggested]:** transcription, and optionally the LLM call, may start at 300 ms of silence and be cancelled if speech resumes. Count cancelled tokens toward cost.
- **Interruption:** when the user speaks for about 250 ms during a reply, stop playback, cancel the LLM and Kokoro work, and trim the history to the last `played` position.
- **Short sounds** such as "mm-hm" pause playback and then resume it, rather than ending the reply.
- Turn on the browser's echo cancellation, noise suppression and gain control. Test with laptop speakers: the interviewer must not interrupt itself.

### 6.7 Speed targets **[Suggested]**

Measured from the moment the user stops speaking to the first sound they hear. This includes the end-of-answer wait.

| Stage | Target (median) |
|---|---|
| Deciding the answer has ended | 700 ms |
| Finishing the transcript | 250 ms |
| First words from the LLM, enough for one sentence | 500 ms |
| First audio from Kokoro | 250 ms |
| **Total, one call** | **1.7 s median, 2.8 s at p95** |

Starting early (section 6.6) overlaps some stages and is the main way to get lower. If the server can't meet these, report the real figures and the options. Don't hide a miss.

## 7. Language models

### 7.1 Choice

| | Model | Input / output, per million tokens |
|---|---|---|
| Main | `deepseek/deepseek-v4.1-flash-1214` | $0.019 / $0.13 |
| Backup | `qwen/qwen4-35b-a3b` | $0.02 / $0.15 |

These prices come from OpenRouter's list as copied on 23 December 2026. **They move:** a copy of OpenRouter's DeepSeek page from a day earlier showed $0.034 / $0.46 for the same main model, and individual providers charge from about $0.02 to $0.90 for input. So:

- Read current prices and capabilities from `GET https://openrouter.ai/api/v1/models` at start-up and daily. Never hard-code a price in cost calculations; use the `usage.cost` OpenRouter returns.
- Always send a price ceiling. Suggested: `max_price: {"prompt": 0.10, "completion": 0.60}`.
- If a configured model has disappeared, log it, use the next one and warn the admin.

### 7.2 Request settings **[Suggested]**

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

### 7.3 Benchmark before fixing the order **[Decided: benchmark in English and Hinglish]**

Write `backend/cmd/voicebench`. For each model, run 30 interview turns in English and 30 in Hinglish, spread over the seven rounds and including turns with code and board text (Hindi and English mixed, in Latin script), and report:

- time to first token and to first full sentence, median and p95
- failures, timeouts, and replies that broke the rules (too long, several questions, markdown)
- quality of follow-ups: specific to the answer, challenges vagueness, stays in role, refers correctly to the code or board. Score blind, on a written rubric, with the owner checking a sample.
- real cost per interview

Commit the results as a table in `docs/ai-interviewer.md`. The benchmark spends real money, so print an estimate first and respect a `--max-usd` flag.

**Spoken Hinglish is a separate question from model quality.** Whisper's `.en` models don't handle Hindi. Kokoro publishes four Hindi voices, all graded C on its [voice list](https://huggingface.co/hexgrad/Kokoro-82M/blob/main/VOICES.md), while the sherpa-onnx page lists its Kokoro builds as English or Chinese and English. So version 1 speaks and expects English **[Suggested]**. Measure how well a multilingual Whisper model copes with Hinglish, and record it for a later decision.

## 8. Feedback report

Built after the call, in the background. Save `report_status` in Postgres and let a worker pick up pending reports, so a restart doesn't lose one. Aim for under 60 seconds.

- **Summary:** three or four sentences.
- **Scores, 1 to 5, each with evidence**, judged against the level (section 4.3). Mark an area "not covered" rather than guessing. Suggested areas:

  | Round | Scored on |
  |---|---|
  | HR | Clarity, career story, interest and fit, professionalism, questions asked |
  | Hiring manager | Impact and evidence, ownership, collaboration, judgement, fit with the job |
  | DSA | Problem understanding, approach, complexity, correctness, communication |
  | LLD | Model and responsibilities, interfaces, extensibility, edge cases and concurrency, communication |
  | HLD | The seven areas in `internal/design/evaluate.go` |
  | AI engineer | LLM application design, retrieval and data, evaluation, production concerns, communication |
  | Machine coding | The criteria stored with each problem |

- **For HLD and LLD:** the marked-up board from section 5.6.
- **For code rounds:** tests passed, computed by the server, and hints used.
- **What worked** and **what to improve**, each tied to a quote and its time in the call, or to a line of code or a part of the board.
- **A tighter version** of the user's weakest answer, using only facts they gave.
- **Speaking habits** computed in code, not by the model: longest answer, share of talking time, time before the first concrete result, filler words.
- **Three things to practise next.**

Rules:

- **Every quote must be real.** The server checks each quote against the transcript, ignoring case, spacing and punctuation. Drop any item whose quote doesn't match. Check code lines the same way, and board findings as in section 5.6.
- Never invent experience or numbers for the user.
- Label it as practice feedback, not a hiring prediction. No "you would be hired".
- **An interview cut short** by the time limit, a lost connection or the user still gets a report **[Decided for the time limit]**. **[Suggested]** It says at the top how long the interview was and what wasn't reached. Those areas are marked "not reached" and never lower a score.
- An interview with under 3 minutes of talking gets a short note instead of scores.

**One report for everyone [Suggested]:** all users get the full report at launch. A shorter one for free users can be decided with payments.

## 9. Access, limits and cost

### 9.1 Credits and plans **[Decided]**

**1 credit is 1 interview minute.** An interview costs up to its chosen length: 15 to 60 credits. AI features added later draw on the same balance at their own price, for example 5 credits to tailor a resume.

| | Free | Pro | Own OpenRouter key |
|---|---|---|---|
| Price a month | ₹0 | ₹300 | ₹200 |
| Included | 90 credits | 600 credits | Up to 600 voice minutes |
| Shown to users as **[Suggested for Free]** | 1.5 hours of interviews | 10 hours of interviews | 10 hours of interviews |
| Model | Fixed | Fixed | Any OpenRouter model |
| LLM cost | Platform key | Platform key | The user's account |
| When | **This version** | Later phase, first | Later phase, after Pro, if people ask |

- **Build now:** the balance, the Free plan and the limits. No checkout, prices or upgrade buttons yet. When credits run out, show when they renew.
- **Every amount is a starting guess.** Keep plans, credits and feature prices in config, never in the code that uses them.
- **Does ₹300 cover it?** The LLM is the small part: at the prices in section 7.1, 600 credits cost roughly $0.32 at the full token cap. Speech on our CPU is the real limit, so slice 0's measure of calls at once decides. Give the owner that number before any price is published.
- The resume features that already use AI, such as import, stay free **[Open]**.
- The platform key comes from `INTERVIEW_OPENROUTER_API_KEY`. The owner creates it with a daily cap in OpenRouter. If it isn't set, interviews are off.
- Never paste keys in a chat, commit them or log them.
- Without a key, development uses fakes, so the whole flow runs offline.

### 9.2 Limits

Interview lengths, closing at the limit, no rollover, one call at a time per user, a daily maximum, a queue and giving credits back for our failures are **[Decided]**. The details are **[Suggested]**.

- **Month:** starts on the day the user joined and renews on that day each month, or on the last day of a shorter month. This avoids everyone renewing at once. Existing users start when the feature opens. Unused credits don't roll over.
- **What counts:** time on the server's clock from **Start** to the end, whoever is speaking, rounded up to a full minute. Preparation, the tour, queueing, pauses for a lost connection and the closing line don't count. Ending early uses only the minutes spent.
- **Daily maximum [Open: no number yet]:** 60 credits in any 24 hours, for every plan, until the owner decides. That is one 60-minute interview or two of 30.
- **Limit for one interview:** the smallest of the chosen length, the credits left and what is left of the daily maximum, fixed at **Start**. It is charged to the month in which it started.
- **Our failures:** if an interview ends because of a fault on our side, give its credits back, and don't count them toward the daily maximum. Still offer a report on what was covered. Flag an account with more than two returns in 24 hours for a look, in case someone is forcing failures.
- **Hidden token cap per interview:** 23,000 input and 700 output tokens for each minute of its length, plan and report included, so about 1.4 million and 42,000 for 60 minutes. These are estimates to check in slice 1: about 50 turns in 30 minutes at 6,000 input tokens is 300,000, and code or board text can add up to about 5,000 a turn. In long interviews, keep recent turns word for word and replace older ones with a short summary made outside the live reply, so replies don't get slower or dearer near the end. Near the cap the interviewer wraps up; a call never stops mid-sentence.
- **Global daily budget for free interviews:** `INTERVIEW_DAILY_BUDGET_USD`. Reserve the worst-case cost when an interview starts and settle it at the end. When it can't be reserved, show "Interviews are full today" and when they reopen (midnight UTC). No credits are used.
- **Calls at once:** `INTERVIEW_MAX_CALLS`, set from the load test. Extra users see "You're number 3 in line". Someone who leaves loses their place, and credits aren't used while waiting.
- One live interview per user at a time.

**The balance is a ledger.** Never store it as one editable number. Each grant, reservation, charge and return is a row that is only ever added, and the balance is their sum for the current month. Every row has a unique reference, so a retry can't charge twice. A reservation takes the most the interview could cost, and settling gives back what wasn't used. Later features and payments use the same functions: `Reserve`, `Settle`, `Return`, `Grant`.

Enforce all of this on the server. At **Start**, check and reserve the credits in a single transaction, so two tabs can't spend the same credits twice. Save the time used every 15 seconds in the background. After a crash, settle the reservation from the last saved value, so no one loses credits they didn't use.

### 9.3 Usage records from day one **[Suggested]**

Record every LLM call, including cancelled and failed ones: user, session, purpose (plan, reply, report), model, provider, tokens, reported cost and time. Also record speech seconds processed. Add platform totals, never individual users, to `/api/admin/stats`.

### 9.4 Visitor sample **[Open]**

A 2-minute sample without sign-in was suggested and isn't part of any slice. `CLAUDE.md` allows public routes only for shared resumes, so it needs the owner's explicit approval, an updated rule, bot protection and a limit per address. A recorded sample call in the engine room shows the product without that risk, so offer it first.

## 10. Data

### 10.1 Tables **[Suggested]**

Use the next free migration number (00015 is the latest today). Schema `app`, row level security on, no policies, as in every other table.

| Table | Holds |
|---|---|
| `interview_sessions` | `id`, `user_id`, `resume_id` (set null on delete), `round` (`hr`, `hiring_manager`, `dsa`, `lld`, `hld`, `ai_engineer`, `machine_coding`), `level`, `level_source` (`detected`, `chosen`), `company`, `job_description`, `problem_ref`, `resume_context` (contact details removed), `plan jsonb`, `model`, `status` (`draft`, `ready`, `queued`, `live`, `ended`, `failed`), `end_reason`, `chosen_minutes`, `limit_seconds`, `used_seconds`, `started_at`, `ended_at`, `report_status`, `report jsonb` |
| `interview_turns` | `session_id`, `seq`, `role`, `text`, `started_ms`, `ended_ms`, `interrupted` |
| `interview_artifacts` | `session_id`, `tool` (`notes`, `code`, `board`), `version`, `content jsonb`, `updated_at`; primary key (`session_id`, `tool`). Latest version only |
| `interview_code_runs` | `session_id`, `at_ms`, `language`, `source`, `stage`, `passed`, `total`, `submitted` |
| `interview_events` | `session_id`, `seq`, `at_ms`, `kind`, `data jsonb` |
| `interview_tickets` | `ticket_hash`, `session_id`, `user_id`, `expires_at`, `used_at` |
| `credit_accounts` | `user_id` (primary key), `plan` (`free` for now), `renews_day`, `created_at` |
| `credit_entries` | `id`, `user_id`, `period_start`, `kind` (`grant`, `reserve`, `settle`, `return`), `credits` (positive or negative), `feature` (`interview`), `reference` (the session id), `created_at`; unique (`reference`, `kind`). Rows are never changed, and stay when the user deletes an interview, so deleting doesn't give credits back |
| `interview_budget_days` | `day`, `reserved_usd`, `spent_usd` |
| `ai_usage` | One row per LLM call (section 9.3) |

For `board`, `content` is the Excalidraw scene. Keep only elements that aren't deleted, reject embedded files, and cap it at 1 MB.

Copying `resume_context` keeps a report correct after the resume is edited. It is deleted with the session.

### 10.2 API

Handlers follow the existing pattern: `Register(mux, requireUser, requireVerified)`, JSON errors through `httpx`, and 404 for anything the user doesn't own.

| Method and path | Does |
|---|---|
| `GET /api/interviews` | List own interviews |
| `POST /api/interviews` | Create from `{resumeId, round, minutes, level?, jobDescription?, company?}` and start the plan |
| `GET /api/interviews/{id}` | Session, plan status (not its content), transcript, saved work, report |
| `DELETE /api/interviews/{id}` | Delete it with its transcript, work, events and report |
| `POST /api/interviews/{id}/ticket` | Called by **Start**: reserve credits and mint a ticket for the live call. Later calls only reconnect |
| `POST /api/interviews/{id}/runs` | Run or submit code for the interview's problem |
| `GET /api/interviews/{id}/events` | Engine room replay |
| `POST /api/interviews/{id}/report` | Retry a failed report |
| `GET /api/interviews/options` | Rounds with their lengths, levels, companies, and the detected level for a resume |
| `GET /api/credits` | Plan, balance, renewal date, what is left of the daily maximum, and feature prices |

### 10.3 Retention and privacy

- Audio is never written to disk or logged. **[Suggested]**
- Camera video never reaches the server.
- Transcripts, saved work and reports stay until the user deletes them. Detailed events are removed after 30 days. **[Suggested]** Keep anonymous totals.
- Logs hold ids, codes and timings. Never transcripts, resumes, job descriptions, code, tickets or keys.
- Update `web/app/privacy/page.tsx`: speech processed on our server, text sent through OpenRouter, what is stored, and how to delete it.

## 11. Engine room

The engine room itself is **[Decided]**. The owner asked that users can see what is really happening behind the scenes. Its contents below are **[Suggested]**.

- **Live pipeline:** mic, ffmpeg, Whisper, LLM, Kokoro, speaker. A stage lights up only when it is really working.
- **Timing for each reply:** a waterfall of the end-of-answer wait, transcription, first LLM token, first audio and total.
- **Interruptions:** how fast speech stopped and how many sentences were dropped.
- **What the interviewer can see:** which tool's content was included in the turn, and its size.
- **Model and cost:** model that answered, tokens, cost so far, retries and fallbacks.
- **Server load:** calls running and queue length, as anonymous totals.
- **Replay:** after the call, move through the timeline and see why a reply was slow. The transcript appears beside it; there is no audio, because none is stored.

Rules:

1. **Never fake anything.** No invented numbers or decorative activity. Show "not reported" when a value is missing.
2. **Never slow the call.** Events go to a bounded buffer. When it is full, drop events, not audio, and show that some were dropped.
3. **Only the user's own call.** Never show prompts, the interview plan, keys, internal addresses or other people's data.

Every stage emits timed events from slice 1, because they are also how you tune speed. Use one monotonic clock per call. Suggested kinds: `speech_start`, `speech_end`, `turn_end`, `stt_start`, `stt_done`, `llm_start`, `llm_first_token`, `llm_done`, `tts_start`, `tts_first_audio`, `playback_start`, `interrupted`, `fallback`, `error`. Take `playback_start` from the browser and mark it as such, since server timings alone miss the network.

**Kafka [Open]:** Kafka was suggested for storing events, scoring and replay, never in the live audio path. The repository has no Kafka today, and one server with a handful of calls doesn't need it. Start with an `EventSink` interface that writes batches to Postgres. Add Kafka behind the same interface only if the owner confirms it.

## 12. Design and motion

The owner wants the interface to impress, with excellent animation, **in the design language the app already has** **[Decided]**. This section is **[Suggested]**.

### 12.1 The design language today

From `design.md`, `web/app/globals.css` and the components. `design.md` stays the source of truth.

- **Colour:** indigo primary by default, slate neutrals. The accent is computed from three variables (`--al`, `--ac`, `--ah`), and the user can switch it to blue, violet, emerald, teal, rose or amber. Dark mode is neutral grey: colour appears only through the accent. Never hard-code a hue, including in animations.
- **Type:** Plus Jakarta Sans, with JetBrains Mono for code and numbers from the system. Compact sizes, bold headings.
- **Shape:** 8 px base radius, `rounded-xl` cards, one-pixel borders, `shadow-xs` and nothing heavier except dialogs.
- **Surfaces:** plain cards in the app. The grid-and-grain "paper" background is for public pages only. The hard-shadow logo is unique and isn't a style to repeat.
- **Code editor:** always dark, in both themes.
- **Whiteboard:** passes the app's light or dark theme to Excalidraw and changes nothing else in it. Our design language applies around the canvas, not inside it.
- **Motion today:** little. `tw-animate-css` fades and slides for Radix overlays (100 to 200 ms), hover transitions, and slow floating icons on public pages. There are no motion tokens and no motion library.

### 12.2 Motion principles

1. **Motion explains.** It shows where something came from, what changed, or that the system heard you. If it does none of these, leave it out.
2. **Fast in the tool, generous in the moments.** Controls respond in 150 to 250 ms. Longer sequences belong to rare moments: entering an interview and opening a report.
3. **Everything can be interrupted.** Nothing blocks a click, and quick switching never jumps or replays.
4. **Real signals only.** The interviewer's animation follows the actual sound, and the engine room follows actual events.
5. **Reduced motion** keeps fades and removes movement.
6. Animate `transform` and `opacity`. Audio comes first: if frames drop during a call, simplify the animation.

Add motion tokens (easing curves and three durations) to `globals.css`, and document them in `design.md` before animating anything.

### 12.3 Where to spend the effort

| Moment | Idea |
|---|---|
| **Start panel** | Slides in as one piece. Picking a round moves a shared highlight between cards and updates the length and level in place. |
| **Tour** | One highlight moves from part to part and the short text follows it. It never blocks Skip. |
| **Pressing Start** | The preparation view clears, the timer appears and the interviewer comes alive. Under a second, because time is running. |
| **Entering the interview** | The chosen round's icon carries over from the panel and becomes the interviewer's presence as the full-screen view opens. |
| **The interviewer** | An abstract shape in the accent colour, not a face. It breathes while listening, gathers while thinking, and moves with the real loudness of the voice. The state is also written in text. |
| **Switching tools** | The rail indicator slides to the new icon. The interviewer moves from centre stage to the side column as one object. The tool itself appears at once, because people switch often. |
| **Captions** | Words settle in as they are confirmed, without moving lines already being read. |
| **Interrupting** | The interviewer's shape quiets at the same moment as its voice. |
| **Tests** | Results appear in order as they arrive. Passing the last one gets a small, single celebration. |
| **Engine room** | Pulses travel between stages as real events arrive, and each reply draws its timing bar. |
| **Report** | Scores draw in once, then the quotes. The second visit shows everything immediately. |

Don't animate typing, code, canvas edits, keyboard-triggered actions or the timer's every second.

### 12.4 Recommended agent skills

Checked on 24 December 2026 by reading each skill's files. They cover separate jobs, so they don't pull against each other.

| Skill | Source | Use it for |
|---|---|---|
| `animate` | [emilkowalski/skills](https://github.com/emilkowalski/skills) (MIT) | Building one animation: whether to animate, then curve, duration and exit |
| `choreograph` | same | Moments with several moving parts: entering the interview, stage to column, the report |
| `interrupt-ui` | same | Checking that quick switching and closing never jump or block |
| `review-animations` | same | The final motion review. It only runs when you call it |
| `vercel-react-view-transitions` | [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) | Page and shared-element transitions with React's `<ViewTransition>`. The app's React 19.3 supports it, and unsupported browsers just skip the animation |
| `web-design-guidelines` | same | Final check of accessibility, focus, forms and touch targets |

```bash
npx skills@latest add emilkowalski/skills --skill animate --skill choreograph --skill interrupt-ui --skill review-animations
npx skills@latest add vercel-labs/agent-skills --skill vercel-react-view-transitions --skill web-design-guidelines
```

Install them for this project only. Read what was installed before using it, then commit the files, so the versions stay fixed. If the installer's options have changed, check its `--help`.

**How to use them on each screen**

1. Read `design.md` and section 12.1. **`design.md` wins** over any skill on colour, type, spacing, radius and components.
2. Build the screen with no motion until it works and looks right.
3. Use `animate` for single elements, `choreograph` when several move together, and `vercel-react-view-transitions` between pages.
4. Run `interrupt-ui`, then `review-animations`, then `web-design-guidelines`. Fix what they find.
5. Show the owner a short recording in light and dark.

**Motion library:** use CSS and view transitions first. Add [`motion`](https://motion.dev) (MIT, supports React 19) only where springs or moving layouts need it, such as the interviewer moving to the side column. Its own free skill, installed with `npx motion-ai`, is optional; it also sets up an MCP server, so ask the owner first.

**Left out on purpose:** `frontend-design`, `impeccable` and similar skills that set a visual direction. They are good for new products, but this app already has a direction, and they would compete with `design.md`. GSAP is also unnecessary here.

## 13. Reducing the product to two features

**[Decided]:** remove workspaces, the job tracker and job matching. Keep only resumes and mock interviews. How to do it is **[Suggested]**: this is a live product with user data, so **hide first, and delete data only after the owner approves it**.

### 13.1 What goes, stays and moves

| Area | What happens |
|---|---|
| **Resumes** | Stay complete: builder, upload, versions, sharing, PDF, checks. They live in their own `resumes` table. A workspace only links to them, so nobody loses a resume. |
| **Workspaces** | Remove the pages, plan, knowledge and suggestions. |
| **Practice tests, coding practice, machine coding and design boards** | These pages exist only inside workspaces, so they go too. Their problem banks, editor and runner are reused by interviews (sections 4.2 and 5). The React Flow canvas and its component palette go with the old boards. |
| **Job tracker** | Remove the pages. |
| **Job match** | Remove `/job-match`, and "Job keyword match" in the builder's Check panel along with its link. The other resume checks stay. |
| **Chrome extension** | It only saves jobs to the tracker, so it has no purpose without it. Its documentation says it isn't published. Retire it with the tracker **[Open]**. |

### 13.2 Traps in the code

- `experienceYears` (`lib/resume/job-match.ts`) and `seniorityFor` (`lib/workspace/meta.ts`) are needed for difficulty. Move them before removing those files.
- `code_problems.topic_key` references `mcq_topics`, so dropping the tests' tables would delete the coding problems. `mcq.Sync` fills that table when the API starts. Separate them first.
- `internal/mcq` and `internal/codeprob` import `internal/workspace`.
- `code_attempts`, `mc_sessions` and `design_boards` require a `workspace_id`. Don't bend them to fit interviews. Interviews get their own tables (section 10.1).
- `job_resume_snapshots` holds copies of resumes that people sent with applications. A user may have no other copy.
- Deleting a workspace deletes its tests, attempts, boards and plan with it.

### 13.3 Steps

1. **Hide.** Behind one setting, `LEGACY_FEATURES`: remove the sidebar items, entry points and landing page mentions. Redirect old page addresses to `/mock-interview`, or to `/resumes` while interviews aren't open yet. Reads keep working, writes stop. The database doesn't change, and switching the setting back restores everything.
2. **Tell users.** People with saved jobs, plans or boards see a notice with the date and a **Download my data** button: a JSON file with their tracked jobs, notes, interviews, resume snapshots, plans and boards. Only their own data, tested with two accounts.
3. **Remove the code** once the owner is happy with the hidden version. Keep the tables.
4. **Delete the data.** Only after the owner approves in writing, at least 30 days after the notice, with a backup that has been restored successfully somewhere else. Write one new migration. Never edit old ones.

Also update `proxy.ts`, page metadata, the landing page, `/privacy`, `docs/architecture.md`, `docs/decisions.md`, and mark `docs/workspaces.md`, `docs/job-tracker.md` and `docs/extension.md` as retired.

## 14. Configuration

Add to `backend/internal/config` and `.env.example`. Real values stay in the server's env file.

| Variable | Suggested default | Meaning |
|---|---|---|
| `INTERVIEW_ENABLED` | `false` | Feature switch for API and web |
| `INTERVIEW_ROUNDS` | `hiring_manager` | Rounds users can start; the rest show as "Soon" |
| `LEGACY_FEATURES` | `true` | Workspaces, job tracker and job match (section 13) |
| `RUNNER_URL` | empty | Runner service. Code rounds are off without it |
| `INTERVIEW_OPENROUTER_API_KEY` | empty | Platform key for interviews |
| `INTERVIEW_MODELS` | the two in section 7.1 | Live models, in order |
| `INTERVIEW_REPORT_MODELS` | same | Plan and report |
| `INTERVIEW_MAX_PRICE_IN` / `_OUT` | `0.10` / `0.60` | USD per million tokens |
| `INTERVIEW_DAILY_BUDGET_USD` | `0.50` | Total for free interviews |
| `CREDITS_FREE_MONTHLY` | `90` | Credits on the Free plan |
| `CREDITS_DAILY_MAX` | `60` | Most credits a user can spend in any 24 hours |
| `CREDITS_PER_INTERVIEW_MINUTE` | `1` | Interview price |
| `INTERVIEW_MAX_CALLS` | `1` until load tested | Calls at once |
| `VOICE_ADDR` | `127.0.0.1:8082` | Voice service address |
| `VOICE_PUBLIC_URL` | `ws://localhost:8082` | Given to the browser with the ticket |
| `VOICE_MODELS_DIR` | none | Speech model files |
| `VOICE_ENGINE` | `fake` | `fake`, or the runtime chosen in slice 0 |

## 15. Security checklist

- Two-account tests for every new route, ticket, event stream and report (`CLAUDE.md`).
- A ticket works once, for one session and one user, and expires.
- Resume ids are looked up by `user_id` before use.
- Hidden tests, expected answers and reference solutions never leave the server.
- Untrusted code runs only in the runner service, which has no network, secrets or database access.
- No camera video leaves the browser.
- The socket rejects unknown origins, oversized frames and audio before authentication.
- User text never reaches a shell, ffmpeg arguments, a file path or a log line.
- Model output is untrusted: render it as text, never HTML.
- Saved boards are untrusted, including shapes made from Mermaid: validate the scene on the server, and check that Mermaid runs with its `strict` security level.
- The voice container runs as a non-root user, read-only, with no capabilities, no Docker socket, and CPU and memory limits.
- Keys never appear in errors, events or logs.
- Credits change only on the server, through the ledger. No route lets a user set a plan or add credits.

## 16. Testing

- **Unit:** turn detection, sentence splitting, history trimming after an interruption, credit and budget races, quote checking, contact removal, stream parsing including errors inside a 200.
- **Race detector** on the voice packages. A test that opens and drops many calls and proves no goroutine or ffmpeg process is left behind.
- **End to end, offline:** recorded or generated speech through the real ffmpeg, VAD, Whisper and Kokoro with a fake LLM. Generated voices are easier to recognise than people, so also collect a small set of real recordings, with permission, and keep them out of the public repository.
- **Lengths:** each round offers only its own lengths, on the server too. For every length, the plan covers the scope in section 4.1 and ends on time, and a 60-minute call stays as quick at the end as at the start.
- **Rounds:** for each round and level, scripted candidates (strong, average, vague, silent) with a fake LLM for flow and a real one for quality.
- **Time and credits:** preparation uses nothing. Refreshing, a second tab, a lost connection, a server restart, a retried request and deleting an interview can't reset, double or gain credits. With 12 credits left, an interview closes at 12 minutes and makes a report. The daily maximum closes one the same way. Credits renew on the right day, including for users who joined on the 31st, and don't roll over. An interview across the renewal is charged once. Use a fake clock.
- **Workbench:** switching tools quickly, refreshing and reconnecting never lose work. Board and code text match what is on screen.
- **Diagrams:** each of the five Mermaid types becomes editable shapes, and any other type gives a clear message. Loose arrows, renamed shapes, deleted shapes and freehand strokes read correctly. Include boards drawn by people who were given no instructions.
- **Nothing to learn:** the embedded board has the same toolbar and shortcuts as excalidraw.com, apart from images and AI tools. Someone who has used Excalidraw can draw a design with no help from us.
- **Design checks:** for each question, at least two different good designs and three with a planted flaw. Rules must catch every flaw they cover, and the good designs must not be marked wrong. Include one good design that looks nothing like the expected one.
- **Product reduction:** an account with workspaces, tracked jobs and linked resumes keeps every resume, sees the notice and downloads only its own data.
- **Technical words:** at least 100 sentences with terms such as Kafka, Redis, idempotency, sharding, p99, Kubernetes and PostgreSQL. Report the error rate on those terms separately. Include Indian English accents.
- **Load:** raise the number of calls until p95 misses the target or audio stutters. Set `INTERVIEW_MAX_CALLS` below that point and commit the numbers with the hardware described in general terms.
- **By hand:** iOS Safari, Android Chrome, laptop speakers without headphones, a Bluetooth headset, a weak connection, refused mic or camera permission, a phone call arriving mid-interview.
- `pnpm verify` passes before every commit.

## 17. Delivery

Stop after each slice, show it working with real measurements, and wait for the owner before going on. Keep interviews behind `INTERVIEW_ENABLED` until launch. Rounds ship in the order of what they need: voice alone first, then the whiteboard, then code that has to run.

| Slice | Scope | Done when |
|---|---|---|
| **0. Measure** | `voicebench`: speech engines on this server, then the two LLMs. Count the problems in each bank. No UI. | Speed and accuracy tables exist, the runtime is chosen, and the owner has seen whether the targets are realistic. |
| **1. First spoken interview** | Start panel, preparation screen with a basic explanation and mic check, schema, ticket, server clock, voice service, plan, levels, **hiring manager** round, captions, notes, timed events. Owner's account only. | Hiring manager interviews of 15 and 30 minutes and a 60-minute test call run from start to finish in Chrome, with median and p95 reply times recorded. |
| **2. Natural conversation** | Interruptions, thinking pauses, reconnect, fallback model, basic live engine room, camera tile, the full tour, phones, **HR** round. | Interrupting stops speech within 300 ms at the median, the interviewer doesn't interrupt itself on laptop speakers, and no camera video leaves the browser. |
| **3. Whiteboard rounds** | Icon rail, standard Excalidraw whiteboard, scratch code editor, design checks during the interview (section 5.6), silence rules, **HLD, AI engineer and LLD**. | Switching tools loses nothing, and in 10 test interviews the interviewer correctly refers to what is on the board. The design check tests in section 16 pass. |
| **4. Feedback report** | Report for each round, marked-up board, quote checks, speaking habits, history, delete, replay. | Every quote in 20 sample reports is in the transcript, and the owner finds the advice useful. |
| **5. Open to users** | Credit balance and Free plan, daily maximum, budget, token cap, queue, admin totals, privacy page, load test. Hide the old features (section 13.3, steps 1 and 2). | The time and credits tests in section 16 pass, two-account tests pass, resumes work for everyone who had a workspace, and call limits come from the load test. |
| **6. Launch** | Design and motion pass on every screen (section 12), landing page, deploy, watch. | Owner approves. |
| **7. Code rounds** | Separate runner service, hostile-program tests, more languages, **DSA and machine coding**. | The runner passes the tests in section 5.5, and code runs don't push reply times past the target. |
| **8. Clean up** | Remove old code, then old data (section 13.3, steps 3 and 4). | Owner approves each step separately. |

Until slice 7, show DSA and machine coding in the panel as "Soon", using the existing pattern in `design.md`. Build every screen to `design.md` from the start; slice 6 is for polish, not repair.

Update `docs/architecture.md`, `docs/decisions.md` and `docs/backlog.md` as you go, and write `docs/ai-interviewer.md` for how it really works. This PRD stays as the brief.

**Ask the owner before:** changing the Cloudflare Tunnel or DNS, deploying, running a migration on the production database, hiding features on the live site, spending more than $1 on benchmarks, or deleting anything.

## 18. Later phases

Don't build these now. Avoid choices that block them.

1. **Payments [Decided: Free and Pro first].** Pro is ₹300 a month for 600 credits, described as "10 hours of interviews". Before building, choose a provider that supports recurring payments in rupees, and check its fees, taxes and refund rules with the owner. Give credits only after the provider's signed webhook, once per payment, through the same ledger. A failed renewal moves the user to Free and never deletes their work. Paid interviews need their own budget, so a used-up free budget doesn't block people who paid.
2. **Own OpenRouter key [Decided: after Pro, if people ask].** ₹200 a month, any OpenRouter model, up to 600 voice minutes, counted in the same ledger. It was first planned for launch (question 17).

   Use [OpenRouter's OAuth PKCE flow](https://openrouter.ai/docs/guides/overview/auth/oauth), so users never paste a key.

   1. The API creates a `state` and PKCE verifier, stores them against the user for 10 minutes, and returns the `https://openrouter.ai/auth` address with an `S256` challenge.
   2. OpenRouter returns to a web page, which posts the code and state to the API.
   3. The API checks that the state belongs to the signed-in user, then exchanges the code at `https://openrouter.ai/api/v1/auth/keys`.
   4. Encrypt the key with AES-256-GCM, using a new `INTERVIEW_KEY_SECRET` and the user id as additional data. Store a key version so the secret can be rotated.

   Only show that an account is connected and since when. Never return the key or part of it. Disconnecting deletes it and tells the user how to revoke it on OpenRouter too.

   If their key fails during a call, say why (no credit, revoked, rate limited) and end politely. **Never fall back to the platform key.**

   **Model picker:** show 4 or 5 models that passed the benchmark, then "Show all" with prices from the live list. Leave out models that can't stream text, and warn about those that always reason.

   Security: the key is encrypted at rest and never appears in errors, events or logs, and the connect flow rejects a state that is expired, reused or belongs to another user.
3. **Local agent connector [Decided, after the report].** The user runs a small helper on their computer (for example `npx pyprapply-connect CODE`) with a one-time code. It opens an outbound WebSocket to the server, so no ports are opened, and passes each interview turn to an agent on their machine as another `Conductor`.
   - Suggested protocol between helper and agent: the [Agent Client Protocol](https://agentclientprotocol.com/protocol/).
   - **Main risk:** a compromised server must not be able to control a user's computer. The helper offers no file or terminal access and refuses every permission request. That isn't enough on its own, because an agent may have built-in tools the protocol doesn't govern. So also run it with tools turned off, in an empty folder, and support only agents where a test proves a spoken "read my files" does nothing.
   - Check each agent's terms. [Anthropic's terms for Claude Code](https://code.claude.com/docs/en/legal-and-compliance) limit how other products may use a Claude subscription, so confirm what is allowed before supporting it.
   - Expect slower replies. Keep OpenRouter as the default.
4. **More personas [Decided: later]:** other people to talk to, then custom ones. Custom persona text is untrusted input. No impersonating real people.
5. **Other ideas, not decided:** Hindi and Hinglish speech, WebRTC, using past reports to choose the next questions, and **bringing a diagram from another tool**, so people can practise in the one their target company uses. Start with formats that can be read as data: `.excalidraw` files, and draw.io files, whose [XML format](https://www.drawio.com/docs/reference/file-format/) stores labels and the shapes each connector joins. A picture can't be checked the same way.

## 19. Risks

| Risk | What to do |
|---|---|
| Whisper and Kokoro compete for the same CPU, so speed falls as calls increase | Slice 0 measures it first. Cap calls, set thread counts per engine, prefer smaller models over a slow call. |
| Whisper mishears technical words, so follow-ups go wrong | Bias toward terms from the job description and resume, tell the LLM the transcript may contain errors, let it ask for clarification. |
| Whisper invents text during silence or noise | Transcribe only what the VAD marks as speech; drop low-confidence and repeated segments. |
| The interviewer cuts people off | Longer waits for unfinished sentences, plus "Give me a moment". |
| Questions feel generic | The plan step, the checked problem banks, the benchmark rubric, and owner review of each new round. |
| The interviewer misreads code or a diagram | Send structured text, not images; show the interviewer only the latest version; test with real boards. |
| A good but unusual design is marked wrong | Accepted alternatives per question, rule findings become questions first, tests with unusual good designs. |
| Untrusted code escapes the sandbox | Separate service and user, no socket or secrets, hostile-program tests before launch. |
| Rich animation makes the call stutter | Audio first, `transform` and `opacity` only, profile on a mid-range laptop and phone. |
| Users lose data when old features go | Hide first, offer a download, delete only with approval and a tested backup. |
| Seven rounds stretch the work too thin | Ship them one group at a time; a good hiring manager round beats six average ones. |
| Credits cost more to serve than the plan brings in | Amounts in config, slice 0 numbers before prices are published, daily maximum and queue. |
| Model prices or availability change | Live list, price ceiling, backup model, daily budget. |
| A home server or its connection goes down | Clear "interviews are offline" state. The rest of the site must keep working. |

## 20. Open questions

| # | Question | Default until answered |
|---|---|---|
| 1 | What is the daily maximum? | 60 credits in any 24 hours, for every plan |
| 2 | Should the keyword match inside the resume builder go too? | Yes, as part of job matching |
| 3 | Can the Chrome extension be retired? | Yes, hidden with the tracker; its code is removed in slice 8 |
| 4 | When may old workspace and tracker data be deleted? | Not until the owner approves |
| 5 | Is the job description required? | No |
| 6 | Which languages for DSA and machine coding? | JavaScript and TypeScript, then Python and Java for DSA. Machine coding problems are JavaScript only today |
| 7 | Which companies go in the list? | The builder proposes about 30; the owner reviews them |
| 8 | New hostname for voice, or a path on the API host? | Build with `VOICE_PUBLIC_URL`; ask before exposing it |
| 9 | Does the credit month start on the user's joining day, or on the 1st? | Joining day |
| 10 | What is the daily budget for free interviews? | $0.50. At the prices in section 7.1 that is roughly 15 hours of free interviews at the full token cap |
| 11 | Should events go through Kafka? | No, Postgres behind an interface |
| 12 | Should there be a 2-minute sample without sign-in? | No; offer a recorded sample call instead |
| 13 | Are the engine room contents in section 11 right? | Build them as listed, basic version first |
| 14 | Do resume features that already use AI cost credits? | No, they stay free as today |
| 15 | How should Hinglish speech be supported? | English only at launch; decide after slice 0 |
| 16 | Is standard Excalidraw the right drawing tool? | Yes |
| 17 | Should the own-key option still be in the first build? It was first planned for launch; the newer plan puts it after payments. | No, build it after Pro |
| 18 | Are 90 free credits, 600 Pro credits and the two prices right? | Use them, and review after slice 0 |
| 19 | Should machine coding offer 30, 45 and 60 minutes, like DSA? Real ones take 60 to 90. | No, 15 or 30 as decided. Lengths are data, so this is a small change |

## 21. How we'll know it works

Targets for the first month after launch **[Suggested]**. Take them from sessions and usage records; no new tracking tools.

- At least 70% of started interviews run to their time limit or a normal end.
- Median reply time within the section 6.7 target, measured on real calls.
- Under 3% of interviews fail because of our system.
- At least 30% of users who finish one interview start another within 7 days.
- Average platform LLM cost under $0.02 per free interview.
- A one-tap "Was this feedback useful?" on the report, with at least 70% yes.

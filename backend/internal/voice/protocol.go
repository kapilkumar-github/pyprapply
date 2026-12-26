// Package voice runs the live call of an AI mock interview: the WebSocket protocol, turn-taking, and the engines behind it.
// The audio engines (voice detection, speech to text, text to speech) and the language model sit behind small interfaces
// so the whole call can be tested with fakes and run with real engines in production (PRD section 6).
package voice

import "encoding/json"

// Messages are JSON text frames with a "type". Binary frames are audio: from the browser, 16-bit mono PCM at the
// sample rate given in hello; from the server, a 4-byte big-endian turn number followed by 16-bit mono PCM at the
// sample rate given in ready.

// Client to server.
const (
	MsgHello      = "hello"       // {ticket, sampleRate}: the first message; nothing else is accepted before it
	MsgPlayed     = "played"      // {turn, ms}: how much of a reply was heard
	MsgAnswerDone = "answer_done" // the user says they are finished
	MsgHold       = "hold"        // "give me a moment": no interruption for up to 60 s
	MsgText       = "text"        // {text}: a typed answer
	MsgMute       = "mute"        // {on}
	MsgEnd        = "end"         // the user ends the interview
	MsgArtifact   = "artifact"    // {tool, version, content}
	MsgTool       = "tool"        // {name}: the user switched tools
	MsgPing       = "ping"
)

// Server to client.
const (
	MsgReady        = "ready"         // {sampleRate, limitMs, remainingMs, round, interviewer, parts, resumed}
	MsgState        = "state"         // {value: queued|listening|thinking|speaking|ended, position?}
	MsgCaption      = "caption"       // {role, turn, text, final}
	MsgStopPlayback = "stop_playback" // {turn}: drop queued audio now
	MsgTime         = "time"          // {remainingMs, running}
	MsgNotice       = "notice"        // {kind: five_minutes|one_minute}
	MsgEvent        = "event"         // {at, kind, data}: engine room
	MsgError        = "error"         // {code, message, retryable}
	MsgEnded        = "ended"         // {reason}
	MsgSaved        = "artifact_saved"
	MsgSuggestTool  = "suggest_tool" // {name}: the interviewer thinks a tool would help; the screen highlights it, the person decides
	MsgPong         = "pong"
)

// Frame is any message. Fields not used by a type are left out.
type Frame struct {
	Type string `json:"type"`

	Ticket     string `json:"ticket,omitempty"`
	SampleRate int    `json:"sampleRate,omitempty"`

	Turn int  `json:"turn,omitempty"`
	MS   int  `json:"ms,omitempty"`
	On   bool `json:"on,omitempty"`

	Text  string `json:"text,omitempty"`
	Role  string `json:"role,omitempty"`
	Final bool   `json:"final,omitempty"`

	Value    string `json:"value,omitempty"`
	Position int    `json:"position,omitempty"`

	LimitMS     int64      `json:"limitMs,omitempty"`
	RemainingMS int64      `json:"remainingMs"`
	Running     bool       `json:"running,omitempty"`
	Round       string     `json:"round,omitempty"`
	Interviewer string     `json:"interviewer,omitempty"`
	Parts       []PartInfo `json:"parts,omitempty"`
	Resumed     bool       `json:"resumed,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	Kind        string     `json:"kind,omitempty"`

	Tool    string          `json:"tool,omitempty"`
	Name    string          `json:"name,omitempty"`
	Version int             `json:"version,omitempty"`
	Content json.RawMessage `json:"content,omitempty"`

	At   int64           `json:"at,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`

	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// PartInfo is a part of the interview as the browser shows it. The goals stay on the server.
type PartInfo struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
}

// Limits on what a client may send.
const (
	MaxFrameBytes   = (1 << 20) + (64 << 10) // one WebSocket message: room for a whiteboard of up to 1 MB
	MaxTextChars    = 4000                   // a typed answer
	MaxArtifactJSON = 256 << 10              // one tool snapshot
	HelloTimeout    = 5                      // seconds to authenticate
)

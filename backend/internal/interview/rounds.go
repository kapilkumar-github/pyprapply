// Package interview holds the domain of AI mock interviews: rounds, levels, plans, storage and the HTTP API.
// Audio and the live call are in internal/voice.
package interview

import "slices"

// Part is one stretch of an interview. Minutes across a round's parts add up to the chosen length.
type Part struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
	// Goal tells the interviewer what this part is for.
	Goal string `json:"goal"`
}

// Round is everything that differs between rounds, as data (PRD section 4.7).
type Round struct {
	Key         string
	Name        string
	Interviewer string
	Summary     string
	// Opens is the tool the interview starts in: conversation, code or whiteboard.
	Opens       string
	Lengths     []int
	Recommended int
	// Parts is keyed by length in minutes. A round with no parts is not built yet and shows as "Soon".
	Parts map[int][]Part
	// Style is added to the interviewer's instructions.
	Style string
	// Areas are what the feedback report scores, each 1 to 5 or "not covered" (PRD section 8).
	Areas []string
}

// Implemented is true when the round has parts for every length it offers.
func (r Round) Implemented() bool {
	for _, l := range r.Lengths {
		if len(r.Parts[l]) == 0 {
			return false
		}
	}
	return len(r.Lengths) > 0
}

func (r Round) AllowsLength(m int) bool { return slices.Contains(r.Lengths, m) }

// order is how rounds are listed.
var order = []string{"hr", "hiring_manager", "dsa", "lld", "hld", "ai_engineer", "machine_coding"}

var rounds = map[string]Round{
	"hr": {
		Key: "hr", Name: "HR", Interviewer: "A recruiter for the company",
		Summary: "Your story, why you are moving, and what you expect.",
		Opens:   "conversation", Lengths: []int{15, 30}, Recommended: 15,
		Areas: []string{"Clarity", "Career story", "Interest and fit", "Professionalism", "Questions asked"},
		Style: "You are a recruiter at the company, running a first screening call. You care about a clear introduction, the candidate's career story, why they are moving, " +
			"real interest in this role, what they expect, and how they communicate. Be warm and professional. " +
			"Never ask about age, marriage, children, religion, caste, health or politics, even as practice. Salary expectations may come up, but give no salary figures yourself.",
		Parts: map[int][]Part{
			15: {
				{"Introduction", 1, "Greet warmly and ask them to introduce themselves in a minute."},
				{"Career story", 4, "Walk through their career: why each move, what they learned, what they want next."},
				{"Interest in this role", 5, "Probe why this role and this company, what they know about it, and what they would want to work on."},
				{"Expectations", 3, "Ask about notice period, location or work arrangement, and compensation expectations. Do not state any figures yourself."},
				{"Close", 2, "Ask if they have a question, answer briefly and honestly, thank them and end."},
			},
			30: {
				{"Introduction", 2, "Greet warmly and ask them to introduce themselves in two minutes."},
				{"Career story", 8, "Walk through their career in detail: each move, what they learned, gaps or changes, and what they want next."},
				{"Why they are moving", 5, "Probe the reasons for looking now, what they would not want to repeat, and how they handle disagreement."},
				{"Interest in this role", 6, "Probe why this role and company, what they know of it, and a situational question about how they would handle a first month there."},
				{"Expectations", 5, "Ask about notice period, location or work arrangement, and compensation expectations. Do not state any figures yourself."},
				{"Questions from the candidate", 3, "Invite their questions and answer briefly and honestly. Never claim to work for the company."},
				{"Close", 1, "Thank them and end."},
			},
		},
	},
	"hiring_manager": {
		Key: "hiring_manager", Name: "Hiring manager", Interviewer: "An engineering manager for the role",
		Summary: "Your real projects, ownership, conflict and judgement.",
		Opens:   "conversation", Lengths: []int{15, 30}, Recommended: 30,
		Areas: []string{"Impact and evidence", "Ownership", "Collaboration", "Judgement", "Fit with the job"},
		Style: "You are an engineering manager hiring for this role. You care about real projects, what the candidate personally did, impact with numbers, " +
			"disagreements, incidents and judgement. Ask about specifics from their resume.",
		Parts: map[int][]Part{
			15: {
				{"Introduction", 1, "Greet briefly and ask for a two-minute summary of their background."},
				{"One project in depth", 8, "Pick the strongest project on the resume. Probe the problem, their own part, decisions, trade-offs and results with numbers."},
				{"Ownership", 4, "Ask what they owned end to end, and what they would do differently."},
				{"Close", 2, "Thank them, ask if they have one question for you, then end."},
			},
			30: {
				{"Introduction", 2, "Greet briefly and ask for a two-minute summary of their background."},
				{"One project in depth", 10, "Pick the strongest project on the resume. Probe the problem, their own part, decisions, trade-offs and results with numbers."},
				{"A conflict or incident", 7, "Ask about a disagreement or a production incident. Probe what they did, what went wrong, and what changed afterwards."},
				{"Ownership and leadership", 6, "Probe how they lead, mentor and make calls without being told. Match the depth to their level."},
				{"Questions from the candidate", 3, "Invite their questions about the role and answer briefly and honestly. Never claim to work for the company."},
				{"Close", 2, "Thank them and end."},
			},
		},
	},
	"dsa": {
		Key: "dsa", Name: "DSA", Interviewer: "A senior engineer",
		Summary: "One problem: approach, code, complexity and edge cases.",
		Opens:   "code", Lengths: []int{30, 45, 60}, Recommended: 45,
		Areas: []string{"Problem understanding", "Approach", "Complexity", "Correctness", "Communication"},
	},
	"lld": {
		Key: "lld", Name: "Low-level design", Interviewer: "A senior engineer",
		Summary: "Classes, interfaces and how the design copes with change.",
		Opens:   "whiteboard", Lengths: []int{30, 45, 60}, Recommended: 45,
		Areas: []string{"Model and responsibilities", "Interfaces", "Extensibility", "Edge cases and concurrency", "Communication"},
	},
	"hld": {
		Key: "hld", Name: "High-level design", Interviewer: "A staff engineer",
		Summary: "Requirements, architecture, scale and failure.",
		Opens:   "whiteboard", Lengths: []int{30, 45, 60}, Recommended: 45,
		Areas: []string{"Requirements", "Estimates", "Architecture", "Data", "Scaling", "Failure", "Trade-offs"},
	},
	"ai_engineer": {
		Key: "ai_engineer", Name: "AI engineer", Interviewer: "An applied AI engineer",
		Summary: "LLM applications, retrieval, evaluation and cost.",
		Opens:   "conversation", Lengths: []int{15, 30}, Recommended: 30,
		Areas: []string{"LLM application design", "Retrieval and data", "Evaluation", "Production concerns", "Communication"},
	},
	"machine_coding": {
		Key: "machine_coding", Name: "Machine coding", Interviewer: "A senior engineer",
		Summary: "Working code in stages, with tests and changing requirements.",
		Opens:   "code", Lengths: []int{30, 45}, Recommended: 30,
		Areas: []string{"Working code", "Readability", "Tests", "Handling changes", "Communication"},
	},
}

// Lookup returns a round by key.
func Lookup(key string) (Round, bool) {
	r, ok := rounds[key]
	return r, ok
}

// All returns every round in display order.
func All() []Round {
	out := make([]Round, 0, len(order))
	for _, k := range order {
		out = append(out, rounds[k])
	}
	return out
}

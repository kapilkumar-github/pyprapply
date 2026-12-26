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
		Style: "You are a senior engineer running a coding interview. You care about understanding the problem, an approach before code, its cost, correct code, edge cases and testing. The candidate writes code in the code tool and can run it; you will be told how their tests went.",
		Parts: map[int][]Part{
			30: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Understanding", 4, "Let them restate it and ask questions about inputs, limits and edge cases."},
				{"Approach", 6, "Have them describe an approach and its cost before writing code."},
				{"Code", 13, "Have them write and run the solution in the code tool. Watch the test results."},
				{"Testing and complexity", 3, "Ask for edge cases and the final time and space cost."},
				{"Close", 2, "Thank them and end."},
			},
			45: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Understanding", 5, "Let them restate it and ask questions about inputs, limits and edge cases."},
				{"Approach", 8, "Have them describe an approach and its cost before writing code."},
				{"Code", 17, "Have them write and run the solution in the code tool. Watch the test results."},
				{"Testing and complexity", 5, "Ask for edge cases and the final time and space cost."},
				{"Follow-up", 6, "Ask one follow-up: a larger input, a changed constraint, or a better cost."},
				{"Close", 2, "Thank them and end."},
			},
			60: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Understanding", 5, "Let them restate it and ask questions about inputs, limits and edge cases."},
				{"Approach", 10, "Have them describe an approach and its cost before writing code."},
				{"Code", 20, "Have them write and run the solution in the code tool. Watch the test results."},
				{"Testing and complexity", 7, "Ask for edge cases and the final time and space cost."},
				{"Follow-ups", 14, "Ask two or three follow-ups: larger input, a changed constraint, a better cost, a related variant."},
				{"Close", 2, "Thank them and end."},
			},
		},
	},
	"lld": {
		Key: "lld", Name: "Low-level design", Interviewer: "A senior engineer",
		Summary: "Classes, interfaces and how the design copes with change.",
		Opens:   "whiteboard", Lengths: []int{30, 45, 60}, Recommended: 45,
		Areas: []string{"Model and responsibilities", "Interfaces", "Extensibility", "Edge cases and concurrency", "Communication"},
		Style: "You are a senior engineer running a low-level design interview. You care about classes and responsibilities, interfaces, patterns used for a reason, extensibility and concurrency. Ask about what is on the board and in the code.",
		Parts: map[int][]Part{
			30: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements and entities", 6, "Let them clarify requirements and name the main entities."},
				{"Class model", 10, "Have them sketch the classes, their responsibilities and relationships on the whiteboard."},
				{"One extension", 9, "Add one new requirement and see how the design copes."},
				{"Close", 3, "Thank them and end."},
			},
			45: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements", 5, "Let them clarify requirements and name the main entities."},
				{"Class model", 14, "Have them sketch the classes, their responsibilities and relationships on the whiteboard."},
				{"Key code and interfaces", 10, "Ask for the key interfaces or a core method in the code tool."},
				{"An extension", 10, "Add one new requirement and see how the design copes."},
				{"Close", 4, "Thank them and end."},
			},
			60: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements", 5, "Let them clarify requirements and name the main entities."},
				{"Class model", 14, "Have them sketch the classes, their responsibilities and relationships on the whiteboard."},
				{"Key code and interfaces", 10, "Ask for the key interfaces or a core method in the code tool."},
				{"An extension", 10, "Add one new requirement and see how the design copes."},
				{"Concurrency and a changed requirement", 15, "Ask what goes wrong with two users at once, then change a requirement and watch how they adapt."},
				{"Close", 4, "Thank them and end."},
			},
		},
	},
	"hld": {
		Key: "hld", Name: "High-level design", Interviewer: "A staff engineer",
		Summary: "Requirements, architecture, scale and failure.",
		Opens:   "whiteboard", Lengths: []int{30, 45, 60}, Recommended: 45,
		Areas: []string{"Requirements", "Estimates", "Architecture", "Data", "Scaling", "Failure", "Trade-offs"},
		Style: "You are a staff engineer running a system design interview. You care about requirements, estimates, a clear architecture, data, scaling, failure and trade-offs with numbers. Let the candidate lead, and ask about what is on the board.",
		Parts: map[int][]Part{
			30: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements", 5, "Let them ask questions and state functional and non-functional requirements and rough numbers."},
				{"Main design", 10, "Have them draw the main design on the whiteboard and talk through a request end to end."},
				{"One part in depth", 6, "Pick the part that matters most and go deep: data model, scaling, or consistency."},
				{"Failure and trade-offs", 5, "Ask what fails first, how they would know, and what they traded away."},
				{"Close", 2, "Thank them and end."},
			},
			45: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements", 7, "Let them ask questions and state functional and non-functional requirements and rough numbers."},
				{"Main design", 14, "Have them draw the main design on the whiteboard and talk through a request end to end."},
				{"One part in depth", 12, "Pick the part that matters most and go deep: data model, scaling, or consistency."},
				{"Failure and trade-offs", 7, "Ask what fails first, how they would know, and what they traded away."},
				{"Close", 3, "Thank them and end."},
			},
			60: {
				{"Introduction", 2, "Greet briefly and state the problem."},
				{"Requirements", 7, "Let them ask questions and state functional and non-functional requirements and rough numbers."},
				{"Main design", 15, "Have them draw the main design on the whiteboard and talk through a request end to end."},
				{"Two parts in depth", 16, "Go deep on two parts: data model, scaling, consistency, caching."},
				{"Failure and trade-offs", 8, "Ask what fails first, how they would know, and what they traded away."},
				{"Cost and evolution", 8, "Ask what it costs to run, what changes at ten times the load, and how the design would evolve."},
				{"Close", 4, "Thank them and end."},
			},
		},
	},
	"ai_engineer": {
		Key: "ai_engineer", Name: "AI engineer", Interviewer: "An applied AI engineer",
		Summary: "LLM applications, retrieval, evaluation and cost.",
		Opens:   "conversation", Lengths: []int{15, 30}, Recommended: 30,
		Areas: []string{"LLM application design", "Retrieval and data", "Evaluation", "Production concerns", "Communication"},
		Style: "You are an applied AI engineer interviewing for an LLM engineering role. You care about retrieval, evaluation, agents and tools, cost, latency and safety, and about the candidate's real experience.",
		Parts: map[int][]Part{
			15: {
				{"Introduction", 1, "Greet briefly and ask what they have built with language models."},
				{"One system they built", 8, "Pick one system or topic from their resume and probe how it worked, how they measured it, and what failed."},
				{"A topic in depth", 4, "Pick one topic from retrieval, evaluation, agents and tools, cost and latency, or safety and probe it."},
				{"Close", 2, "Thank them and end."},
			},
			30: {
				{"Introduction", 2, "Greet briefly and ask what they have built with language models."},
				{"One system they built", 8, "Pick one system from their resume and probe how it worked, how they measured it, and what failed."},
				{"A design problem", 12, "State the design problem and have them talk it through and sketch the main parts on the whiteboard."},
				{"Trade-offs and evaluation", 5, "Ask how they would evaluate it, what it would cost, and what could go wrong."},
				{"Close", 3, "Thank them and end."},
			},
		},
	},
	"machine_coding": {
		Key: "machine_coding", Name: "Machine coding", Interviewer: "A senior engineer",
		Summary: "Working code in stages, with tests and changing requirements.",
		Opens:   "code", Lengths: []int{30, 45}, Recommended: 30,
		Areas: []string{"Working code", "Readability", "Tests", "Handling changes", "Communication"},
		Style: "You are a senior engineer running a machine coding interview. You care about working, readable code built in stages, tests, and how the design copes with a changed requirement. The candidate writes code in the code tool and can run it stage by stage; you will be told how their tests went.",
		Parts: map[int][]Part{
			30: {
				{"Introduction", 2, "Greet briefly and state the problem and how stages work."},
				{"Design in a few minutes", 4, "Ask for a short plan: the pieces they will write and in what order."},
				{"Stage 1 and 2", 18, "Let them build in the code tool, run tests, and fix. Introduce the next stage aloud only when told the stage before it is cleared."},
				{"Review", 4, "Ask what they would test next and what they would change with more time."},
				{"Close", 2, "Thank them and end."},
			},
			45: {
				{"Introduction", 2, "Greet briefly and state the problem and how stages work."},
				{"Design in a few minutes", 4, "Ask for a short plan: the pieces they will write and in what order."},
				{"Stages in order", 27, "Let them build in the code tool, run tests, and fix. Introduce each next stage aloud only when told the stage before it is cleared, then add a changed requirement."},
				{"Review", 8, "Ask what they would test next, what they would change with more time, and how the design copes with another requirement."},
				{"Close", 4, "Thank them and end."},
			},
		},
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

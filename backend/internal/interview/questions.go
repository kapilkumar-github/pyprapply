package interview

import (
	"hash/fnv"
	"strings"
)

// Need is a part a design must have, with the labels that count as having it ("Kafka, SQS or any queue"). Labels are matched against
// what the person wrote on the board, ignoring case. When a label is unclear the model or the interviewer decides, and a rule never fails it.
type Need struct {
	Name string
	Any  []string
}

// Entity is a class a low-level design should have, with accepted names.
type Entity struct {
	Name string
	Any  []string
}

// Question is what an interview asks.
type Question struct {
	Ref       string
	Title     string
	Statement string
	// Hidden is for the interviewer only: what a good answer covers. It never goes to the browser.
	Hidden   string
	Needs    []Need   // HLD
	Entities []Entity // LLD
}

// Public is what the browser may see.
type PublicQuestion struct {
	Title     string `json:"title"`
	Statement string `json:"statement"`
}

func (q Question) Public() PublicQuestion {
	return PublicQuestion{Title: q.Title, Statement: q.Statement}
}

// commonHLD are needed in every system design: a client, somewhere to put data, and something between them.
var commonHLD = []Need{
	{"Client", []string{"client", "user", "browser", "app", "mobile", "web", "frontend", "device"}},
	{"A service that does the work", []string{"service", "server", "api", "backend", "app server", "worker", "gateway", "monolith"}},
	{"Somewhere data is stored", []string{"db", "database", "sql", "postgres", "mysql", "dynamo", "cassandra", "mongo", "s3", "storage", "store", "redis", "bigtable", "blob", "elasticsearch", "index"}},
}

var lldQuestions = []Question{
	{Ref: "parking-lot", Title: "Parking lot", Statement: "Design the classes for a multi-floor parking lot: vehicles of different sizes park in matching slots, a ticket is issued on entry, and a fee is charged on exit by time.",
		Hidden:   "A good design separates the lot, floors, slots, vehicles, tickets and fee rules; makes slot assignment and pricing replaceable (strategy); handles two cars taking the last slot at once; and can add a new vehicle type or a new fee rule without editing existing classes.",
		Entities: []Entity{{"Parking lot", []string{"parkinglot", "parking lot", "lot", "garage", "car park", "carpark"}}, {"Floor or level", []string{"floor", "level"}}, {"Slot", []string{"slot", "spot", "space", "bay"}}, {"Vehicle", []string{"vehicle", "car", "bike"}}, {"Ticket", []string{"ticket", "receipt"}}, {"Fee or pricing", []string{"fee", "price", "pricing", "payment", "charge", "rate"}}}},
	{Ref: "elevator-system", Title: "Elevator system", Statement: "Design the classes for a building with several elevators: people press buttons on floors and inside cars, and the system decides which elevator serves which request.",
		Hidden:   "A good design has elevators with a state (idle, moving up or down, doors), a controller that schedules requests with a replaceable strategy, separate external and internal requests, and thought for concurrency and for an elevator going out of service.",
		Entities: []Entity{{"Elevator", []string{"elevator", "lift", "car"}}, {"Request", []string{"request", "call", "button", "panel"}}, {"Controller or scheduler", []string{"controller", "scheduler", "dispatcher", "manager", "system"}}, {"Floor", []string{"floor", "level"}}}},
	{Ref: "library-management", Title: "Library management", Statement: "Design the classes for a library: members borrow and return books, books have several copies, loans have due dates and late fees, and members can reserve a book that is out.",
		Hidden:   "A good design separates book (title) from copy, models loans and reservations as their own classes, keeps fee rules replaceable, and handles two members reserving the same copy.",
		Entities: []Entity{{"Book", []string{"book", "title"}}, {"Copy or item", []string{"copy", "item", "bookitem", "inventory"}}, {"Member", []string{"member", "user", "patron", "borrower"}}, {"Loan", []string{"loan", "borrow", "issue", "checkout", "lending"}}, {"Library", []string{"library", "catalog", "catalogue"}}}},
	{Ref: "food-ordering", Title: "Food ordering", Statement: "Design the classes for a food ordering app: customers browse restaurant menus, place an order, pay, and a delivery partner is assigned.",
		Hidden:   "A good design has restaurant, menu and item, cart and order with a state machine (placed, accepted, preparing, picked up, delivered), payment and delivery assignment as replaceable pieces, and a thought for a restaurant rejecting an order.",
		Entities: []Entity{{"Restaurant", []string{"restaurant", "vendor", "shop"}}, {"Menu or item", []string{"menu", "item", "dish", "product"}}, {"Order", []string{"order"}}, {"Customer", []string{"customer", "user"}}, {"Delivery", []string{"delivery", "rider", "courier", "partner", "agent"}}, {"Payment", []string{"payment", "pay", "billing"}}}},
	{Ref: "movie-ticket-booking", Title: "Movie ticket booking", Statement: "Design the classes for booking movie tickets: theatres have screens and shows, users pick seats, seats are held while paying, and a booking is confirmed or released.",
		Hidden:   "A good design separates movie, theatre, screen, show and seat; models a seat hold with an expiry; handles two users picking the same seat at once; and keeps payment replaceable.",
		Entities: []Entity{{"Movie", []string{"movie", "film"}}, {"Theatre or screen", []string{"theatre", "theater", "screen", "cinema", "hall"}}, {"Show", []string{"show", "screening", "slot"}}, {"Seat", []string{"seat"}}, {"Booking", []string{"booking", "reservation", "ticket", "order"}}, {"Payment", []string{"payment", "pay"}}}},
	{Ref: "splitwise", Title: "Expense sharing", Statement: "Design the classes for an expense sharing app: friends add expenses to a group and split them equally, by exact amounts or by percentage, and the app shows who owes whom.",
		Hidden:   "A good design models user, group, expense and split types as replaceable strategies, keeps a balance sheet, and simplifies debts. Watch for rounding.",
		Entities: []Entity{{"User", []string{"user", "person", "member", "friend"}}, {"Group", []string{"group"}}, {"Expense", []string{"expense", "bill", "transaction"}}, {"Split", []string{"split", "share"}}, {"Balance", []string{"balance", "ledger", "debt", "settle"}}}},
	{Ref: "meeting-room-booking", Title: "Meeting room booking", Statement: "Design the classes for booking meeting rooms: rooms have capacities and equipment, people book a time slot, and two bookings can't overlap.",
		Hidden:   "A good design has room, booking, user and a calendar or availability class, checks overlaps atomically, supports recurring bookings and cancellation, and keeps room search criteria extensible.",
		Entities: []Entity{{"Room", []string{"room"}}, {"Booking", []string{"booking", "meeting", "reservation", "event"}}, {"User", []string{"user", "employee", "person", "attendee"}}, {"Calendar or availability", []string{"calendar", "schedule", "availability", "slot"}}}},
	{Ref: "ecommerce-cart", Title: "Shopping cart", Statement: "Design the classes for an online shopping cart: add and remove items, apply coupons, check out, and keep stock correct when many people buy the same item.",
		Hidden:   "A good design has cart, line item, product, inventory, order and payment; coupons as replaceable rules; and a plan for stock being reserved at checkout.",
		Entities: []Entity{{"Cart", []string{"cart", "basket"}}, {"Item or product", []string{"item", "product", "line"}}, {"Order", []string{"order", "checkout"}}, {"Inventory or stock", []string{"inventory", "stock", "warehouse"}}, {"Coupon or discount", []string{"coupon", "discount", "promo", "offer"}}}},
}

var aiQuestions = []Question{
	{Ref: "support-assistant", Title: "A support assistant over company documents", Statement: "A company wants an assistant that answers customer questions from about ten thousand help articles and past tickets. Talk through how you would build it, and sketch the main parts on the whiteboard.",
		Hidden: "A good answer covers: how documents are cut and embedded and kept fresh; retrieval (hybrid search, reranking); how the model is told to use only what was retrieved and to say when it does not know; how quality is measured before and after launch (a labelled question set, grounded-answer checks, human review); cost and latency (caching, a smaller model for easy questions); safety (private data, prompt injection from documents); and what happens when retrieval fails."},
	{Ref: "agent-tools", Title: "An agent that uses tools", Statement: "Design an assistant that can look up orders, issue refunds up to a limit, and escalate to a person. Talk through the design and sketch it.",
		Hidden: "A good answer covers: tool definitions and validation of arguments on the server; permissions and the refund limit enforced outside the model; confirmation for risky actions; loops and step limits; logging and replay; evaluation of multi-step runs; failure and escalation; prompt injection through tool results."},
	{Ref: "eval-pipeline", Title: "Evaluating an LLM feature", Statement: "A team ships a feature that summarises long documents. How would you know it is good, keep it good, and catch regressions when the model or prompt changes? Sketch the pipeline.",
		Hidden: "A good answer covers: a labelled or reference set and its limits; automatic checks (faithfulness, length, format) and model-as-judge with its biases; human review sampling; online signals; versioning prompts and models; regression runs before release; cost of evaluation."},
}

// PickQuestion chooses a question for a round, one the person hasn't had if possible. The choice is stable for a given interview id.
func PickQuestion(round string, seen map[string]bool, id string) (Question, bool) {
	var pool []Question
	switch round {
	case "hld":
		pool = hldQuestions
	case "lld":
		pool = lldQuestions
	case "ai_engineer":
		pool = aiQuestions
	default:
		return Question{}, false
	}
	var fresh []Question
	for _, q := range pool {
		if !seen[q.Ref] {
			fresh = append(fresh, q)
		}
	}
	if len(fresh) == 0 {
		fresh = pool // all seen: start over rather than refuse
	}
	h := fnv.New32a()
	h.Write([]byte(id))
	return fresh[int(h.Sum32())%len(fresh)], true
}

// QuestionByRef finds a question again from the reference stored with an interview.
func QuestionByRef(round, ref string) (Question, bool) {
	for _, q := range append(append(append([]Question{}, hldQuestions...), lldQuestions...), aiQuestions...) {
		if q.Ref == ref {
			return q, true
		}
	}
	return Question{}, false
}

// matchesAny says whether label contains one of the accepted words.
func matchesAny(label string, any []string) bool {
	l := strings.ToLower(label)
	for _, a := range any {
		if strings.Contains(l, a) {
			return true
		}
	}
	return false
}

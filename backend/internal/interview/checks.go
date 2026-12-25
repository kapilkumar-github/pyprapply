package interview

import (
	"fmt"
	"regexp"
	"strings"
)

// Design checks (PRD section 5.6), layer 1: rules in code. Same board, same result, no model cost. A design rarely has one right answer, so
// nothing here compares a drawing with a model diagram. Findings are prompts, not verdicts: the interviewer turns each into a question,
// because one box may stand for a replicated service.

type Finding struct {
	Rule string `json:"rule"`
	// Kind is "ask" (unclear), "missing", "risky" or "error" (a real mistake, like an inheritance cycle).
	Kind      string   `json:"kind"`
	Component string   `json:"component,omitempty"`
	ElementID []string `json:"elementIds,omitempty"`
	Text      string   `json:"text"`
	// Prompt is the question the interviewer can ask.
	Prompt string `json:"prompt"`
	// Number is the marker on the final drawing in the report.
	Number int `json:"number,omitempty"`
}

var reReplicated = regexp.MustCompile(`(?i)(x ?[2-9]|[2-9] ?x|\(\s*[2-9]\s*\)|replica|replicas|cluster|pool|fleet|multiple|multi-az|ha\b|redundant|active-active|standby|shard)`)

var reFrontDoor = regexp.MustCompile(`(?i)(load balancer|\blb\b|cdn|\bdns\b|gateway|proxy|edge|envoy|nginx|haproxy|cloudflare|route ?53|ingress)`)

func norm1(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// graph is the board as an undirected graph of node ids.
func (b Board) graph() map[string]map[string]bool {
	g := map[string]map[string]bool{}
	for _, n := range b.Nodes {
		g[n.ID] = map[string]bool{}
	}
	for _, e := range b.Edges {
		if e.From != "" && e.To != "" && e.From != e.To {
			g[e.From][e.To], g[e.To][e.From] = true, true
		}
	}
	return g
}

func reachable(g map[string]map[string]bool, from string, skip string) map[string]bool {
	seen := map[string]bool{}
	if from == skip {
		return seen
	}
	stack := []string{from}
	seen[from] = true
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for nb := range g[cur] {
			if nb != skip && !seen[nb] {
				seen[nb] = true
				stack = append(stack, nb)
			}
		}
	}
	return seen
}

func (b Board) matching(any []string) []Node {
	var out []Node
	for _, n := range b.Nodes {
		if n.Label != "" && matchesAny(n.Label, any) {
			out = append(out, n)
		}
	}
	return out
}

// Check runs the rules for a round on a board.
func Check(b Board, round string, q Question) []Finding {
	f := generic(b)
	switch round {
	case "hld":
		f = append(f, hldChecks(b, q)...)
	case "lld":
		f = append(f, lldChecks(b, q)...)
	}
	return f
}

func generic(b Board) []Finding {
	var out []Finding
	degree := map[string]int{}
	for _, e := range b.Edges {
		if e.From != "" {
			degree[e.From]++
		}
		if e.To != "" {
			degree[e.To]++
		}
	}
	names := map[string][]string{}
	for _, n := range b.Nodes {
		if n.Label == "" && len(n.Members) == 0 {
			out = append(out, Finding{Rule: "unlabelled-box", Kind: "ask", ElementID: []string{n.ID}, Text: "A box has no label.", Prompt: "There is a box with no label. What is it?"})
			continue
		}
		if degree[n.ID] == 0 && len(b.Nodes) > 1 {
			out = append(out, Finding{Rule: "unconnected-box", Kind: "ask", Component: n.Label, ElementID: []string{n.ID}, Text: n.Label + " is not connected to anything.", Prompt: "How does " + n.Label + " fit in with the rest? I don't see it connected."})
		}
		names[norm1(n.Label)] = append(names[norm1(n.Label)], n.ID)
	}
	for nm, ids := range names {
		if nm != "" && len(ids) > 1 {
			out = append(out, Finding{Rule: "duplicate-name", Kind: "ask", Component: nm, ElementID: ids, Text: fmt.Sprintf("%q is drawn %d times.", nm, len(ids)), Prompt: fmt.Sprintf("You have %d boxes called %s. Are they separate things or copies of one?", len(ids), nm)})
		}
	}
	for _, e := range b.Edges {
		if e.From == "" || e.To == "" {
			where := "either end"
			if e.From != "" || e.To != "" {
				where = "one end"
			}
			out = append(out, Finding{Rule: "loose-arrow", Kind: "ask", ElementID: []string{e.ID}, Text: "An arrow is not attached at " + where + ".", Prompt: "What does this arrow connect? One end isn't attached to anything."})
		}
	}
	return out
}

func hldChecks(b Board, q Question) []Finding {
	var out []Finding
	needs := append(append([]Need{}, commonHLD...), q.Needs...)
	for _, n := range needs {
		if len(b.matching(n.Any)) == 0 {
			out = append(out, Finding{Rule: "missing-part", Kind: "missing", Component: n.Name, Text: "Nothing on the board looks like this part: " + strings.ToLower(n.Name) + ".",
				Prompt: "Where does " + strings.ToLower(n.Name) + " happen in your design?"})
		}
	}
	g := b.graph()
	clients, stores := b.matching(commonHLD[0].Any), b.matching(commonHLD[2].Any)
	if len(clients) > 0 && len(stores) > 0 {
		var reach map[string]bool
		reach = map[string]bool{}
		for _, c := range clients {
			for id := range reachable(g, c.ID, "") {
				reach[id] = true
			}
		}
		connected := false
		for _, s := range stores {
			if reach[s.ID] {
				connected = true
			}
		}
		if !connected {
			out = append(out, Finding{Rule: "no-path", Kind: "missing", Text: "No path from the client to where data is stored.", Prompt: "Walk me through a request from the client to where the data lives. I can't follow it on the board."})
		} else if f := singlePoints(b, g, clients, stores); len(f) > 0 {
			out = append(out, f...)
		}
	}
	return out
}

// singlePoints finds a component every path from a client to the stores goes through, drawn only once.
func singlePoints(b Board, g map[string]map[string]bool, clients, stores []Node) []Finding {
	var out []Finding
	isEnd := map[string]bool{}
	for _, n := range append(append([]Node{}, clients...), stores...) {
		isEnd[n.ID] = true
	}
	count := map[string]int{}
	for _, n := range b.Nodes {
		count[norm1(n.Label)]++
	}
	for _, n := range b.Nodes {
		if isEnd[n.ID] || n.Label == "" || reReplicated.MatchString(n.Label) || count[norm1(n.Label)] > 1 {
			continue
		}
		cut := true
		for _, c := range clients {
			r := reachable(g, c.ID, n.ID)
			for _, s := range stores {
				if r[s.ID] {
					cut = false
				}
			}
		}
		if cut {
			kind := "risky"
			if reFrontDoor.MatchString(n.Label) {
				kind = "ask" // the front door is usually managed or redundant; asking is enough
			}
			out = append(out, Finding{Rule: "single-point-of-failure", Kind: kind, Component: n.Label, ElementID: []string{n.ID},
				Text:   n.Label + " is on every path from the client to the data and is drawn once.",
				Prompt: "What happens if " + n.Label + " goes down? Every request seems to pass through it."})
		}
	}
	return out
}

func lldChecks(b Board, q Question) []Finding {
	var out []Finding
	for _, en := range q.Entities {
		if len(b.matching(en.Any)) == 0 {
			out = append(out, Finding{Rule: "missing-entity", Kind: "missing", Component: en.Name, Text: "No class looks like this one: " + strings.ToLower(en.Name) + ".", Prompt: "Where is " + strings.ToLower(en.Name) + " in your model?"})
		}
	}
	degree := map[string]int{}
	byID := map[string]Node{}
	for _, n := range b.Nodes {
		byID[n.ID] = n
	}
	hasMembers := false
	for _, n := range b.Nodes {
		if len(n.Members) > 0 {
			hasMembers = true
		}
	}
	// Inheritance: an arrow with a triangle head, or one labelled extends/implements, points from the child to the parent.
	parents := map[string][]string{}
	for _, e := range b.Edges {
		if e.From != "" {
			degree[e.From]++
		}
		if e.To != "" {
			degree[e.To]++
		}
		isInherit := e.EndHead == "triangle" || e.StartHead == "triangle" || regexp.MustCompile(`(?i)\b(extends|inherits|implements|is[- ]a)\b`).MatchString(e.Label)
		if isInherit && e.From != "" && e.To != "" {
			child, parent := e.From, e.To
			if e.StartHead == "triangle" && e.EndHead != "triangle" {
				child, parent = e.To, e.From
			}
			parents[child] = append(parents[child], parent)
		}
		if e.From != "" && e.To != "" && e.Label == "" && e.EndHead == "" && e.StartHead == "" {
			// no head and no words: the meaning isn't drawn or said
			out = append(out, Finding{Rule: "unclear-relationship", Kind: "ask", ElementID: []string{e.ID}, Text: "The line between " + e.FromLabel + " and " + e.ToLabel + " has no arrowhead and no label.",
				Prompt: fmt.Sprintf("What is the relationship between %s and %s?", e.FromLabel, e.ToLabel)})
		}
	}
	for _, n := range b.Nodes {
		if n.Label != "" && degree[n.ID] == 0 && len(b.Nodes) > 1 {
			// reported once by unconnected-box already; as a class it deserves the design wording too
			out = append(out, Finding{Rule: "class-without-relationship", Kind: "ask", Component: n.Label, ElementID: []string{n.ID}, Text: n.Label + " has no relationship to any other class.",
				Prompt: n.Label + " isn't related to any other class. What does it work with?"})
		}
		if hasMembers && n.Label != "" && len(n.Members) == 0 {
			out = append(out, Finding{Rule: "class-without-members", Kind: "ask", Component: n.Label, ElementID: []string{n.ID}, Text: n.Label + " has no fields or methods.",
				Prompt: "What does " + n.Label + " know and what can it do?"})
		}
	}
	if cyc := inheritanceCycle(parents); len(cyc) > 0 {
		names := make([]string, 0, len(cyc))
		for _, id := range cyc {
			names = append(names, name(byID[id]))
		}
		out = append(out, Finding{Rule: "inheritance-cycle", Kind: "error", ElementID: cyc, Component: names[0], Text: "Inheritance goes in a circle: " + strings.Join(names, " -> ") + ".",
			Prompt: "The inheritance arrows form a loop: " + strings.Join(names, " to ") + ". Which one is the parent?"})
	}
	return out
}

func inheritanceCycle(parents map[string][]string) []string {
	const (
		white = 0
		grey  = 1
		black = 2
	)
	color := map[string]int{}
	var path []string
	var found []string
	var visit func(id string) bool
	visit = func(id string) bool {
		color[id] = grey
		path = append(path, id)
		for _, p := range parents[id] {
			switch color[p] {
			case grey:
				for i, v := range path {
					if v == p {
						found = append([]string{}, path[i:]...)
						return true
					}
				}
			case white:
				if visit(p) {
					return true
				}
			}
		}
		path = path[:len(path)-1]
		color[id] = black
		return false
	}
	for id := range parents {
		if color[id] == white && visit(id) {
			return found
		}
	}
	return nil
}

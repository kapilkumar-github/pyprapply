package interview

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Reading a whiteboard (PRD section 5.3). The board is a standard Excalidraw scene, drawn however the person likes. The server reads meaning
// from ordinary labels and attached arrows, never from a special way of drawing, and says plainly what it can't read (freehand strokes,
// arrows that touch nothing) so the interviewer can ask instead of guessing.

const (
	MaxSceneBytes   = 1 << 20 // 1 MB
	MaxSceneElement = 3000
	MaxBoardText    = 8 << 10 // 8 KB per turn
)

type element struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	X           float64  `json:"x"`
	Y           float64  `json:"y"`
	Width       float64  `json:"width"`
	Height      float64  `json:"height"`
	IsDeleted   bool     `json:"isDeleted"`
	Text        string   `json:"text"`
	ContainerID string   `json:"containerId"`
	GroupIDs    []string `json:"groupIds"`
	StartBind   *struct {
		ElementID string `json:"elementId"`
	} `json:"startBinding"`
	EndBind *struct {
		ElementID string `json:"elementId"`
	} `json:"endBinding"`
	StartHead *string      `json:"startArrowhead"`
	EndHead   *string      `json:"endArrowhead"`
	Points    [][2]float64 `json:"points"`
}

var shapeTypes = map[string]bool{"rectangle": true, "ellipse": true, "diamond": true}
var allowedTypes = map[string]bool{"rectangle": true, "ellipse": true, "diamond": true, "arrow": true, "line": true, "text": true, "freedraw": true, "frame": true}

// SanitizeScene validates a scene from the browser and returns what is worth storing: only elements that are not deleted and of a known type,
// no embedded files, within the size limits. It never trusts the browser.
func SanitizeScene(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > MaxSceneBytes {
		return nil, errors.New("scene is empty or too large")
	}
	var in struct {
		Elements []json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, errors.New("scene is not valid")
	}
	if len(in.Elements) > MaxSceneElement {
		return nil, errors.New("scene has too many elements")
	}
	keep := make([]json.RawMessage, 0, len(in.Elements))
	for _, r := range in.Elements {
		var e struct {
			Type      string `json:"type"`
			IsDeleted bool   `json:"isDeleted"`
		}
		if json.Unmarshal(r, &e) != nil || e.IsDeleted || !allowedTypes[e.Type] {
			continue // images, embeds and anything unknown are left out: a picture can't be checked
		}
		keep = append(keep, r)
	}
	out, _ := json.Marshal(map[string]any{"type": "excalidraw", "elements": keep})
	return out, nil
}

// Node is a labelled shape.
type Node struct {
	ID      string
	Label   string
	Shape   string
	Members []string // text grouped with the shape: a class's fields and methods
	X, Y    float64
	W, H    float64
}

// Edge is an arrow.
type Edge struct {
	ID        string
	From, To  string // node ids; empty when the end touches nothing
	FromLabel string
	ToLabel   string
	Label     string
	EndHead   string
	StartHead string
	// Guessed is set when an end was read as connected only because it stops next to a shape.
	Guessed bool
}

type Board struct {
	Nodes    []Node
	Edges    []Edge
	Notes    []string
	Freehand int
	Lines    int // plain lines, which have no direction
}

func head(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ParseBoard reads a scene into components and connections.
func ParseBoard(raw json.RawMessage) (Board, error) {
	var in struct {
		Elements []element `json:"elements"`
	}
	var b Board
	if len(raw) > MaxSceneBytes {
		return b, errors.New("scene is too large")
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return b, err
	}
	var els []element
	for _, e := range in.Elements {
		if !e.IsDeleted && allowedTypes[e.Type] {
			els = append(els, e)
		}
	}
	byID := map[string]element{}
	for _, e := range els {
		byID[e.ID] = e
	}
	labelOf := map[string][]string{} // container id -> its text
	grouped := map[string][]element{}
	used := map[string]bool{}
	for _, e := range els {
		if e.Type != "text" {
			continue
		}
		if e.ContainerID != "" {
			if _, ok := byID[e.ContainerID]; ok {
				labelOf[e.ContainerID] = append(labelOf[e.ContainerID], strings.TrimSpace(e.Text))
				used[e.ID] = true
				continue
			}
		}
		for _, g := range e.GroupIDs {
			grouped[g] = append(grouped[g], e)
		}
	}
	nodeIdx := map[string]int{}
	for _, e := range els {
		if !shapeTypes[e.Type] {
			continue
		}
		n := Node{ID: e.ID, Label: strings.Join(labelOf[e.ID], " "), Shape: e.Type, X: e.X, Y: e.Y, W: e.Width, H: e.Height}
		// Text grouped with a shape belongs to it (a class's members from a converted diagram).
		for _, g := range e.GroupIDs {
			for _, t := range grouped[g] {
				if used[t.ID] {
					continue
				}
				used[t.ID] = true
				for _, line := range strings.Split(t.Text, "\n") {
					if line = strings.TrimSpace(line); line != "" {
						n.Members = append(n.Members, line)
					}
				}
			}
		}
		nodeIdx[e.ID] = len(b.Nodes)
		b.Nodes = append(b.Nodes, n)
	}
	label := func(id string) string {
		if i, ok := nodeIdx[id]; ok {
			return b.Nodes[i].Label
		}
		return ""
	}
	// Where an arrow stops, if it touches nothing: is it right beside a shape?
	near := func(x, y float64) string {
		best, bestD := "", 24.0
		for _, n := range b.Nodes {
			dx := math.Max(0, math.Max(n.X-x, x-(n.X+n.W)))
			dy := math.Max(0, math.Max(n.Y-y, y-(n.Y+n.H)))
			if d := math.Hypot(dx, dy); d < bestD {
				best, bestD = n.ID, d
			}
		}
		return best
	}
	for _, e := range els {
		switch e.Type {
		case "freedraw":
			b.Freehand++
		case "line":
			b.Lines++
		case "arrow":
			ed := Edge{ID: e.ID, Label: strings.Join(labelOf[e.ID], " "), EndHead: head(e.EndHead), StartHead: head(e.StartHead)}
			if e.StartBind != nil {
				ed.From = e.StartBind.ElementID
			}
			if e.EndBind != nil {
				ed.To = e.EndBind.ElementID
			}
			if len(e.Points) >= 2 {
				first, last := e.Points[0], e.Points[len(e.Points)-1]
				if ed.From == "" {
					if id := near(e.X+first[0], e.Y+first[1]); id != "" {
						ed.From, ed.Guessed = id, true
					}
				}
				if ed.To == "" {
					if id := near(e.X+last[0], e.Y+last[1]); id != "" {
						ed.To, ed.Guessed = id, true
					}
				}
			}
			if _, ok := nodeIdx[ed.From]; !ok {
				ed.From = ""
			}
			if _, ok := nodeIdx[ed.To]; !ok {
				ed.To = ""
			}
			ed.FromLabel, ed.ToLabel = label(ed.From), label(ed.To)
			b.Edges = append(b.Edges, ed)
		case "text":
			if !used[e.ID] && strings.TrimSpace(e.Text) != "" {
				b.Notes = append(b.Notes, strings.TrimSpace(e.Text))
			}
		}
	}
	sort.SliceStable(b.Nodes, func(i, j int) bool {
		return b.Nodes[i].Y < b.Nodes[j].Y || (b.Nodes[i].Y == b.Nodes[j].Y && b.Nodes[i].X < b.Nodes[j].X)
	})
	return b, nil
}

func name(n Node) string {
	if n.Label != "" {
		return n.Label
	}
	return "(unlabelled " + n.Shape + ")"
}

// Text is the board as plain text for the interviewer: components, connections, classes with their members, notes, and what could not be read.
func (b Board) Text() string {
	var sb strings.Builder
	byID := map[string]Node{}
	for _, n := range b.Nodes {
		byID[n.ID] = n
	}
	var classes, plain []Node
	for _, n := range b.Nodes {
		if len(n.Members) > 0 {
			classes = append(classes, n)
		} else {
			plain = append(plain, n)
		}
	}
	if len(plain) > 0 {
		sb.WriteString("Components:\n")
		for _, n := range plain {
			fmt.Fprintf(&sb, "- %s\n", name(n))
		}
	}
	if len(classes) > 0 {
		sb.WriteString("Classes:\n")
		for _, n := range classes {
			fmt.Fprintf(&sb, "- %s: %s\n", name(n), strings.Join(n.Members, "; "))
		}
	}
	var conns, loose []string
	for _, e := range b.Edges {
		from, to := e.FromLabel, e.ToLabel
		if e.From != "" && from == "" {
			from = name(byID[e.From])
		}
		if e.To != "" && to == "" {
			to = name(byID[e.To])
		}
		arrow := "->"
		if e.EndHead == "triangle" {
			arrow = "--|>" // inheritance or implementation, if the label doesn't say
		}
		lab := ""
		if e.Label != "" {
			lab = " [" + e.Label + "]"
		}
		guess := ""
		if e.Guessed {
			guess = " (an end only stops beside a shape: read as connected, a guess)"
		}
		switch {
		case e.From != "" && e.To != "":
			conns = append(conns, fmt.Sprintf("- %s %s %s%s%s", from, arrow, to, lab, guess))
		case e.From != "" || e.To != "":
			which := "end"
			known := from
			if e.From == "" {
				which, known = "start", to
			}
			loose = append(loose, fmt.Sprintf("- an arrow at %s%s is not attached at its %s", known, lab, which))
		default:
			loose = append(loose, "- an arrow that touches nothing"+lab)
		}
	}
	if len(conns) > 0 {
		sb.WriteString("Connections:\n" + strings.Join(conns, "\n") + "\n")
	}
	if len(b.Notes) > 0 {
		sb.WriteString("Notes written on the board:\n")
		for _, n := range b.Notes {
			fmt.Fprintf(&sb, "- %s\n", strings.ReplaceAll(n, "\n", " / "))
		}
	}
	var unread []string
	if b.Freehand > 0 {
		unread = append(unread, fmt.Sprintf("%d unlabelled drawing(s) (freehand)", b.Freehand))
	}
	unread = append(unread, loose...)
	if len(unread) > 0 {
		sb.WriteString("Not readable as structure (ask the candidate):\n")
		for _, u := range unread {
			if strings.HasPrefix(u, "- ") {
				sb.WriteString(u + "\n")
			} else {
				sb.WriteString("- " + u + "\n")
			}
		}
	}
	if sb.Len() == 0 {
		return "The board is empty."
	}
	out := sb.String()
	if len(out) > MaxBoardText {
		out = out[:MaxBoardText] + "\n[board text cut]"
	}
	return out
}

package interview

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A tiny scene builder: what Excalidraw writes for labelled boxes and attached arrows.
type scene struct{ els []map[string]any }

func (s *scene) box(id string, x, y float64, label string, groups ...string) *scene {
	e := map[string]any{"id": id, "type": "rectangle", "x": x, "y": y, "width": 120.0, "height": 60.0, "isDeleted": false, "groupIds": groups}
	if label != "" {
		e["boundElements"] = []map[string]string{{"id": id + "-t", "type": "text"}}
		s.els = append(s.els, e, map[string]any{"id": id + "-t", "type": "text", "text": label, "containerId": id, "isDeleted": false})
		return s
	}
	s.els = append(s.els, e)
	return s
}

func (s *scene) arrow(id, from, to, label string, head string) *scene {
	// Far from every box, so an end that isn't bound touches nothing.
	e := map[string]any{"id": id, "type": "arrow", "x": 5000.0, "y": 5000.0, "points": [][2]float64{{0, 0}, {10, 0}}, "isDeleted": false, "endArrowhead": nil}
	if head != "" {
		e["endArrowhead"] = head
	}
	if from != "" {
		e["startBinding"] = map[string]any{"elementId": from}
	}
	if to != "" {
		e["endBinding"] = map[string]any{"elementId": to}
	}
	s.els = append(s.els, e)
	if label != "" {
		s.els = append(s.els, map[string]any{"id": id + "-t", "type": "text", "text": label, "containerId": id, "isDeleted": false})
	}
	return s
}

func (s *scene) raw() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"type": "excalidraw", "elements": s.els})
	return b
}

func (s *scene) board(t *testing.T) Board {
	b, err := ParseBoard(s.raw())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rules(f []Finding) map[string]int {
	m := map[string]int{}
	for _, x := range f {
		m[x.Rule]++
	}
	return m
}

func TestSanitizeSceneKeepsOnlyWhatCanBeChecked(t *testing.T) {
	s := &scene{}
	s.box("a", 0, 0, "API")
	s.els = append(s.els, map[string]any{"id": "gone", "type": "rectangle", "isDeleted": true}, map[string]any{"id": "pic", "type": "image", "fileId": "f1"}, map[string]any{"id": "weird", "type": "embeddable"})
	raw, _ := json.Marshal(map[string]any{"elements": s.els, "files": map[string]any{"f1": map[string]string{"dataURL": "data:image/png;base64,AAAA"}}})
	out, err := SanitizeScene(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "gone") || strings.Contains(string(out), "pic") || strings.Contains(string(out), "files") || strings.Contains(string(out), "weird") || !strings.Contains(string(out), `"id":"a"`) {
		t.Errorf("%s", out)
	}
	if _, err := SanitizeScene(nil); err == nil {
		t.Error("an empty scene must be refused")
	}
	if _, err := SanitizeScene(json.RawMessage(strings.Repeat("x", MaxSceneBytes+1))); err == nil {
		t.Error("a scene over 1 MB must be refused")
	}
	many := make([]map[string]any, MaxSceneElement+1)
	for i := range many {
		many[i] = map[string]any{"id": fmt.Sprint(i), "type": "rectangle"}
	}
	big, _ := json.Marshal(map[string]any{"elements": many})
	if _, err := SanitizeScene(big); err == nil {
		t.Error("too many elements must be refused")
	}
}

func TestParseBoardReadsLabelsConnectionsAndWhatItCannotRead(t *testing.T) {
	s := (&scene{}).box("c", 0, 0, "Client").box("api", 200, 0, "API gateway").box("db", 400, 0, "Postgres").
		arrow("a1", "c", "api", "HTTPS", "arrow").arrow("a2", "api", "db", "", "arrow").arrow("a3", "api", "", "", "arrow")
	s.els = append(s.els, map[string]any{"id": "free", "type": "freedraw", "isDeleted": false}, map[string]any{"id": "note", "type": "text", "text": "10k rps peak", "isDeleted": false})
	b := s.board(t)
	if len(b.Nodes) != 3 || len(b.Edges) != 3 || b.Freehand != 1 || len(b.Notes) != 1 {
		t.Fatalf("%+v", b)
	}
	text := b.Text()
	for _, want := range []string{"- Client -> API gateway [HTTPS]", "- API gateway -> Postgres", "10k rps peak", "an arrow at API gateway is not attached at its end", "1 unlabelled drawing(s)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if got := (Board{}).Text(); got != "The board is empty." {
		t.Error(got)
	}
}

func TestAnArrowEndingBesideAShapeIsReadAsConnectedButMarkedAGuess(t *testing.T) {
	s := (&scene{}).box("a", 0, 0, "Web").box("b", 300, 0, "Queue")
	// An arrow from Web that stops 10 px short of Queue, attached to nothing at its end.
	s.els = append(s.els, map[string]any{"id": "x", "type": "arrow", "x": 120.0, "y": 30.0, "points": [][2]float64{{0, 0}, {170, 0}}, "startBinding": map[string]any{"elementId": "a"}, "endArrowhead": "arrow"})
	b := s.board(t)
	if len(b.Edges) != 1 || b.Edges[0].To != "b" || !b.Edges[0].Guessed {
		t.Fatalf("%+v", b.Edges)
	}
	if !strings.Contains(b.Text(), "a guess") {
		t.Error("a guessed connection must say so")
	}
}

func TestClassMembersFromGroupedText(t *testing.T) {
	s := (&scene{}).box("car", 0, 0, "Vehicle", "g1")
	s.els = append(s.els, map[string]any{"id": "m1", "type": "text", "text": "- plate: string\n- size: Size", "groupIds": []string{"g1"}, "isDeleted": false},
		map[string]any{"id": "m2", "type": "text", "text": "+ park(slot)", "groupIds": []string{"g1"}, "isDeleted": false})
	b := s.board(t)
	if len(b.Nodes) != 1 || len(b.Nodes[0].Members) != 3 || len(b.Notes) != 0 {
		t.Fatalf("%+v notes=%v", b.Nodes, b.Notes)
	}
	if !strings.Contains(b.Text(), "Vehicle: - plate: string; - size: Size; + park(slot)") {
		t.Error(b.Text())
	}
}

func hld(key string) Question { q, _ := QuestionByRef("hld", key); return q }

func TestHLDRulesDoNotPunishAGoodDesignThatLooksUnlikeTheExpectedOne(t *testing.T) {
	// A good design, drawn with other words: edge proxy instead of "load balancer", a key generation service, a KV store, replicated services.
	s := (&scene{}).box("m", 0, 0, "Mobile app").box("edge", 150, 0, "Envoy edge proxy").box("w", 300, 0, "Link service x3").box("k", 300, 100, "Key generation service").
		box("c", 450, 0, "Redis cache").box("d", 450, 100, "DynamoDB").
		arrow("1", "m", "edge", "", "arrow").arrow("2", "edge", "w", "", "arrow").arrow("3", "w", "k", "", "arrow").arrow("4", "w", "c", "", "arrow").arrow("5", "w", "d", "", "arrow")
	for _, f := range Check(s.board(t), "hld", hld("url-shortener")) {
		if f.Kind != "ask" { // a question about the single edge proxy is fair; "missing", "risky" or "error" would be marking it down
			t.Fatalf("a good design was marked down: %+v", f)
		}
	}
}

func TestHLDRulesCatchPlantedFlaws(t *testing.T) {
	q := hld("url-shortener")
	// 1. No data store at all, and no cache or key generation either.
	s := (&scene{}).box("c", 0, 0, "Client").box("s", 150, 0, "Server").arrow("1", "c", "s", "", "arrow")
	got := rules(Check(s.board(t), "hld", q))
	if got["missing-part"] < 3 {
		t.Errorf("a design with no store, cache or key generation: %v", got)
	}
	// 2. A store that nothing connects to.
	s = (&scene{}).box("c", 0, 0, "Client").box("s", 150, 0, "Server").box("d", 300, 0, "Postgres").arrow("1", "c", "s", "", "arrow")
	got = rules(Check(s.board(t), "hld", q))
	if got["no-path"] != 1 || got["unconnected-box"] != 1 {
		t.Errorf("a store with no path from the client: %v", got)
	}
	// 3. One gateway on every path, drawn once: a possible single point of failure, said as a question.
	s = (&scene{}).box("c", 0, 0, "Client").box("g", 150, 0, "Order Service").box("a", 300, 0, "Service A").box("b", 300, 100, "Service B").box("d", 450, 50, "Postgres").
		arrow("1", "c", "g", "", "arrow").arrow("2", "g", "a", "", "arrow").arrow("3", "g", "b", "", "arrow").arrow("4", "a", "d", "", "arrow").arrow("5", "b", "d", "", "arrow")
	f := Check(s.board(t), "hld", q)
	var spof *Finding
	for i := range f {
		if f[i].Rule == "single-point-of-failure" {
			spof = &f[i]
		}
	}
	if spof == nil || spof.Component != "Order Service" || spof.Kind != "risky" || !strings.Contains(spof.Prompt, "goes down") {
		t.Fatalf("want a risky single point of failure on the service: %+v", f)
	}
	// ...but not when it says it is replicated.
	for _, e := range s.els {
		if e["id"] == "g-t" {
			e["text"] = "Order Service (3 replicas)"
		}
	}
	if got := rules(Check(s.board(t), "hld", q)); got["single-point-of-failure"] != 0 {
		t.Errorf("a replicated gateway was flagged: %v", got)
	}
	// 4. Duplicate names and loose arrows are questions.
	s = (&scene{}).box("a", 0, 0, "Cache").box("b", 150, 0, "cache").arrow("1", "a", "", "", "arrow")
	got = rules(Check(s.board(t), "hld", Question{}))
	if got["duplicate-name"] != 1 || got["loose-arrow"] != 1 {
		t.Errorf("%v", got)
	}
}

func TestLLDRules(t *testing.T) {
	q, _ := QuestionByRef("lld", "parking-lot")
	// Missing entities, a class with no relationship, a relationship with no meaning, and an inheritance loop.
	s := (&scene{}).box("v", 0, 0, "Vehicle").box("car", 150, 0, "Car").box("bike", 300, 0, "Bike").box("lot", 0, 150, "ParkingLot").box("x", 300, 150, "Logger").
		arrow("1", "car", "v", "", "triangle").arrow("2", "v", "car", "", "triangle").arrow("3", "bike", "v", "", "triangle").arrow("4", "lot", "v", "", "")
	f := Check(s.board(t), "lld", q)
	got := rules(f)
	if got["inheritance-cycle"] != 1 || got["unclear-relationship"] != 1 || got["class-without-relationship"] != 1 {
		t.Fatalf("%v\n%+v", got, f)
	}
	for _, x := range f {
		if x.Rule == "inheritance-cycle" && x.Kind != "error" {
			t.Error("an inheritance cycle is a real error, not a question")
		}
	}
	missing := 0
	for _, x := range f {
		if x.Rule == "missing-entity" {
			missing++
		}
	}
	if missing < 3 { // no slot, ticket, fee, floor
		t.Errorf("missing entities: %d", missing)
	}
	// A different, sound model: names differ, no inheritance, relationships labelled.
	g := (&scene{}).box("l", 0, 0, "Garage").box("lv", 150, 0, "Level").box("sp", 300, 0, "Bay").box("car", 450, 0, "Car").box("tk", 300, 100, "Receipt").box("pr", 450, 100, "RateCard").
		arrow("1", "l", "lv", "has many", "arrow").arrow("2", "lv", "sp", "has many", "arrow").arrow("3", "sp", "car", "holds", "arrow").arrow("4", "tk", "car", "for", "arrow").arrow("5", "pr", "tk", "prices", "arrow")
	if f := Check(g.board(t), "lld", q); len(f) != 0 {
		t.Fatalf("a sound model with other names was marked down: %+v", f)
	}
}

func TestQuestionPickAvoidsWhatWasSeenAndIsStable(t *testing.T) {
	seen := map[string]bool{}
	for _, q := range hldQuestions[:11] {
		seen[q.Ref] = true
	}
	q, ok := PickQuestion("hld", seen, "any-id")
	if !ok || q.Ref != hldQuestions[11].Ref {
		t.Fatalf("the only unseen question must be picked: %+v", q)
	}
	a, _ := PickQuestion("lld", nil, "same")
	b, _ := PickQuestion("lld", nil, "same")
	if a.Ref != b.Ref {
		t.Error("the pick must be stable for an interview")
	}
	if all := map[string]bool{}; true {
		for _, q := range lldQuestions {
			all[q.Ref] = true
		}
		if q, _ := PickQuestion("lld", all, "x"); q.Ref == "" {
			t.Error("with everything seen it must still pick")
		}
	}
	if _, ok := PickQuestion("hiring_manager", nil, "x"); ok {
		t.Error("only design rounds have a question")
	}
	if len(hldQuestions) != 12 {
		t.Errorf("the 12 prompts must all be here: %d", len(hldQuestions))
	}
	pub := fmt.Sprintf("%+v", hldQuestions[0].Public())
	if strings.Contains(pub, "Hidden") || strings.Contains(pub, "Non-functional") || strings.Contains(pub, "Numbers a good answer") {
		t.Errorf("the public question leaks hidden parts: %s", pub)
	}
}

package feedback

import "testing"

func TestCleanRules(t *testing.T) {
	five, nine := 5, 9
	long := make([]rune, maxBody+1)
	for i := range long {
		long[i] = 'a'
	}
	cases := []struct {
		name  string
		in    input
		field string // expected failing field, "" for valid
	}{
		{"bug ok", input{Kind: "bug", Title: "Crash", Body: "It crashes on save"}, ""},
		{"feature ok", input{Kind: "feature", Title: "Dark mode", Body: "Please add a dark mode"}, ""},
		{"feedback needs no title", input{Kind: "feedback", Body: "Love it so far", Rating: &five}, ""},
		{"bug needs title", input{Kind: "bug", Body: "It crashes on save"}, "title"},
		{"unknown kind", input{Kind: "rant", Title: "x y z", Body: "long enough body"}, "kind"},
		{"short body", input{Kind: "bug", Title: "Crash", Body: "no"}, "body"},
		{"huge body", input{Kind: "bug", Title: "Crash", Body: string(long)}, "body"},
		{"bad rating", input{Kind: "feedback", Body: "long enough body", Rating: &nine}, "rating"},
	}
	for _, c := range cases {
		errs := c.in.clean()
		if c.field == "" && len(errs) != 0 {
			t.Errorf("%s: unexpected errors %v", c.name, errs)
		}
		if c.field != "" && errs[c.field] == "" {
			t.Errorf("%s: want error on %q, got %v", c.name, c.field, errs)
		}
	}
}

func TestCleanKeepsOnlyPagePath(t *testing.T) {
	in := input{Kind: "feedback", Body: "long enough body", Page: "/resumes/abc?token=secret#top"}
	if errs := in.clean(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if in.Page != "/resumes/abc" {
		t.Fatalf("page = %q", in.Page)
	}
	if in.Title != "Feedback" {
		t.Fatalf("title = %q", in.Title)
	}
}

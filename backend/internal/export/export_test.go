package export

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/db"
)

// Needs a disposable Postgres: TEST_DATABASE_URL=postgres://… go test ./internal/export
func setup(t *testing.T) (*pgxpool.Pool, func() string) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Migrate(ctx, url); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, func() string {
		var id string
		if err := pool.QueryRow(ctx, `insert into users (name, email, password_hash) values ('E', $1, 'x') returning id`, fmt.Sprintf("e-%d@example.com", time.Now().UnixNano())).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
}

func seed(t *testing.T, pool *pgxpool.Pool, user, tag string) {
	ctx := context.Background()
	var ws, job string
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `insert into workspaces (user_id, name, target_role) values ($1, $2, 'Engineer') returning id`, user, "ws-"+tag).Scan(&ws))
	must(pool.QueryRow(ctx, `insert into tracked_jobs (user_id, company, title) values ($1, $2, 'Backend') returning id`, user, "co-"+tag).Scan(&job))
	_, err := pool.Exec(ctx, `insert into job_notes (job_id, body) values ($1, $2)`, job, "note-"+tag)
	must(err)
	_, err = pool.Exec(ctx, `insert into user_skills (user_id, key, name) values ($1, $2, $3)`, user, "skill-"+tag, "Skill "+tag)
	must(err)
}

func TestExportHoldsOnlyTheUsersOwnData(t *testing.T) {
	pool, newUser := setup(t)
	a, b := newUser(), newUser()
	seed(t, pool, a, "alpha")
	seed(t, pool, b, "bravo")
	ctx := context.Background()

	out, err := Build(ctx, pool, a)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	text := string(raw)
	for _, want := range []string{"ws-alpha", "co-alpha", "note-alpha", "skill-alpha"} {
		if !contains(text, want) {
			t.Errorf("A's export lacks %q", want)
		}
	}
	for _, bad := range []string{"bravo"} {
		if contains(text, bad) {
			t.Errorf("A's export contains B's data (%q)", bad)
		}
	}
	for _, s := range sections { // every section is present, even when empty
		if _, ok := out[s.name]; !ok {
			t.Errorf("section %s is missing", s.name)
		}
	}
	if has, _ := HasData(ctx, pool, a); !has {
		t.Error("A has data")
	}
	empty := newUser()
	if has, _ := HasData(ctx, pool, empty); has {
		t.Error("a user with nothing must not see the notice")
	}
	e, _ := Build(ctx, pool, empty)
	if raw, _ := json.Marshal(e); contains(string(raw), "alpha") || contains(string(raw), "bravo") {
		t.Error("an empty account's export holds someone's data")
	}
}

func contains(s, sub string) bool { return len(sub) > 0 && indexOf(s, sub) >= 0 }
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

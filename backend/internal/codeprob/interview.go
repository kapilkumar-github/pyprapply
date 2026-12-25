package codeprob

import (
	"context"
	"encoding/json"
	"errors"
)

// DSAProblem is a checked stdin/stdout problem with everything an interview needs. Never sent to a browser as it is: the hidden tests and any
// reference solution stay on the server.
type DSAProblem struct {
	ID         string
	Title      string
	Difficulty string
	Statement  string
	Tests      []Test
}

// LoadDSA reads one server-side stdin/stdout problem.
func LoadDSA(ctx context.Context, db DB, id string) (DSAProblem, error) {
	var p DSAProblem
	var tests []byte
	err := db.QueryRow(ctx, `select id, title, difficulty, statement, tests from code_problems
		where id = $1 and kind = $2 and language = $3 and runner = $4`, id, KindDSA, LangStdio, RunnerServer).Scan(&p.ID, &p.Title, &p.Difficulty, &p.Statement, &tests)
	if err != nil {
		if isNotFound(err) {
			return p, errors.New("problem not found")
		}
		return p, err
	}
	if err := json.Unmarshal(tests, &p.Tests); err != nil {
		return p, err
	}
	return p, nil
}

// DSAIDs lists the ids of problems with one of the difficulties, for choosing one.
func DSAIDs(ctx context.Context, db DB, difficulties []string) ([]string, error) {
	rows, err := db.Query(ctx, `select id from code_problems where kind = $1 and language = $2 and runner = $3 and difficulty = any($4) order by id`,
		KindDSA, LangStdio, RunnerServer, difficulties)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PublicTests are the tests a person may see (the visible ones), and how many are hidden.
func (p DSAProblem) PublicTests() (visible []Test, hidden int) {
	return publicTests(LangStdio, p.Tests)
}

// Stored turns the problem into what Judge takes.
func (p DSAProblem) Stored() Stored {
	return Stored{Runner: RunnerServer, Language: LangStdio, Tests: p.Tests}
}

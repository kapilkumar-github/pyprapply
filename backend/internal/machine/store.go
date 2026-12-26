// Package machine holds the bank of multi-stage machine coding problems that interview rounds draw from, and judges code against their stages.
package machine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pypr/backend/internal/codeprob"
)

type DB = codeprob.DB

var Categories = []string{"utility", "backend", "app"}

func isNotFound(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02")
}

type Criterion struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Stage is one step of a problem. Learners see its requirements once the earlier stages are cleared.
type Stage struct {
	N            int             `json:"n"`
	Title        string          `json:"title"`
	Requirements string          `json:"requirements"`
	Hints        []string        `json:"hints"`
	Tests        []codeprob.Test `json:"tests"`
}

// Problem is a stored problem, solutions and test code included. Never sent to a learner as is: see view.
type Problem struct {
	ID              string
	Slug            string
	Category        string
	Title           string
	Difficulty      string
	Summary         string
	Statement       string
	Requirements    []string
	Evaluation      []Criterion
	Followups       []string
	Starter         map[string]string
	Prelude         string
	Stages          []Stage
	Solutions       map[string]string
	DurationMinutes int
}

func loadProblem(ctx context.Context, db DB, id string) (Problem, error) {
	var p Problem
	var req, eval, fol, starter, stages, sol []byte
	err := db.QueryRow(ctx,
		`select id, slug, category, title, difficulty, summary, statement, requirements, evaluation, followups, starter, prelude, stages, solutions, duration_minutes
		 from mc_problems where id = $1`, id).
		Scan(&p.ID, &p.Slug, &p.Category, &p.Title, &p.Difficulty, &p.Summary, &p.Statement, &req, &eval, &fol, &starter, &p.Prelude, &stages, &sol, &p.DurationMinutes)
	if err != nil {
		return p, err
	}
	for _, x := range []struct {
		raw []byte
		dst any
	}{{req, &p.Requirements}, {eval, &p.Evaluation}, {fol, &p.Followups}, {starter, &p.Starter}, {stages, &p.Stages}, {sol, &p.Solutions}} {
		if err := json.Unmarshal(x.raw, x.dst); err != nil {
			return p, err
		}
	}
	return p, nil
}

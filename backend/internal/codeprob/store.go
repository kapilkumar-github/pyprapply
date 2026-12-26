// Package codeprob holds the bank of coding problems (machine coding and DSA) that interview rounds draw from, and judges code against them.
package codeprob

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB is the part of a pgx pool or transaction this package uses.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const (
	KindMachine = "machine_coding"
	KindDSA     = "dsa"

	RunnerBrowser = "browser"
	RunnerServer  = "server"
	// LangStdio marks a problem that reads stdin and prints stdout, in any language the runner offers.
	LangStdio = "stdio"
)

func isNotFound(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02")
}

// Test is one check. Browser and harness problems use Code (the body of an async function); stdio problems use Input and Expected.
type Test struct {
	Name     string `json:"name"`
	Code     string `json:"code,omitempty"`
	Input    string `json:"input,omitempty"`
	Expected string `json:"expected,omitempty"`
	Hidden   bool   `json:"hidden"`
}

type Files map[string]string

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/joho/godotenv"

	"pypr/backend/internal/config"
	"pypr/backend/internal/db"
)

// runBanks counts the problems an interview could draw from (PRD section 4.2), by round and difficulty. It only reads.
func runBanks(args []string) error {
	flag.NewFlagSet("banks", flag.ExitOnError).Parse(args)
	_ = godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	type row struct {
		source, language, difficulty string
		n                            int
	}
	var rows []row
	for _, q := range []struct{ source, sql string }{
		{"DSA (code_problems, kind=dsa)", `select language, difficulty, count(*) from app.code_problems where kind = 'dsa' group by 1, 2`},
		{"Machine coding and LLD (mc_problems)", `select language, difficulty, count(*) from app.mc_problems group by 1, 2`},
	} {
		r, err := pool.Query(ctx, q.sql)
		if err != nil {
			return fmt.Errorf("%s: %w", q.source, err)
		}
		for r.Next() {
			x := row{source: q.source}
			if err := r.Scan(&x.language, &x.difficulty, &x.n); err != nil {
				r.Close()
				return err
			}
			rows = append(rows, x)
		}
		r.Close()
		if err := r.Err(); err != nil {
			return err
		}
	}
	fmt.Println("| Bank | Language | Difficulty | Problems |")
	fmt.Println("|---|---|---|---|")
	for _, x := range rows {
		fmt.Printf("| %s | %s | %s | %d |\n", x.source, x.language, x.difficulty, x.n)
	}
	if len(rows) == 0 {
		fmt.Println("| (none) | | | 0 |")
	}
	fmt.Println("\nHLD prompts live in web/components/design/prompts.ts (12 in the repository); they are not in the database.")
	return nil
}

package machine

import (
	"context"

	"pypr/backend/internal/runner"
)

// Exports for the interview package. An interview's machine coding round uses the same staged problems and the same judge as practice, but
// its own sessions and storage: it doesn't touch workspaces.

// LoadProblem reads a stored problem, solutions and test code included. Never send it to a browser as it is.
func LoadProblem(ctx context.Context, db DB, id string) (Problem, error) {
	return loadProblem(ctx, db, id)
}

// ProblemIDs lists problem ids with one of the difficulties.
func ProblemIDs(ctx context.Context, db DB, difficulties []string) ([]string, error) {
	rows, err := db.Query(ctx, `select id from mc_problems where difficulty = any($1) order by id`, difficulties)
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

// JudgeStage runs source against the tests of stages 1 to stage. Without submit only the visible tests run. The result has no hidden detail.
func JudgeStage(ctx context.Context, r runner.Runner, p Problem, stage int, source string, submit bool) (JudgeResult, error) {
	return judge(ctx, r, p, stage, source, submit)
}

// StageOf finds stage n of a problem.
func StageOf(p Problem, n int) (Stage, bool) { return stageOf(p, n) }

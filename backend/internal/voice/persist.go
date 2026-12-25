package voice

import (
	"context"
	"encoding/json"

	"pypr/backend/internal/interview"
)

// CallStore is what the server needs from the interview store.
type CallStore interface {
	RedeemTicket(ctx context.Context, ticket string) (interview.Redeemed, error)
	LoadCall(ctx context.Context, userID, id string) (interview.Call, error)
	AppendTurn(ctx context.Context, userID, id string, t interview.Turn) error
	SaveArtifact(ctx context.Context, userID, id, tool string, version int, content json.RawMessage) error
	AppendEvents(ctx context.Context, userID, id string, e []interview.Event) error
	SaveUsed(ctx context.Context, userID, id string, seconds int) error
	EndCall(ctx context.Context, userID, id string, seconds int, reason string) error
	AddUsage(ctx context.Context, userID, id, purpose, model string, promptTokens, completionTokens int, costUSD float64, durationMS int) error
	Runs(ctx context.Context, userID, id string) ([]interview.Run, error)
}

// persistFor binds a store to one user and one interview, so a call can only write to its own.
type persistFor struct {
	s        CallStore
	user, id string
}

func (p persistFor) AppendTurn(ctx context.Context, t interview.Turn) error {
	return p.s.AppendTurn(ctx, p.user, p.id, t)
}
func (p persistFor) SaveArtifact(ctx context.Context, tool string, v int, c json.RawMessage) error {
	return p.s.SaveArtifact(ctx, p.user, p.id, tool, v, c)
}
func (p persistFor) AppendEvents(ctx context.Context, e []interview.Event) error {
	return p.s.AppendEvents(ctx, p.user, p.id, e)
}
func (p persistFor) SaveUsed(ctx context.Context, sec int) error {
	return p.s.SaveUsed(ctx, p.user, p.id, sec)
}
func (p persistFor) EndCall(ctx context.Context, sec int, reason string) error {
	return p.s.EndCall(ctx, p.user, p.id, sec, reason)
}
func (p persistFor) AddUsage(ctx context.Context, model string, pt, ct int, cost float64, ms int) error {
	return p.s.AddUsage(ctx, p.user, p.id, "reply", model, pt, ct, cost, ms)
}
func (p persistFor) Runs(ctx context.Context) ([]interview.Run, error) {
	return p.s.Runs(ctx, p.user, p.id)
}

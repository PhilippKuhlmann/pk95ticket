// Package routine does what is due by the clock: tickets of maintenance plans, warnings about response
// times, waking tickets that rested, and forgetting what the AI was told.
package routine

import (
	"context"
	"log/slog"
	"time"

	"pk95ticket/internal/store"
)

// Run looks every minute until ctx ends.
func Run(ctx context.Context, st *store.Store) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		Step(ctx, st)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Step does what is due now. One failure does not keep the other from its work.
func Step(ctx context.Context, st *store.Store) {
	if n, err := st.RunPlans(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: plans", "error", err)
	} else if n > 0 {
		slog.Info("routine: tickets of maintenance plans", "count", n)
	}
	if err := st.WarnResponses(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: response times", "error", err)
	}
	if err := st.WakeTickets(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: tickets that rest", "error", err)
	}
	if err := st.Follow(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: tickets that wait for others", "error", err)
	}
	if err := st.EmptyTrash(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: trash", "error", err)
	}
	if err := st.DropAITexts(ctx); err != nil && ctx.Err() == nil {
		slog.Error("routine: texts of the AI", "error", err)
	}
}

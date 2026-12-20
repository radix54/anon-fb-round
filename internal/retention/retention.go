// Package retention runs round-service's daily retention job (NFR2): rounds
// past retention_until lose their ring and pk_E. tally-worker purges the
// published items on its own schedule.
package retention

import (
	"context"
	"log/slog"
	"time"
)

// Every is how often the job runs: once a day.
const Every = 24 * time.Hour

// Run calls purge at once and then every interval until ctx ends. Running at
// start means a service that restarts more often than daily still purges. A
// failed run is logged and tried again at the next tick: a database outage
// delays the purge but never stops the service.
func Run(ctx context.Context, every time.Duration, purge func(context.Context) (int64, error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if n, err := purge(ctx); err != nil {
			slog.Error("retention purge failed", "err", err)
		} else {
			slog.Info("retention purge done", "rounds", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Command anon-fb-round creates rounds, serves the open one to Participants and
// each result to the Evaluator who created the round (SR7). It migrates the
// rounds schema, starts the purge of expired rounds, then serves HTTP on ADDR.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/radix54/anon-fb-round/internal/api"
	"github.com/radix54/anon-fb-round/internal/config"
	"github.com/radix54/anon-fb-round/internal/store"
	"github.com/radix54/anon-fb-round/migrations"
	"github.com/radix54/anon-fb-service/db"
	"github.com/radix54/anon-fb-service/httpx"
	"github.com/radix54/anon-fb-service/logx"
	"github.com/radix54/anon-fb-service/migrate"
	"github.com/radix54/anon-fb-service/poll"
	"github.com/radix54/authkit"
)

// purgeEvery is how often expired rounds are deleted (NFR2). It is also done at
// every start.
const purgeEvery = time.Hour

func main() {
	slog.SetDefault(logx.New(os.Stdout, "addr", "migrations", "step", "err", "rounds"))
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// run starts the service and returns when it stops.
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := db.Open(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	n, err := migrate.Up(ctx, pool, "rounds", migrations.Files)
	if err != nil {
		return err
	}
	slog.Info("schema migrated", "migrations", n)

	st := store.New(pool)
	go poll.Loop(ctx, purgeEvery, "retention purge", st.Purge)

	mux := http.NewServeMux()
	rules := api.Rules{
		RMin: cfg.RMin, RMax: cfg.RMax, Threshold: cfg.Threshold,
		MinRoundSpan: cfg.MinRoundSpan, MaxRoundSpan: config.MaxRoundSpan,
	}
	api.Register(mux, st, rules, time.Now, authkit.NewVerifier(ctx, cfg.OIDC))
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	slog.Info("listening", "addr", cfg.Addr)
	return httpx.Serve(ctx, ln, mux, slog.NewLogLogger(slog.Default().Handler(), slog.LevelError))
}

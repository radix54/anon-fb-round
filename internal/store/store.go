// Package store is round-service's PostgreSQL side. As round_svc it owns
// rounds.rounds, counts enrollment.public_keys when a round is created, reads
// submissions.published_feedback for results, and deletes expired rounds
// (NFR2). anon-fb's integration tests run it against a real database.
package store

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	protocol "github.com/radix54/anon-fb-protocol"
	"github.com/radix54/anon-fb-round/internal/api"
	"github.com/radix54/anon-fb-service/db"
)

// roundColumns are the columns of a round, in the order scanRound reads them.
// An open round past closes_at reads as closing, as in rounds.public_rounds.
const roundColumns = `rid, evaluator_sub, opens_at, closes_at, pk_e, pk_e_hash, ring, t,
	CASE WHEN state = 'open' AND closes_at <= now() THEN 'closing' ELSE state::text END`

// Store implements api.Store on a connection pool.
type Store struct {
	pool *pgxpool.Pool
}

var _ api.Store = (*Store)(nil)

// New returns a Store that uses pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Enrolled implements api.Store.
func (s *Store) Enrolled(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, "SELECT count(*) FROM enrollment.public_keys").Scan(&n)
	return n, err
}

// Create implements api.Store. The exclusion constraint rounds_no_overlap
// turns an overlapping interval into api.ErrOverlap. state and ring take their
// defaults: scheduled and empty.
func (s *Store) Create(ctx context.Context, r api.Round, rMin, rMax int) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO rounds.rounds (rid, evaluator_sub, opens_at, closes_at, pk_e, pk_e_hash, t, r_min, r_max)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		r.ID, r.EvaluatorSub, r.OpensAt, r.ClosesAt, r.EvaluatorKey, r.EvaluatorKeyHash, r.Threshold, rMin, rMax)
	if db.SQLState(err) == db.ExclusionViolation {
		return api.ErrOverlap
	}
	return err
}

// List implements api.Store.
func (s *Store) List(ctx context.Context, evaluatorSub string) ([]api.Round, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+roundColumns+" FROM rounds.rounds WHERE evaluator_sub = $1 ORDER BY opens_at DESC", evaluatorSub)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRound)
}

// Open implements api.Store. A round counts as open from tally-worker's
// opening until closes_at by the database clock, the clock submission-service
// also checks.
func (s *Store) Open(ctx context.Context) (api.Round, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+roundColumns+" FROM rounds.rounds WHERE state = 'open' AND now() < closes_at LIMIT 1")
	if err != nil {
		return api.Round{}, err
	}
	return oneRound(rows)
}

// Get implements api.Store.
func (s *Store) Get(ctx context.Context, rid uuid.UUID) (api.Round, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+roundColumns+" FROM rounds.rounds WHERE rid = $1", rid)
	if err != nil {
		return api.Round{}, err
	}
	return oneRound(rows)
}

// Items implements api.Store: the rows tally-worker published, by position.
func (s *Store) Items(ctx context.Context, rid uuid.UUID) ([]protocol.Item, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT c, sigma, receipt FROM submissions.published_feedback WHERE rid = $1 ORDER BY pos", rid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (protocol.Item, error) {
		var it protocol.Item
		err := row.Scan(&it.Envelope, &it.Signature, &it.Receipt)
		return it, err
	})
}

// Purge deletes every round past retention_until, then runs VACUUM so the
// deleted rows leave the table file (NFR2). A round with published items waits
// until tally-worker, which finds them through the round, has deleted them.
// The VACUUM runs even when nothing was deleted, so a run that failed between
// the two statements is finished by the next one.
func (s *Store) Purge(ctx context.Context) error {
	// tally-worker creates that table. Before it does, no round has ended.
	var ready bool
	if err := s.pool.QueryRow(ctx,
		"SELECT to_regclass('submissions.published_feedback') IS NOT NULL").Scan(&ready); err != nil || !ready {
		return err
	}
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM rounds.rounds AS r WHERE retention_until <= now()
		 AND NOT EXISTS (SELECT 1 FROM submissions.published_feedback AS f WHERE f.rid = r.rid)`)
	if err != nil {
		return err
	}
	if n := tag.RowsAffected(); n > 0 {
		slog.Info("expired rounds deleted", "rounds", n)
	}
	_, err = s.pool.Exec(ctx, "VACUUM rounds.rounds")
	return err
}

// scanRound reads one row of roundColumns.
func scanRound(row pgx.CollectableRow) (api.Round, error) {
	var r api.Round
	err := row.Scan(&r.ID, &r.EvaluatorSub, &r.OpensAt, &r.ClosesAt, &r.EvaluatorKey, &r.EvaluatorKeyHash,
		&r.Ring, &r.Threshold, &r.State)
	return r, err
}

// oneRound reads the single round in rows, or returns api.ErrNotFound.
func oneRound(rows pgx.Rows) (api.Round, error) {
	r, err := pgx.CollectExactlyOneRow(rows, scanRound)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Round{}, api.ErrNotFound
	}
	return r, err
}

// Package store is round-service's PostgreSQL side. As round_svc it owns
// rounds.rounds, reads enrollment.public_keys for the ring snapshot (D12) and
// submissions.published_feedback for results, and runs the retention purge
// (NFR2). anon-fb's integration tests run it against a real database.
package store

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	protocol "github.com/radix54/anon-fb-protocol"
	"github.com/radix54/anon-fb-round/internal/api"
	"github.com/radix54/anon-fb-service/db"
)

// roundColumns are the columns of a round, in the order scanRound reads them.
// state is an enum; as text it scans into a string.
const roundColumns = "rid, evaluator_sub, opens_at, closes_at, pk_e, pk_e_hash, ring, state::text"

// Store implements api.Store on a connection pool.
type Store struct {
	pool *pgxpool.Pool
}

var _ api.Store = (*Store)(nil)

// New returns a Store that uses pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// PublicKeys implements api.Store.
func (s *Store) PublicKeys(ctx context.Context) ([][]byte, error) {
	rows, err := s.pool.Query(ctx, "SELECT pk FROM enrollment.public_keys")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[[]byte])
}

// Create implements api.Store. The exclusion constraint rounds_no_overlap
// turns an overlapping interval into api.ErrOverlap. state takes its default,
// scheduled.
func (s *Store) Create(ctx context.Context, r api.Round) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO rounds.rounds (rid, evaluator_sub, opens_at, closes_at, pk_e, pk_e_hash, ring)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		r.ID, r.EvaluatorSub, r.OpensAt, r.ClosesAt, r.EvaluatorKey, r.EvaluatorKeyHash, r.Ring)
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

// Purge empties the ring and pk_E of every round past retention_until, then
// runs VACUUM on rounds.rounds so the old row versions leave the table
// (NFR2). The VACUUM runs even when nothing was emptied, so a run that failed
// between the two statements is finished by the next one. Purge returns how
// many rounds it emptied.
func (s *Store) Purge(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE rounds.rounds SET ring = '', pk_e = ''
		 WHERE retention_until <= now() AND (octet_length(ring) > 0 OR octet_length(pk_e) > 0)`)
	if err != nil {
		return 0, err
	}
	if _, err := s.pool.Exec(ctx, "VACUUM rounds.rounds"); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// scanRound reads one row of roundColumns.
func scanRound(row pgx.CollectableRow) (api.Round, error) {
	var r api.Round
	err := row.Scan(&r.ID, &r.EvaluatorSub, &r.OpensAt, &r.ClosesAt, &r.EvaluatorKey, &r.EvaluatorKeyHash, &r.Ring, &r.State)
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

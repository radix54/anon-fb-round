// Package api serves round-service's routes: creating a round, the open round
// for Participants, and each Evaluator's own rounds and results (SR7, FR5).
package api

import (
	"context"
	"crypto/mlkem"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	protocol "github.com/radix54/anon-fb-protocol"
	"github.com/radix54/anon-fb-service/httpx"
	"github.com/radix54/authkit"
	lrs "github.com/radix54/crypto-lrs"
	"github.com/radix54/crypto-lrs/lsag"
)

// bodyLimit caps a create request. Its largest member, pk_E, is 2092 base64
// characters.
const bodyLimit = 16 << 10

// The round states this service writes or acts on. tally-worker moves a round
// through open and closing to published or discarded.
const (
	StateScheduled = "scheduled"
	StatePublished = "published"
)

var (
	// ErrOverlap means the round's interval overlaps another round's.
	ErrOverlap = errors.New("api: the round overlaps another round")
	// ErrNotFound means no round matches.
	ErrNotFound = errors.New("api: no such round")
)

// Round is one row of rounds.rounds. Ring is the ring in its lrs encoding, and
// empty until tally-worker opens the round. Threshold is the round's own t.
type Round struct {
	ID               uuid.UUID
	EvaluatorSub     string
	OpensAt          time.Time
	ClosesAt         time.Time
	EvaluatorKey     []byte
	EvaluatorKeyHash []byte
	Ring             []byte
	Threshold        int
	State            string
}

// Store is the database side of the handlers.
type Store interface {
	// Enrolled returns how many Participants are enrolled.
	Enrolled(ctx context.Context) (int, error)
	// Create stores a new round with the bounds of its ring, or returns
	// ErrOverlap.
	Create(ctx context.Context, r Round, rMin, rMax int) error
	// List returns one Evaluator's rounds, newest opens_at first.
	List(ctx context.Context, evaluatorSub string) ([]Round, error)
	// Open returns the round that is open now, or ErrNotFound.
	Open(ctx context.Context) (Round, error)
	// Get returns one round, or ErrNotFound.
	Get(ctx context.Context, rid uuid.UUID) (Round, error)
	// Items returns a published round's items in their published order.
	Items(ctx context.Context, rid uuid.UUID) ([]protocol.Item, error)
}

// Rules are what a new round gets and must respect. A round keeps the RMin,
// RMax and Threshold it was created with.
type Rules struct {
	RMin         int           // the smallest ring a round may have, at least Threshold
	RMax         int           // the largest ring a round may have
	Threshold    int           // t
	MinRoundSpan time.Duration // the shortest round, from the later of opens_at and now
	MaxRoundSpan time.Duration // the longest one, measured the same way
}

// handler holds what the routes share. now is the clock of the span rules.
type handler struct {
	store Store
	rules Rules
	now   func() time.Time
}

// Register adds the service's routes to mux. now is the clock the span
// rules read, and v checks bearer tokens.
func Register(mux *http.ServeMux, store Store, rules Rules, now func() time.Time, v authkit.Verifier) {
	h := &handler{store: store, rules: rules, now: now}
	evaluator := authkit.RequireRole(v, authkit.RoleEvaluator)
	participant := authkit.RequireRole(v, authkit.RoleParticipant)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("POST /api/rounds/v1/rounds", evaluator(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/rounds/v1/rounds", evaluator(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/rounds/v1/rounds/open", participant(http.HandlerFunc(h.open)))
	mux.Handle("GET /api/rounds/v1/rounds/{rid}/result", evaluator(http.HandlerFunc(h.result)))
}

// create checks a new round and stores it with a fresh rid and today's rules.
// The ring is fixed when the round opens, but too few or too many enrolled
// Participants are refused here already, while the Evaluator is looking.
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, _ := authkit.FromContext(ctx)
	var req protocol.CreateRoundRequest
	if err := httpx.DecodeJSON(w, r, bodyLimit, &req); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	if req.OpensAt.IsZero() || req.ClosesAt.IsZero() {
		httpx.WriteError(w, http.StatusBadRequest, protocol.CodeBadRequest, "opens_at and closes_at are required")
		return
	}
	// PostgreSQL keeps microseconds: cut the rest here, so the answer below
	// matches every later read of the row.
	opensAt := req.OpensAt.UTC().Truncate(time.Microsecond)
	closesAt := req.ClosesAt.UTC().Truncate(time.Microsecond)
	lasts := span(opensAt, closesAt, h.now())
	if lasts < h.rules.MinRoundSpan {
		httpx.WriteError(w, http.StatusUnprocessableEntity, protocol.CodeRoundTooShort,
			"the round must last at least the minimum span from now or from opens_at")
		return
	}
	if lasts > h.rules.MaxRoundSpan {
		httpx.WriteError(w, http.StatusUnprocessableEntity, protocol.CodeRoundTooLong,
			"the round must last at most the maximum span from now or from opens_at")
		return
	}
	if _, err := mlkem.NewEncapsulationKey1024(req.EvaluatorKey); err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, protocol.CodeInvalidKey,
			"pk_e is not an ML-KEM-1024 encapsulation key")
		return
	}
	enrolled, err := h.store.Enrolled(ctx)
	if err != nil {
		internal(w, "count participants", err)
		return
	}
	if enrolled < h.rules.RMin {
		httpx.WriteError(w, http.StatusUnprocessableEntity, protocol.CodeRingTooSmall,
			"too few enrolled participants for a round")
		return
	}
	if enrolled > h.rules.RMax {
		httpx.WriteError(w, http.StatusUnprocessableEntity, protocol.CodeRingTooLarge,
			"too many enrolled participants for one round")
		return
	}
	hash := protocol.PKEHash(req.EvaluatorKey)
	round := Round{
		ID:               uuid.NewV4(),
		EvaluatorSub:     claims.Subject,
		OpensAt:          opensAt,
		ClosesAt:         closesAt,
		EvaluatorKey:     req.EvaluatorKey,
		EvaluatorKeyHash: hash[:],
		Threshold:        h.rules.Threshold,
		State:            StateScheduled,
	}
	if err := h.store.Create(ctx, round, h.rules.RMin, h.rules.RMax); err != nil {
		if errors.Is(err, ErrOverlap) {
			httpx.WriteError(w, http.StatusConflict, protocol.CodeRoundOverlap, "another round overlaps this interval")
			return
		}
		internal(w, "store round", err)
		return
	}
	h.writeRound(w, http.StatusCreated, round)
}

// list returns the caller's rounds, newest opens_at first.
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, _ := authkit.FromContext(ctx)
	rounds, err := h.store.List(ctx, claims.Subject)
	if err != nil {
		internal(w, "list rounds", err)
		return
	}
	out := make([]protocol.RoundInfo, 0, len(rounds))
	for _, round := range rounds {
		info, err := roundInfo(round)
		if err != nil {
			internal(w, "decode ring", err)
			return
		}
		out = append(out, info)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// open returns the single open round with its ring, or 404.
func (h *handler) open(w http.ResponseWriter, r *http.Request) {
	round, err := h.store.Open(r.Context())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, protocol.CodeNotFound, "no round is open")
			return
		}
		internal(w, "read open round", err)
		return
	}
	h.writeRound(w, http.StatusOK, round)
}

// result returns a round to the Evaluator who created it (SR7). Items are
// present only once the round is published; a discarded round shows only its
// state, never how many items or signers it had (FR5).
func (h *handler) result(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, _ := authkit.FromContext(ctx)
	rid, ok := httpx.ParseUUID(r.PathValue("rid"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, protocol.CodeBadRequest, "rid is not a UUID")
		return
	}
	round, err := h.store.Get(ctx, rid)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, protocol.CodeNotFound, "no such round")
			return
		}
		internal(w, "read round", err)
		return
	}
	if round.EvaluatorSub != claims.Subject {
		httpx.WriteError(w, http.StatusForbidden, protocol.CodeForbidden, "the round belongs to another Evaluator")
		return
	}
	var items []protocol.Item
	if round.State == StatePublished {
		if items, err = h.store.Items(ctx, rid); err != nil {
			internal(w, "read items", err)
			return
		}
	}
	info, err := roundInfo(round)
	if err != nil {
		internal(w, "decode ring", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, protocol.RoundResult{Round: info, Threshold: round.Threshold, Items: items})
}

// writeRound answers with round in its wire form.
func (h *handler) writeRound(w http.ResponseWriter, status int, round Round) {
	info, err := roundInfo(round)
	if err != nil {
		internal(w, "decode ring", err)
		return
	}
	httpx.WriteJSON(w, status, info)
}

// span returns how long a round from opensAt to closesAt takes submissions. A
// round may open in the past, which means at once, so it counts from the later
// of opensAt and now.
func span(opensAt, closesAt, now time.Time) time.Duration {
	if now.After(opensAt) {
		return closesAt.Sub(now)
	}
	return closesAt.Sub(opensAt)
}

// roundInfo converts a stored round to its wire form. The stored ring must be
// canonical; an empty one, before the round opens, becomes an empty list.
func roundInfo(round Round) (protocol.RoundInfo, error) {
	keys := [][]byte{}
	if len(round.Ring) > 0 {
		ring, err := lrs.DecodeRing(round.Ring, lsag.PublicKeySize)
		if err != nil {
			return protocol.RoundInfo{}, err
		}
		keys = make([][]byte, ring.Len())
		for i := range keys {
			keys[i] = ring.Key(i)
		}
	}
	return protocol.RoundInfo{
		RoundID:          round.ID.String(),
		OpensAt:          round.OpensAt.UTC(),
		ClosesAt:         round.ClosesAt.UTC(),
		EvaluatorKey:     round.EvaluatorKey,
		EvaluatorKeyHash: round.EvaluatorKeyHash,
		Ring:             keys,
		State:            round.State,
	}, nil
}

// internal logs a failed step, without the caller's identity, and answers 500.
func internal(w http.ResponseWriter, step string, err error) {
	slog.Error("request failed", "step", step, "err", err)
	httpx.InternalError(w)
}

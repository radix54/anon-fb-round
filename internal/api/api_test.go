package api

import (
	"bytes"
	"context"
	"crypto/mlkem"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	protocol "github.com/radix54/anon-fb-protocol"
	"github.com/radix54/authkit"
	lrs "github.com/radix54/crypto-lrs"
	"github.com/radix54/crypto-lrs/lsag"
)

// fakeVerifier accepts the tokens in its map and nothing else.
type fakeVerifier map[string]*authkit.Claims

func (v fakeVerifier) Verify(_ context.Context, raw string) (*authkit.Claims, error) {
	if c, ok := v[raw]; ok {
		return c, nil
	}
	return nil, authkit.ErrUnauthenticated
}

// fakeStore keeps rounds in memory. Like the rounds_no_overlap constraint it
// refuses a round whose [opens_at, closes_at) meets another's. err, if set,
// fails every call.
type fakeStore struct {
	keys   [][]byte
	rounds []Round
	items  map[uuid.UUID][]protocol.Item
	err    error
}

func (s *fakeStore) PublicKeys(context.Context) ([][]byte, error) { return s.keys, s.err }

func (s *fakeStore) Create(_ context.Context, r Round) error {
	if s.err != nil {
		return s.err
	}
	for _, o := range s.rounds {
		if r.OpensAt.Before(o.ClosesAt) && o.OpensAt.Before(r.ClosesAt) {
			return ErrOverlap
		}
	}
	s.rounds = append(s.rounds, r)
	return nil
}

func (s *fakeStore) List(_ context.Context, sub string) ([]Round, error) {
	if s.err != nil {
		return nil, s.err
	}
	var out []Round
	for _, r := range s.rounds {
		if r.EvaluatorSub == sub {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Round) int { return b.OpensAt.Compare(a.OpensAt) })
	return out, nil
}

func (s *fakeStore) Open(context.Context) (Round, error) {
	if s.err != nil {
		return Round{}, s.err
	}
	for _, r := range s.rounds {
		if r.State == "open" {
			return r, nil
		}
	}
	return Round{}, ErrNotFound
}

func (s *fakeStore) Get(_ context.Context, rid uuid.UUID) (Round, error) {
	if s.err != nil {
		return Round{}, s.err
	}
	for _, r := range s.rounds {
		if r.ID == rid {
			return r, nil
		}
	}
	return Round{}, ErrNotFound
}

func (s *fakeStore) Items(_ context.Context, rid uuid.UUID) ([]protocol.Item, error) {
	return s.items[rid], s.err
}

// setState changes a stored round's state, as tally-worker would.
func (s *fakeStore) setState(rid string, state string) {
	for i := range s.rounds {
		if s.rounds[i].ID.String() == rid {
			s.rounds[i].State = state
		}
	}
}

// now is the test clock.
var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// defaults are the D16 rules: R_MIN = 10, t = 3, MIN_ROUND_SPAN = 24 h, and
// the default R_MAX = 1000.
var defaults = Rules{RMin: 10, RMax: 1000, Threshold: 3, MinRoundSpan: 24 * time.Hour}

// testService is the service under test: its routes and store.
type testService struct {
	mux   *http.ServeMux
	store *fakeStore
}

// token returns an unsigned JWT-shaped test token for name. Its header names
// EdDSA, so it passes authkit's algorithm check; the fake verifier then decides
// who it is. Real token checks are tested in authkit.
func token(name string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + enc([]byte(name)) + ".c2ln"
}

// newService returns a service under rules whose store holds keys. alice is a
// Participant; eve and mallory are Evaluators.
func newService(keys [][]byte, rules Rules) *testService {
	v := fakeVerifier{
		token("alice"):   {Subject: "alice", Roles: []string{authkit.RoleParticipant}},
		token("eve"):     {Subject: "eve", Roles: []string{authkit.RoleEvaluator}},
		token("mallory"): {Subject: "mallory", Roles: []string{authkit.RoleEvaluator}},
	}
	s := &testService{mux: http.NewServeMux(), store: &fakeStore{keys: keys, items: map[uuid.UUID][]protocol.Item{}}}
	Register(s.mux, s.store, rules, func() time.Time { return now }, v)
	return s
}

// enrolledKeys returns n fresh LSAG public keys.
func enrolledKeys(t testing.TB, n int) [][]byte {
	t.Helper()
	keys := make([][]byte, n)
	for i := range keys {
		pk, _, err := lsag.Scheme{}.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = pk
	}
	return keys
}

// evaluatorKey returns a fresh ML-KEM-1024 encapsulation key.
func evaluatorKey(t testing.TB) []byte {
	t.Helper()
	dk, err := mlkem.GenerateKey1024()
	if err != nil {
		t.Fatal(err)
	}
	return dk.EncapsulationKey().Bytes()
}

// createBody encodes a create request.
func createBody(t testing.TB, opensAt, closesAt time.Time, pkE []byte) []byte {
	t.Helper()
	b, err := json.Marshal(protocol.CreateRoundRequest{OpensAt: opensAt, ClosesAt: closesAt, EvaluatorKey: pkE})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// do sends a request with body, with the test token of user unless user is
// empty, and returns the recorder.
func (s *testService) do(method, path, user string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+token(user))
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec
}

// create posts a round for user from opensAt to closesAt with a fresh pk_E.
func (s *testService) create(t testing.TB, user string, opensAt, closesAt time.Time) *httptest.ResponseRecorder {
	t.Helper()
	return s.do(http.MethodPost, "/api/rounds/v1/rounds", user, createBody(t, opensAt, closesAt, evaluatorKey(t)))
}

// mustCreate creates a round for user and returns it.
func (s *testService) mustCreate(t *testing.T, user string, opensAt, closesAt time.Time) protocol.RoundInfo {
	t.Helper()
	rec := s.create(t, user, opensAt, closesAt)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body %s", rec.Code, rec.Body)
	}
	var info protocol.RoundInfo
	decodeBody(t, rec, &info)
	return info
}

// decodeBody decodes a JSON response body into v.
func decodeBody(t testing.TB, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
}

// errorCode returns the code of an APIError response.
func errorCode(t testing.TB, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var e protocol.APIError
	decodeBody(t, rec, &e)
	return e.Code
}

// wantError checks that rec is an APIError with status and code.
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, status, rec.Body)
	}
	if got := errorCode(t, rec); got != code {
		t.Fatalf("code = %q, want %q", got, code)
	}
}

// resultPath is the result route of rid.
func resultPath(rid string) string { return "/api/rounds/v1/rounds/" + rid + "/result" }

func TestHealthz(t *testing.T) {
	s := newService(nil, defaults)
	if rec := s.do(http.MethodGet, "/healthz", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestCreateRound(t *testing.T) {
	keys := enrolledKeys(t, 12)
	s := newService(append(keys, keys[3]), defaults) // a duplicate is dropped
	pkE := evaluatorKey(t)
	opensAt, closesAt := now.Add(time.Hour), now.Add(49*time.Hour)
	rec := s.do(http.MethodPost, "/api/rounds/v1/rounds", "eve", createBody(t, opensAt, closesAt, pkE))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var info protocol.RoundInfo
	decodeBody(t, rec, &info)

	rid, err := uuid.Parse(info.RoundID)
	if err != nil || rid.String() != info.RoundID {
		t.Fatalf("rid %q is not a canonical UUID", info.RoundID)
	}
	if rid[6]>>4 != 4 || rid[8]>>6 != 0b10 {
		t.Fatalf("rid %s is not a version 4 UUID (D25)", rid)
	}
	hash := protocol.PKEHash(pkE)
	if info.State != StateScheduled || !bytes.Equal(info.EvaluatorKey, pkE) || !bytes.Equal(info.EvaluatorKeyHash, hash[:]) ||
		!info.OpensAt.Equal(opensAt) || !info.ClosesAt.Equal(closesAt) {
		t.Fatalf("info = %+v", info)
	}
	want, err := lrs.NewRing(keys, lsag.PublicKeySize)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Ring) != 12 || want.Len() != 12 {
		t.Fatalf("ring has %d keys, want 12", len(info.Ring))
	}
	for i, k := range info.Ring {
		if !bytes.Equal(k, want.Key(i)) {
			t.Fatalf("ring[%d] is not the canonical order", i)
		}
	}
	stored := s.store.rounds[0]
	if stored.ID != rid || stored.EvaluatorSub != "eve" || !bytes.Equal(stored.Ring, want.Encode()) {
		t.Fatalf("stored = %+v", stored)
	}

	// Every round draws its own rid.
	next := s.mustCreate(t, "eve", closesAt, closesAt.Add(48*time.Hour))
	if next.RoundID == info.RoundID {
		t.Fatal("two rounds share a rid")
	}
}

func TestCreateKeepsMicroseconds(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	opensAt := now.Add(time.Hour + 123456789*time.Nanosecond)
	info := s.mustCreate(t, "eve", opensAt, opensAt.Add(48*time.Hour))
	if want := opensAt.Truncate(time.Microsecond); !info.OpensAt.Equal(want) {
		t.Fatalf("opens_at = %v, want %v", info.OpensAt, want)
	}
}

func TestCreateFreezesTheRing(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	s.store.keys = append(s.store.keys, enrolledKeys(t, 1)...) // a later enrollment
	s.store.setState(info.RoundID, "open")
	rec := s.do(http.MethodGet, "/api/rounds/v1/rounds/open", "alice", nil)
	var open protocol.RoundInfo
	decodeBody(t, rec, &open)
	if len(open.Ring) != 10 {
		t.Fatalf("ring has %d keys after a later enrollment, want 10 (D12)", len(open.Ring))
	}
}

func TestCreateRefusesShortSpan(t *testing.T) {
	day := 24 * time.Hour
	for _, tc := range []struct {
		name              string
		opensAt, closesAt time.Time
		ok                bool
	}{
		{"exactly the span", now.Add(time.Hour), now.Add(time.Hour + day), true},
		{"one microsecond short", now.Add(time.Hour), now.Add(time.Hour + day - time.Microsecond), false},
		{"opens in the past, span from now", now.Add(-2 * day), now.Add(day), true},
		{"opens in the past, too short from now", now.Add(-2 * day), now.Add(day - time.Second), false},
		{"closes before it opens", now.Add(2 * day), now.Add(day), false},
		{"closed already", now.Add(-3 * day), now.Add(-day), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newService(enrolledKeys(t, 10), defaults)
			rec := s.create(t, "eve", tc.opensAt, tc.closesAt)
			if tc.ok {
				if rec.Code != http.StatusCreated {
					t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
				}
				return
			}
			wantError(t, rec, http.StatusUnprocessableEntity, protocol.CodeRoundTooShort)
			if len(s.store.rounds) != 0 {
				t.Fatal("a refused round was stored")
			}
		})
	}
}

func TestCreateRefusesBadKey(t *testing.T) {
	dk768, err := mlkem.GenerateKey768()
	if err != nil {
		t.Fatal(err)
	}
	good := evaluatorKey(t)
	for _, tc := range []struct {
		name string
		pkE  []byte
	}{
		{"missing", nil},
		{"one byte short", good[:len(good)-1]},
		{"one byte long", append(bytes.Clone(good), 0)},
		{"coefficients not reduced mod q", bytes.Repeat([]byte{0xff}, protocol.EvaluatorKeySize)},
		{"an ML-KEM-768 key", dk768.EncapsulationKey().Bytes()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newService(enrolledKeys(t, 10), defaults)
			rec := s.do(http.MethodPost, "/api/rounds/v1/rounds", "eve", createBody(t, now, now.Add(48*time.Hour), tc.pkE))
			wantError(t, rec, http.StatusUnprocessableEntity, protocol.CodeInvalidKey)
		})
	}
}

func TestCreateRefusesSmallRing(t *testing.T) {
	ten := enrolledKeys(t, 10)
	for _, tc := range []struct {
		name  string
		keys  [][]byte
		rules Rules
		ok    bool
	}{
		{"no one enrolled", nil, defaults, false},
		{"R_MIN - 1", ten[:9], defaults, false},
		{"R_MIN", ten, defaults, true},
		{"duplicates do not count", append(ten[:9:9], ten[0]), defaults, false},
		{"at least R_MIN but below t", ten[:4], Rules{RMin: 2, RMax: 10, Threshold: 5, MinRoundSpan: time.Hour}, false},
		{"exactly t", ten[:5], Rules{RMin: 2, RMax: 10, Threshold: 5, MinRoundSpan: time.Hour}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newService(tc.keys, tc.rules)
			rec := s.create(t, "eve", now, now.Add(48*time.Hour))
			if tc.ok {
				if rec.Code != http.StatusCreated {
					t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
				}
				return
			}
			wantError(t, rec, http.StatusUnprocessableEntity, protocol.CodeRingTooSmall)
		})
	}
}

// TestCreateRefusesLargeRing checks R_MAX: a ring one member above it is
// refused with ring_too_large, one of exactly R_MAX members is accepted.
func TestCreateRefusesLargeRing(t *testing.T) {
	eleven := enrolledKeys(t, 11)
	rules := Rules{RMin: 10, RMax: 10, Threshold: 3, MinRoundSpan: 24 * time.Hour}

	s := newService(eleven, rules)
	rec := s.create(t, "eve", now, now.Add(48*time.Hour))
	wantError(t, rec, http.StatusUnprocessableEntity, protocol.CodeRingTooLarge)
	if len(s.store.rounds) != 0 {
		t.Fatal("a refused round was stored")
	}

	s = newService(eleven[:10], rules)
	if rec := s.create(t, "eve", now, now.Add(48*time.Hour)); rec.Code != http.StatusCreated {
		t.Fatalf("a ring of exactly R_MAX: status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestCreateRefusesOverlap(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	rec := s.create(t, "mallory", now.Add(47*time.Hour), now.Add(96*time.Hour))
	wantError(t, rec, http.StatusConflict, protocol.CodeRoundOverlap)
}

func TestCreateRefusesBadBody(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	valid := string(createBody(t, now, now.Add(48*time.Hour), evaluatorKey(t)))
	for _, tc := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"not JSON", "{", http.StatusBadRequest, protocol.CodeBadRequest},
		{"unknown member", strings.Replace(valid, "{", `{"t":5,`, 1), http.StatusBadRequest, protocol.CodeBadRequest},
		{"member in other case", strings.Replace(valid, "opens_at", "Opens_At", 1), http.StatusBadRequest, protocol.CodeBadRequest},
		{"no times", `{"pk_e":""}`, http.StatusBadRequest, protocol.CodeBadRequest},
		{"no closes_at", `{"opens_at":"2026-12-21T00:00:00Z"}`, http.StatusBadRequest, protocol.CodeBadRequest},
		{"two values", valid + valid, http.StatusBadRequest, protocol.CodeBadRequest},
		{"over 16 KiB", `{"pk_e":"` + strings.Repeat("A", 16<<10) + `"}`, http.StatusRequestEntityTooLarge, protocol.CodeInvalidSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := s.do(http.MethodPost, "/api/rounds/v1/rounds", "eve", []byte(tc.body))
			wantError(t, rec, tc.status, tc.code)
		})
	}
	if len(s.store.rounds) != 0 {
		t.Fatal("a refused round was stored")
	}
}

func TestRoutesNeedTheirRoles(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	for _, tc := range []struct {
		method, path, user string
		status             int
	}{
		{http.MethodPost, "/api/rounds/v1/rounds", "", http.StatusUnauthorized},
		{http.MethodPost, "/api/rounds/v1/rounds", "alice", http.StatusForbidden},
		{http.MethodGet, "/api/rounds/v1/rounds", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/rounds/v1/rounds", "alice", http.StatusForbidden},
		{http.MethodGet, "/api/rounds/v1/rounds/open", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/rounds/v1/rounds/open", "eve", http.StatusForbidden},
		{http.MethodGet, resultPath(info.RoundID), "", http.StatusUnauthorized},
		{http.MethodGet, resultPath(info.RoundID), "alice", http.StatusForbidden},
	} {
		var body []byte
		if tc.method == http.MethodPost {
			body = createBody(t, now.Add(96*time.Hour), now.Add(200*time.Hour), evaluatorKey(t))
		}
		if rec := s.do(tc.method, tc.path, tc.user, body); rec.Code != tc.status {
			t.Errorf("%s %s as %q: status = %d, want %d", tc.method, tc.path, tc.user, rec.Code, tc.status)
		}
	}
	if len(s.store.rounds) != 1 {
		t.Fatal("a refused caller created a round")
	}
}

func TestListShowsOnlyOwnRounds(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	day := 24 * time.Hour
	first := s.mustCreate(t, "eve", now, now.Add(2*day))
	other := s.mustCreate(t, "mallory", now.Add(2*day), now.Add(4*day))
	second := s.mustCreate(t, "eve", now.Add(4*day), now.Add(6*day))

	rec := s.do(http.MethodGet, "/api/rounds/v1/rounds", "eve", nil)
	var list []protocol.RoundInfo
	decodeBody(t, rec, &list)
	if len(list) != 2 || list[0].RoundID != second.RoundID || list[1].RoundID != first.RoundID {
		t.Fatalf("eve's list = %v, want [%s %s]", ids(list), second.RoundID, first.RoundID)
	}
	rec = s.do(http.MethodGet, "/api/rounds/v1/rounds", "mallory", nil)
	decodeBody(t, rec, &list)
	if len(list) != 1 || list[0].RoundID != other.RoundID {
		t.Fatalf("mallory's list = %v", ids(list))
	}
}

func TestListEmptyIsAnArray(t *testing.T) {
	s := newService(nil, defaults)
	rec := s.do(http.MethodGet, "/api/rounds/v1/rounds", "eve", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
	}
}

// ids returns the rids of list.
func ids(list []protocol.RoundInfo) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = r.RoundID
	}
	return out
}

func TestOpenRound(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	wantError(t, s.do(http.MethodGet, "/api/rounds/v1/rounds/open", "alice", nil), http.StatusNotFound, protocol.CodeNotFound)

	s.store.setState(info.RoundID, "open")
	rec := s.do(http.MethodGet, "/api/rounds/v1/rounds/open", "alice", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var open protocol.RoundInfo
	decodeBody(t, rec, &open)
	if open.RoundID != info.RoundID || open.State != "open" || len(open.Ring) != 10 ||
		!bytes.Equal(open.EvaluatorKeyHash, info.EvaluatorKeyHash) {
		t.Fatalf("open = %+v", open)
	}
}

func TestResultOfPublishedRound(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	rid := uuid.MustParse(info.RoundID)
	items := []protocol.Item{
		{Envelope: []byte("c1"), Signature: []byte("s1"), Receipt: []byte("r1")},
		{Envelope: []byte("c2"), Signature: []byte("s2"), Receipt: []byte("r2")},
	}
	s.store.items[rid] = items
	s.store.setState(info.RoundID, StatePublished)

	rec := s.do(http.MethodGet, resultPath(info.RoundID), "eve", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var res protocol.RoundResult
	decodeBody(t, rec, &res)
	if res.Round.RoundID != info.RoundID || res.Round.State != StatePublished || res.Threshold != 3 || len(res.Round.Ring) != 10 {
		t.Fatalf("result = %+v", res.Round)
	}
	if len(res.Items) != 2 || !bytes.Equal(res.Items[0].Envelope, []byte("c1")) || !bytes.Equal(res.Items[1].Receipt, []byte("r2")) {
		t.Fatalf("items = %+v, want the published order", res.Items)
	}
}

func TestResultIsOwnerOnly(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	s.store.items[uuid.MustParse(info.RoundID)] = []protocol.Item{{Envelope: []byte("c")}}
	s.store.setState(info.RoundID, StatePublished)
	rec := s.do(http.MethodGet, resultPath(info.RoundID), "mallory", nil)
	wantError(t, rec, http.StatusForbidden, protocol.CodeForbidden) // SR7
	if strings.Contains(rec.Body.String(), "items") {
		t.Fatal("a refused result carries items")
	}
}

func TestResultWithoutItems(t *testing.T) {
	for _, state := range []string{"scheduled", "open", "closing", "discarded"} {
		t.Run(state, func(t *testing.T) {
			s := newService(enrolledKeys(t, 10), defaults)
			info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
			// Rows that should not be shown, whatever the store holds.
			s.store.items[uuid.MustParse(info.RoundID)] = []protocol.Item{{Envelope: []byte("c")}}
			s.store.setState(info.RoundID, state)
			rec := s.do(http.MethodGet, resultPath(info.RoundID), "eve", nil)
			var res protocol.RoundResult
			decodeBody(t, rec, &res)
			if rec.Code != http.StatusOK || res.Round.State != state || len(res.Items) != 0 || res.Threshold != 3 {
				t.Fatalf("status %d, result %+v", rec.Code, res)
			}
			if !strings.Contains(rec.Body.String(), `"items":[]`) {
				t.Fatalf("body %s: items is not an empty array", rec.Body)
			}
		})
	}
}

func TestResultRefusesBadRoundID(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	for _, rid := range []string{"x", strings.ToUpper(info.RoundID), "{" + info.RoundID + "}", strings.ReplaceAll(info.RoundID, "-", "")} {
		wantError(t, s.do(http.MethodGet, resultPath(rid), "eve", nil), http.StatusBadRequest, protocol.CodeBadRequest)
	}
	wantError(t, s.do(http.MethodGet, resultPath(uuid.NewV4().String()), "eve", nil), http.StatusNotFound, protocol.CodeNotFound)
}

func TestRoundPastRetention(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	s.store.setState(info.RoundID, StatePublished)
	s.store.rounds[0].Ring = []byte{} // as the retention purge leaves it
	s.store.rounds[0].EvaluatorKey = []byte{}
	rec := s.do(http.MethodGet, resultPath(info.RoundID), "eve", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"ring":[]`) || !strings.Contains(body, `"pk_e":""`) {
		t.Fatalf("body %s", body)
	}
}

func TestCorruptRingIsAnError(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	s.store.rounds[0].Ring = []byte{0, 0, 0, 1, 7}
	if rec := s.do(http.MethodGet, resultPath(info.RoundID), "eve", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("result: status = %d", rec.Code)
	}
	if rec := s.do(http.MethodGet, "/api/rounds/v1/rounds", "eve", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("list: status = %d", rec.Code)
	}
	s.store.setState(info.RoundID, "open")
	if rec := s.do(http.MethodGet, "/api/rounds/v1/rounds/open", "alice", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("open: status = %d", rec.Code)
	}
}

func TestStoreFailures(t *testing.T) {
	s := newService(enrolledKeys(t, 10), defaults)
	info := s.mustCreate(t, "eve", now, now.Add(48*time.Hour))
	s.store.err = errors.New("database down")
	for _, tc := range []struct{ method, path, user string }{
		{http.MethodPost, "/api/rounds/v1/rounds", "eve"},
		{http.MethodGet, "/api/rounds/v1/rounds", "eve"},
		{http.MethodGet, "/api/rounds/v1/rounds/open", "alice"},
		{http.MethodGet, resultPath(info.RoundID), "eve"},
	} {
		var body []byte
		if tc.method == http.MethodPost {
			body = createBody(t, now.Add(96*time.Hour), now.Add(200*time.Hour), evaluatorKey(t))
		}
		rec := s.do(tc.method, tc.path, tc.user, body)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "database") {
			t.Errorf("%s %s: status %d, body %q", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

func TestLongEnough(t *testing.T) {
	h := time.Hour
	for _, tc := range []struct {
		opensAt, closesAt time.Time
		want              bool
	}{
		{now, now.Add(h), true},
		{now, now.Add(h - 1), false},
		{now.Add(h), now.Add(2 * h), true},
		{now.Add(-h), now.Add(h), true},
		{now.Add(-h), now.Add(h - 1), false},
		{now.Add(h), now, false},
	} {
		if got := longEnough(tc.opensAt, tc.closesAt, now, h); got != tc.want {
			t.Errorf("longEnough(%v, %v) = %v", tc.opensAt.Sub(now), tc.closesAt.Sub(now), got)
		}
	}
}

// FuzzCreateRound posts arbitrary bodies. Whatever arrives, the answer is a
// success or one of the documented refusals, never a server error, and a
// success describes a well-formed round.
func FuzzCreateRound(f *testing.F) {
	keys := enrolledKeys(f, 10)
	pkE := evaluatorKey(f)
	f.Add(createBody(f, now, now.Add(48*time.Hour), pkE))
	f.Add(createBody(f, now, now.Add(time.Hour), pkE))
	f.Add(createBody(f, now, now.Add(48*time.Hour), pkE[:100]))
	f.Add([]byte(`{"opens_at":"2026-12-21T00:00:00Z","closes_at":"2026-12-23T00:00:00+01:00","pk_e":""}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		s := newService(keys, defaults)
		rec := s.do(http.MethodPost, "/api/rounds/v1/rounds", "eve", body)
		switch rec.Code {
		case http.StatusCreated:
			var info protocol.RoundInfo
			decodeBody(t, rec, &info)
			rid, err := uuid.Parse(info.RoundID)
			if err != nil || rid.String() != info.RoundID || len(info.Ring) != 10 || info.State != StateScheduled ||
				!longEnough(info.OpensAt, info.ClosesAt, now, defaults.MinRoundSpan) {
				t.Fatalf("created %+v", info)
			}
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
			errorCode(t, rec)
		default:
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
		}
	})
}

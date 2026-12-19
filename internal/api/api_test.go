package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/radix54/anon-fb-round/internal/config"
)

func TestHealthz(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, config.Config{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
}

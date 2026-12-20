// Package api registers the service's HTTP routes.
package api

import (
	"encoding/json"
	"net/http"

	"github.com/radix54/anon-fb-round/internal/config"
)

// Register adds every route of the service to mux.
func Register(mux *http.ServeMux, cfg config.Config) {
	_ = cfg
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/rounds/v1/rounds", notImplemented)              // evaluator role: the caller's rounds
	mux.HandleFunc("POST /api/rounds/v1/rounds", notImplemented)             // evaluator role: create a round, draw rid (D25)
	mux.HandleFunc("GET /api/rounds/v1/rounds/open", notImplemented)         // participant role: the open round and its ring (D24)
	mux.HandleFunc("GET /api/rounds/v1/rounds/{rid}/result", notImplemented) // owning evaluator only: published batch or discarded state
}

// notImplemented answers 501 with the protocol's error shape.
func notImplemented(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": "not_implemented", "message": "not implemented yet"})
}

package config

import (
	"testing"
	"time"
)

// envOf returns a getenv function backed by m.
func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// required holds the settings that have no default.
func required() map[string]string {
	return map[string]string{"DB_USER": "round_svc", "DB_PASSWORD_FILE": "/run/secrets/db_password"} //nolint:gosec // a file path, not a password
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(envOf(required()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.DB.Host != "postgres" || c.DB.Name != "apocm" || c.DB.User != "round_svc" ||
		c.OIDC.Audience != "apocm-api" || c.OIDC.Issuer != "https://auth.localhost/realms/apocm" {
		t.Fatalf("config = %+v", c)
	}
	if c.RMin != 10 || c.Threshold != 3 || c.MinRoundSpan != 24*time.Hour || c.RMax != 1000 || c.SubmitMaxBytes != 64000 {
		t.Fatalf("rules = %d, %d, %v, %d, %d", c.RMin, c.Threshold, c.MinRoundSpan, c.RMax, c.SubmitMaxBytes)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := required()
	for k, v := range map[string]string{
		"ADDR": ":9000", "DB_HOST": "db", "DB_NAME": "x", "OIDC_ISSUER": "https://i",
		"OIDC_AUDIENCE": "a", "OIDC_JWKS_URL": "http://k", "R_MIN": "25", "T": "5", "MIN_ROUND_SPAN": "48h",
		"R_MAX": "2000", "SUBMIT_MAX_BYTES": "100000",
	} {
		m[k] = v
	}
	c, err := load(envOf(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":9000" || c.DB.Host != "db" || c.DB.Name != "x" || c.OIDC.Issuer != "https://i" ||
		c.OIDC.Audience != "a" || c.OIDC.JWKSURL != "http://k" {
		t.Fatalf("config = %+v", c)
	}
	if c.RMin != 25 || c.Threshold != 5 || c.MinRoundSpan != 48*time.Hour || c.RMax != 2000 || c.SubmitMaxBytes != 100000 {
		t.Fatalf("rules = %d, %d, %v, %d, %d", c.RMin, c.Threshold, c.MinRoundSpan, c.RMax, c.SubmitMaxBytes)
	}
}

func TestLoadRequires(t *testing.T) {
	if _, err := load(envOf(map[string]string{"DB_PASSWORD_FILE": "/p"})); err == nil {
		t.Error("missing DB_USER accepted")
	}
	if _, err := load(envOf(map[string]string{"DB_USER": "u"})); err == nil {
		t.Error("missing DB_PASSWORD_FILE accepted")
	}
}

func TestLoadRejectsBadNumbers(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"R_MIN", "0"}, {"R_MIN", "-3"}, {"R_MIN", "ten"}, {"R_MIN", "1.5"},
		{"T", "0"}, {"T", "x"}, {"R_MAX", "0"}, {"R_MAX", "x"}, {"SUBMIT_MAX_BYTES", "0"}, {"SUBMIT_MAX_BYTES", "64KB"},
		{"MIN_ROUND_SPAN", "0s"}, {"MIN_ROUND_SPAN", "-1h"}, {"MIN_ROUND_SPAN", "24"}, {"MIN_ROUND_SPAN", "1d"},
	} {
		m := required()
		m[tc.key] = tc.value
		if _, err := load(envOf(m)); err == nil {
			t.Errorf("%s=%q accepted", tc.key, tc.value)
		}
	}
}

// TestLoadRefusesWeakRules checks every floor, ceiling and cross-check: a
// configuration below the security standard must not start.
func TestLoadRefusesWeakRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  map[string]string
	}{
		{"T below 3", map[string]string{"T": "2"}},
		{"R_MIN below 10", map[string]string{"R_MIN": "9"}},
		{"R_MIN below T", map[string]string{"T": "12", "R_MIN": "11"}},
		{"R_MAX below R_MIN", map[string]string{"R_MIN": "20", "R_MAX": "19"}},
		{"R_MAX above 5000", map[string]string{"R_MAX": "5001", "SUBMIT_MAX_BYTES": "1000000"}},
		{"MIN_ROUND_SPAN below 24h", map[string]string{"MIN_ROUND_SPAN": "23h59m"}},
		{"MIN_ROUND_SPAN above 90 days", map[string]string{"MIN_ROUND_SPAN": "2160h1m"}},
		{"R_MAX does not fit the body limit", map[string]string{"R_MAX": "1383"}},
		{"body limit too small for R_MAX", map[string]string{"SUBMIT_MAX_BYTES": "47682"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := required()
			for k, v := range tc.set {
				m[k] = v
			}
			if _, err := load(envOf(m)); err == nil {
				t.Errorf("%v accepted", tc.set)
			}
		})
	}
}

// TestLoadAcceptsEdges checks that each floor and ceiling is itself allowed.
func TestLoadAcceptsEdges(t *testing.T) {
	for _, set := range []map[string]string{
		{"T": "3", "R_MIN": "10", "R_MAX": "10", "MIN_ROUND_SPAN": "24h"},
		{"T": "10", "R_MIN": "10"},
		{"R_MAX": "1382"},
		{"MIN_ROUND_SPAN": "2160h"},
		{"SUBMIT_MAX_BYTES": "47683"},
		{"R_MAX": "5000", "SUBMIT_MAX_BYTES": "218351"},
	} {
		m := required()
		for k, v := range set {
			m[k] = v
		}
		if _, err := load(envOf(m)); err != nil {
			t.Errorf("%v refused: %v", set, err)
		}
	}
}

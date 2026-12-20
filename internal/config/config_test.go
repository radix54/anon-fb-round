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
	// D16: R_MIN = 10, t = 3, MIN_ROUND_SPAN = 24 h.
	if c.RMin != 10 || c.Threshold != 3 || c.MinRoundSpan != 24*time.Hour {
		t.Fatalf("rules = %d, %d, %v", c.RMin, c.Threshold, c.MinRoundSpan)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := required()
	for k, v := range map[string]string{
		"ADDR": ":9000", "DB_HOST": "db", "DB_NAME": "x", "OIDC_ISSUER": "https://i",
		"OIDC_AUDIENCE": "a", "OIDC_JWKS_URL": "http://k", "R_MIN": "25", "T": "5", "MIN_ROUND_SPAN": "90m",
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
	if c.RMin != 25 || c.Threshold != 5 || c.MinRoundSpan != 90*time.Minute {
		t.Fatalf("rules = %d, %d, %v", c.RMin, c.Threshold, c.MinRoundSpan)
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
		{"T", "0"}, {"T", "x"},
		{"MIN_ROUND_SPAN", "0s"}, {"MIN_ROUND_SPAN", "-1h"}, {"MIN_ROUND_SPAN", "24"}, {"MIN_ROUND_SPAN", "1d"},
	} {
		m := required()
		m[tc.key] = tc.value
		if _, err := load(envOf(m)); err == nil {
			t.Errorf("%s=%q accepted", tc.key, tc.value)
		}
	}
}

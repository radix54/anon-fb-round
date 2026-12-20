// Package config reads the service configuration from the environment.
// Secrets are never passed as values: only paths to Docker secret files.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/radix54/anon-fb-service/db"
	"github.com/radix54/authkit"
)

// Config is the service configuration.
type Config struct {
	Addr         string         // listen address
	DB           db.Config      // the database and the round_svc role
	OIDC         authkit.Config // token issuer, audience and signing keys
	RMin         int            // R_MIN, the smallest ring a round may have (D6, D16)
	Threshold    int            // T, the t of every round (D23); must equal tally's
	MinRoundSpan time.Duration  // MIN_ROUND_SPAN, the shortest round (D16)
}

// Load reads the configuration from the process environment and checks it.
func Load() (Config, error) { return load(os.Getenv) }

// load reads the configuration through getenv; an empty value means unset.
// The numbers are parsed here, so a bad value stops the service at start.
func load(getenv func(string) string) (Config, error) {
	env := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	c := Config{
		Addr: env("ADDR", ":8080"),
		DB: db.Config{
			Host:         env("DB_HOST", "postgres"),
			Name:         env("DB_NAME", "apocm"),
			User:         env("DB_USER", ""),
			PasswordFile: env("DB_PASSWORD_FILE", ""),
		},
		OIDC: authkit.Config{
			Issuer:   env("OIDC_ISSUER", "https://auth.localhost/realms/apocm"),
			Audience: env("OIDC_AUDIENCE", "apocm-api"),
			JWKSURL:  env("OIDC_JWKS_URL", "http://keycloak:8080/realms/apocm/protocol/openid-connect/certs"),
		},
	}
	if c.DB.User == "" {
		return Config{}, errors.New("config: DB_USER is required")
	}
	if c.DB.PasswordFile == "" {
		return Config{}, errors.New("config: DB_PASSWORD_FILE is required")
	}
	var err error
	if c.RMin, err = positiveInt("R_MIN", env("R_MIN", "10")); err != nil {
		return Config{}, err
	}
	if c.Threshold, err = positiveInt("T", env("T", "3")); err != nil {
		return Config{}, err
	}
	if c.MinRoundSpan, err = positiveDuration("MIN_ROUND_SPAN", env("MIN_ROUND_SPAN", "24h")); err != nil {
		return Config{}, err
	}
	return c, nil
}

// positiveInt parses value, the setting named key, as a decimal integer of at
// least 1.
func positiveInt(key, value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("config: %s must be a positive integer", key)
	}
	return n, nil
}

// positiveDuration parses value, the setting named key, as a Go duration
// above zero, such as 24h or 90m.
func positiveDuration(key, value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive duration such as 24h", key)
	}
	return d, nil
}

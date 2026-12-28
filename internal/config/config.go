// Package config reads the service configuration from the environment.
// Secrets are never passed as values: only paths to Docker secret files.
//
// Every round setting may be made stricter than its default,
// never weaker: Load refuses a configuration below the floors, so a service
// set up below the security standard does not start.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	protocol "github.com/radix54/anon-fb-protocol"
	"github.com/radix54/anon-fb-service/db"
	"github.com/radix54/authkit"
)

// The floors and ceilings of the round settings.
const (
	MinThreshold    = 3              // T may not go below 3
	MinRMin         = 10             // R_MIN may not go below 10, the value compiled into the Participant app
	MaxRMax         = 5000           // R_MAX may not go above 5000 members
	MinMinRoundSpan = 24 * time.Hour // MIN_ROUND_SPAN may not go below 24 h
	// MaxRoundSpan is the longest round, 90 days. It is not a setting: it
	// limits the harm of a mistyped date, since no round can be canceled and
	// nobody can enroll or leave while one is open (A1).
	MaxRoundSpan = 90 * 24 * time.Hour
)

// Config is the service configuration.
type Config struct {
	Addr           string         // listen address
	DB             db.Config      // the database and the round_svc role
	OIDC           authkit.Config // token issuer, audience and signing keys
	RMin           int            // R_MIN, the smallest ring a round may have
	RMax           int            // R_MAX, the largest ring a round may have
	SubmitMaxBytes int            // SUBMIT_MAX_BYTES, the submit body limit of Caddy and submission
	Threshold      int            // T, the t of every new round
	MinRoundSpan   time.Duration  // MIN_ROUND_SPAN, the shortest round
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
	if c.RMax, err = positiveInt("R_MAX", env("R_MAX", "1000")); err != nil {
		return Config{}, err
	}
	if c.SubmitMaxBytes, err = positiveInt("SUBMIT_MAX_BYTES", env("SUBMIT_MAX_BYTES", "64000")); err != nil {
		return Config{}, err
	}
	if c.Threshold, err = positiveInt("T", env("T", "3")); err != nil {
		return Config{}, err
	}
	if c.MinRoundSpan, err = positiveDuration("MIN_ROUND_SPAN", env("MIN_ROUND_SPAN", "24h")); err != nil {
		return Config{}, err
	}
	if err := c.checkRules(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// checkRules refuses round settings below the security floors, or that do
// not fit together. Each message says what to change.
func (c Config) checkRules() error {
	switch {
	case c.Threshold < MinThreshold:
		return fmt.Errorf("config: T=%d is below the floor of %d", c.Threshold, MinThreshold)
	case c.RMin < MinRMin:
		return fmt.Errorf("config: R_MIN=%d is below the floor of %d", c.RMin, MinRMin)
	case c.RMin < c.Threshold:
		return fmt.Errorf("config: R_MIN=%d is below T=%d: raise R_MIN", c.RMin, c.Threshold)
	case c.RMax < c.RMin:
		return fmt.Errorf("config: R_MAX=%d is below R_MIN=%d", c.RMax, c.RMin)
	case c.RMax > MaxRMax:
		return fmt.Errorf("config: R_MAX=%d is above the ceiling of %d", c.RMax, MaxRMax)
	case c.MinRoundSpan < MinMinRoundSpan:
		return fmt.Errorf("config: MIN_ROUND_SPAN=%v is below the floor of %v", c.MinRoundSpan, MinMinRoundSpan)
	case c.MinRoundSpan > MaxRoundSpan:
		return fmt.Errorf("config: MIN_ROUND_SPAN=%v is above the longest round, %v", c.MinRoundSpan, MaxRoundSpan)
	}
	if need := protocol.SubmitRequestSize(c.RMax); c.SubmitMaxBytes < need {
		return fmt.Errorf("config: a submission over a ring of R_MAX=%d members is %d bytes, more than "+
			"SUBMIT_MAX_BYTES=%d: raise SUBMIT_MAX_BYTES (for Caddy and submission too) or lower R_MAX",
			c.RMax, need, c.SubmitMaxBytes)
	}
	return nil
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

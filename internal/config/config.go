// Package config reads the service configuration from the environment.
// Secrets are never passed as values: only paths to Docker secret files.
package config

import (
	"fmt"
	"os"
)

// Config is the service configuration.
type Config struct {
	Addr           string // listen address
	DBHost         string // Postgres host
	DBName         string // database name
	DBUser         string // database role
	DBPasswordFile string // Docker secret with the role's password
	OIDCIssuer     string // expected token issuer
	OIDCAudience   string // expected token audience
	OIDCJWKSURL    string // signing keys, internal network
	RMin           string // minimum ring size (D6, D16)
	Threshold      string // t, the same for every round (D23); must equal tally's
	MinRoundSpan   string // minimum round length (D16)
}

// Load reads the configuration and checks that required values are set.
func Load() (Config, error) {
	c := Config{
		Addr:           env("ADDR", ":8080"),
		DBHost:         env("DB_HOST", "postgres"),
		DBName:         env("DB_NAME", "apocm"),
		DBUser:         env("DB_USER", ""),
		DBPasswordFile: env("DB_PASSWORD_FILE", ""),
		OIDCIssuer:     env("OIDC_ISSUER", "https://auth.localhost/realms/apocm"),
		OIDCAudience:   env("OIDC_AUDIENCE", "apocm-api"),
		OIDCJWKSURL:    env("OIDC_JWKS_URL", "http://keycloak:8080/realms/apocm/protocol/openid-connect/certs"),
		RMin:           env("R_MIN", "10"),
		Threshold:      env("T", "3"),
		MinRoundSpan:   env("MIN_ROUND_SPAN", "24h"),
	}
	if c.DBUser == "" {
		return Config{}, fmt.Errorf("config: DB_USER is required")
	}
	if c.DBPasswordFile == "" {
		return Config{}, fmt.Errorf("config: DB_PASSWORD_FILE is required")
	}
	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

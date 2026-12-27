[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE.md)

# anon-fb-round

Round lifecycle: creates rounds for Evaluators and draws their id (D25), allows one open round at a time (D24), snapshots the ring from enrolled keys at creation (D12), serves the open round and results.

Part of the anonymous feedback system (anon-fb). See the architecture and
crypto protocol spec for the design; decision numbers (D1-D27) refer to it.

## Rules

- Holds no secret key. It stores pk_E and H(pk_E), never sk_E.
- The ring is every enrolled key when the round is created (D12), read through
  `enrollment.public_keys`, a view with no secret column. Later enrollments
  never change it.
- Only the Evaluator who created a round can read its result (SR7). A round
  that is not published shows its state only: never a count of items or
  signers (FR5).

## API

The routes are described in anon-fb-protocol's `api/openapi.yaml`.

| Route | Role | Answer |
| --- | --- | --- |
| `POST /api/rounds/v1/rounds` | evaluator | 201 the round; 422 `round_too_short`, `invalid_key`, `ring_too_small` or `ring_too_large`; 409 `round_overlap` |
| `GET /api/rounds/v1/rounds` | evaluator | 200 the caller's rounds, newest `opens_at` first |
| `GET /api/rounds/v1/rounds/open` | participant | 200 the open round with its ring; 404 `not_found` |
| `GET /api/rounds/v1/rounds/{rid}/result` | evaluator | 200 the round, t and the items once published; 403 `forbidden` for another Evaluator |
| `GET /healthz` | none | 204 |

A new round must last at least `MIN_ROUND_SPAN` from the later of `opens_at`
and now, so a round may open at once but never runs short. Its ring must hold
at least `R_MIN` and at least `T` keys (D6), and at most `R_MAX`, so that every
submission fits the body limit. The database refuses a round whose
`[opens_at, closes_at)` overlaps another's (D24).

Once a day, starting when the service starts, a job empties the ring and pk_E
of every round past `retention_until` and runs `VACUUM` on `rounds.rounds`
(NFR2). tally-worker sets `retention_until` when it publishes or discards a
round, and purges the published items itself.

The views `rounds.public_rounds` and `rounds.public_roster` are what anyone may
read, as the `viewer` role, in the public database (FR7): each round's times,
state, pk_E and ring, and one row per ring key. Neither names the Evaluator or
a user.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/anon-fb-round` | Reads the configuration, migrates the `rounds` schema, starts the retention job, serves the API |
| `internal/api` | The handlers, over a small `Store` interface and an injected clock |
| `internal/store` | The PostgreSQL queries behind `Store`, and the purge |
| `internal/retention` | The daily retention loop |
| `internal/config` | The environment variables below |
| `migrations` | The embedded `NNNN_name.up.sql` files, applied on start |

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address |
| `DB_HOST` | `postgres` | Database host (port 5432) |
| `DB_NAME` | `apocm` | Database name |
| `DB_USER` | required | The `round_svc` role |
| `DB_PASSWORD_FILE` | required | Docker secret file with that role's password |
| `OIDC_ISSUER` | `https://auth.localhost/realms/apocm` | Token issuer |
| `OIDC_AUDIENCE` | `apocm-api` | Token audience |
| `OIDC_JWKS_URL` | `http://keycloak:8080/realms/apocm/protocol/openid-connect/certs` | Signing keys (EdDSA only) |
| `R_MIN` | `10` | Smallest ring a round may have (D16); at least 10 and at least `T` |
| `R_MAX` | `1000` | Largest ring a round may have; at least `R_MIN`, at most 5000 |
| `SUBMIT_MAX_BYTES` | `64000` | The submit body limit, the same value Caddy and submission-service use |
| `T` | `3` | The threshold t of every round (D23); at least 3; must equal tally-worker's |
| `MIN_ROUND_SPAN` | `24h` | Shortest round, as a Go duration (D16); at least `24h` |

Each setting may be made stricter than the spec's defaults, never weaker: the
service refuses to start below a floor, and its message names what to change.

**Raising `R_MAX`.** A submission over a ring of n members is
`protocol.SubmitRequestSize(n)` bytes: 19 + 4·⌈3683/3⌉ + 4·⌈32(n+2)/3⌉. The
service refuses to start if that size at `R_MAX` is above `SUBMIT_MAX_BYTES`.
The default 64000 bytes fits rings of up to 1382 members; 1000 members need
47683 bytes and 5000 need 218351. To raise `R_MAX`, raise `SUBMIT_MAX_BYTES` to
at least the size at the new `R_MAX`, in the one place the Compose file sets
it, so Caddy, submission-service and this service keep the same limit.

## Development

```sh
make init       # once per clone: install Go tools, enable the commit-msg hook
make vet test   # vet and run the tests
make lint       # golangci-lint
make shellcheck # ShellCheck (native if installed, else Docker)
make fuzz       # run every fuzz target for FUZZTIME (default 30s)
```

## Authors
### Group: Deep Thought
- 267234 Marco Egidio Pusceddu (@MARCO5P)
- 267646 Lorenzo Radice (@ozneroL541)

## License
Copyright (C) 2026 Marco Egidio Pusceddu, Lorenzo Radice

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see http://www.gnu.org/licenses/.

[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE.md)

# anon-fb-round

Round lifecycle: creates rounds for Evaluators, allows one open round at a time, serves the open round and the results, deletes expired rounds.

Part of the anonymous feedback system (anon-fb).

## Rules

- Holds no secret key. It stores pk_E and H(pk_E), never sk_E.
- The ring is fixed when the round opens: tally-worker then writes every
  enrolled key into it. Until then it is empty. If the number enrolled has left
  the bounds `R_MIN` and `R_MAX` by then, the round is discarded.
- A round keeps the t, `R_MIN` and `R_MAX` it was created with. A changed
  setting is for new rounds only.
- Only the Evaluator who created a round can read its result (SR7). A round
  that is not published shows its state only: never a count of items or
  signers (FR5).

## API

The routes are described in anon-fb-protocol's `api/openapi.yaml`.

| Route | Role | Answer |
| --- | --- | --- |
| `POST /api/rounds/v1/rounds` | evaluator | 201 the round; 422 `round_too_short`, `round_too_long`, `invalid_key`, `ring_too_small` or `ring_too_large`; 409 `round_overlap` |
| `GET /api/rounds/v1/rounds` | evaluator | 200 the caller's rounds, newest `opens_at` first |
| `GET /api/rounds/v1/rounds/open` | participant | 200 the open round with its ring; 404 `not_found` |
| `GET /api/rounds/v1/rounds/{rid}/result` | evaluator | 200 the round, t and the items once published; 403 `forbidden` for another Evaluator |
| `GET /healthz` | none | 204 |

A new round must last from `MIN_ROUND_SPAN` to 90 days, counted from the later of
`opens_at` and now. The upper limit is fixed: it limits the harm of a mistyped
date, since no round can be canceled. Between `R_MIN` and `R_MAX` Participants
must be enrolled already, so that the Evaluator learns at once of a problem.
The database refuses a round whose `[opens_at, closes_at)` overlaps another's,
unless that one was discarded.

A round is `scheduled`, then `open`, then `closing` from `closes_at` until
tally-worker has decided, and last `published` or `discarded`.

Once an hour, and when the service starts, every round past `retention_until` is
deleted, and `VACUUM` runs on `rounds.rounds` (NFR2). tally-worker sets
`retention_until` when it publishes or discards a round. It deletes the
published items itself, and the round goes only after them.

The views `rounds.public_rounds` and `rounds.public_roster` are what anyone may
read, as the `viewer` role, in the public database (FR7): each round's times,
state, t, pk_E and ring, and one row per ring key. Neither names the Evaluator or
a user.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/anon-fb-round` | Reads the configuration, migrates the `rounds` schema, starts the purge, serves the API |
| `internal/api` | The handlers, over a small `Store` interface and an injected clock |
| `internal/store` | The PostgreSQL queries behind `Store`, and the purge |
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
| `R_MIN` | `10` | Smallest ring a round may have; at least 10 and at least `T` |
| `R_MAX` | `1000` | Largest ring a round may have; at least `R_MIN`, at most 5000 |
| `SUBMIT_MAX_BYTES` | `64000` | The submit body limit, the same value Caddy and submission-service use |
| `T` | `3` | The threshold t of new rounds; at least 3 |
| `MIN_ROUND_SPAN` | `24h` | Shortest round, as a Go duration; from `24h` to `2160h` (90 days) |

Each setting may be made stricter than its default, never weaker: the
service refuses to start below a floor, and its message names what to change.

`R_MAX` and `SUBMIT_MAX_BYTES` belong together: the service refuses to start if
a submission over a ring of `R_MAX` members does not fit. The main repository's
README tells how to raise them.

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

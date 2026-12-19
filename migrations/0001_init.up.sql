CREATE TYPE rounds.round_state AS ENUM ('scheduled', 'open', 'closing', 'published', 'discarded');

CREATE TABLE rounds.rounds (
    rid              uuid               PRIMARY KEY,
    evaluator_sub    text               NOT NULL,
    opens_at         timestamptz        NOT NULL,
    closes_at        timestamptz        NOT NULL,
    t                integer            NOT NULL CHECK (t > 0),
    pk_e             bytea              NOT NULL,
    pk_e_hash        bytea              NOT NULL,
    ring             bytea              NOT NULL,
    state            rounds.round_state NOT NULL DEFAULT 'scheduled',
    retention_until  timestamptz,
    CHECK (closes_at > opens_at)
);

GRANT SELECT ON rounds.rounds TO submit_svc;
GRANT SELECT, UPDATE (state, retention_until) ON rounds.rounds TO tally_svc;

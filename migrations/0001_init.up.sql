CREATE TYPE rounds.round_state AS ENUM ('scheduled', 'open', 'closing', 'published', 'discarded');

-- rid is drawn by round-service (D25). t is not stored: it is one value for
-- the whole deployment (D23).
CREATE TABLE rounds.rounds (
    rid              uuid               PRIMARY KEY,
    evaluator_sub    text               NOT NULL,
    opens_at         timestamptz        NOT NULL,
    closes_at        timestamptz        NOT NULL,
    pk_e             bytea              NOT NULL,
    pk_e_hash        bytea              NOT NULL,
    ring             bytea              NOT NULL,
    state            rounds.round_state NOT NULL DEFAULT 'scheduled',
    retention_until  timestamptz,
    CHECK (closes_at > opens_at),
    -- At most one round at a time: no two intervals may overlap (D24).
    CONSTRAINT rounds_no_overlap EXCLUDE USING gist (tstzrange(opens_at, closes_at) WITH &&)
);

-- enrollment-service refuses to enroll while a round is open (D5, A1). It sees
-- only whether one is open, through this view.
CREATE VIEW rounds.open_round AS
    SELECT rid, closes_at FROM rounds.rounds WHERE state = 'open';

GRANT SELECT ON rounds.rounds TO submit_svc;
GRANT SELECT, UPDATE (state, retention_until) ON rounds.rounds TO tally_svc;
GRANT SELECT ON rounds.open_round TO enroll_svc;

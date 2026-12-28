-- A round keeps the rules it was created with: changing a setting never
-- touches a round that exists. The defaults are only for older rows.
ALTER TABLE rounds.rounds
    ADD COLUMN t      integer  NOT NULL DEFAULT 3     CHECK (t >= 3),
    ADD COLUMN r_min  integer  NOT NULL DEFAULT 10    CHECK (r_min >= 10 AND r_min >= t),
    ADD COLUMN r_max  integer  NOT NULL DEFAULT 1000  CHECK (r_max >= r_min);
ALTER TABLE rounds.rounds
    ALTER COLUMN t     DROP DEFAULT,
    ALTER COLUMN r_min DROP DEFAULT,
    ALTER COLUMN r_max DROP DEFAULT;

-- The ring is empty until tally-worker opens the round and writes it.
ALTER TABLE rounds.rounds ALTER COLUMN ring SET DEFAULT '';
GRANT UPDATE (ring) ON rounds.rounds TO tally_svc;

-- A round discarded at its opening, for too few enrolled Participants, must not
-- keep its interval taken.
ALTER TABLE rounds.rounds DROP CONSTRAINT rounds_no_overlap;
ALTER TABLE rounds.rounds ADD CONSTRAINT rounds_no_overlap
    EXCLUDE USING gist (tstzrange(opens_at, closes_at) WITH &&) WHERE (state <> 'discarded');

-- Anyone can read a round's t (FR7). After closes_at a round is closing until
-- tally-worker has published or discarded it.
CREATE OR REPLACE VIEW rounds.public_rounds AS
    SELECT rid, opens_at, closes_at,
           CASE WHEN state = 'open' AND closes_at <= now() THEN 'closing' ELSE state END AS state,
           pk_e, pk_e_hash, ring, retention_until, t
    FROM rounds.rounds;

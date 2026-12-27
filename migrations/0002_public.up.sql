-- What anyone may read of a round (FR7): its parameters and its roster. The
-- viewer role reads these two views, never rounds.rounds itself, so the
-- Evaluator who created a round is not published.
CREATE VIEW rounds.public_rounds AS
    SELECT rid, opens_at, closes_at, state, pk_e, pk_e_hash, ring, retention_until
    FROM rounds.rounds;

-- One row per member of a round's ring: a public key and its position, never
-- a user id. ring is u32(n) followed by n keys of 32 bytes (crypto-lrs,
-- Ring.Encode); the retention purge leaves it empty, which gives no rows.
CREATE VIEW rounds.public_roster AS
    SELECT r.rid, i AS position, substring(r.ring FROM 5 + 32 * i FOR 32) AS pk
    FROM rounds.rounds AS r
    CROSS JOIN LATERAL generate_series(0, (octet_length(r.ring) - 4) / 32 - 1) AS i;

GRANT SELECT ON rounds.public_rounds, rounds.public_roster TO viewer;

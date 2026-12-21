ALTER TABLE users ADD COLUMN public_code VARCHAR(12);
CREATE UNIQUE INDEX users_public_code_backfill_idx ON users (public_code) WHERE public_code IS NOT NULL;

DO $$
DECLARE
    target_user_id BIGINT;
    candidate_code VARCHAR(8);
    random_uuid UUID;
    alphabet TEXT := '23456789ABCDEFGHJKLMNPQRSTUVWXYZ';
BEGIN
    FOR target_user_id IN SELECT id FROM users WHERE public_code IS NULL LOOP
        LOOP
            random_uuid := gen_random_uuid();
            SELECT string_agg(
                substr(alphabet, (get_byte(uuid_send(random_uuid), positions.idx) & 31) + 1, 1),
                '' ORDER BY positions.idx
            )
            INTO candidate_code
            FROM generate_series(0, 7) AS positions(idx);

            UPDATE users
            SET public_code = candidate_code
            WHERE id = target_user_id
              AND NOT EXISTS (SELECT 1 FROM users WHERE public_code = candidate_code);

            EXIT WHEN FOUND;
        END LOOP;
    END LOOP;
END;
$$;

DROP INDEX users_public_code_backfill_idx;
ALTER TABLE users ALTER COLUMN public_code SET NOT NULL;
ALTER TABLE users ADD CONSTRAINT users_public_code_key UNIQUE (public_code);
ALTER TABLE users ADD CONSTRAINT users_public_code_format_check CHECK (public_code ~ '^[2-9A-HJ-NP-Z]{8}$');

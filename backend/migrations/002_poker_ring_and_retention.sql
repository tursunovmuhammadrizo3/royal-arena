ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS elo_rating INT NOT NULL DEFAULT 1200;
ALTER TABLE users ADD COLUMN IF NOT EXISTS is_bot BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE transactions ADD COLUMN IF NOT EXISTS idempotency_key VARCHAR(128);
CREATE UNIQUE INDEX IF NOT EXISTS idx_transactions_idempotency ON transactions(idempotency_key) WHERE idempotency_key IS NOT NULL;

ALTER TABLE crypto_transfers ADD COLUMN IF NOT EXISTS error_message TEXT;
ALTER TABLE crypto_transfers ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

ALTER TABLE matches ADD COLUMN IF NOT EXISTS tournament_round INT;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS tournament_slot INT;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS invite_code VARCHAR(24);
ALTER TABLE matches ADD COLUMN IF NOT EXISTS is_private BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS rng_seed_hash VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN IF NOT EXISTS is_draw BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX IF NOT EXISTS idx_matches_invite_code ON matches(invite_code) WHERE invite_code IS NOT NULL;

ALTER TABLE match_players ADD COLUMN IF NOT EXISTS seat SMALLINT NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS tournament_participants (
    tournament_id BIGINT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    seed INT NOT NULL DEFAULT 0,
    eliminated BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tournament_id, user_id)
);

CREATE TABLE IF NOT EXISTS poker_tables (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(64) NOT NULL UNIQUE,
    max_seats SMALLINT NOT NULL CHECK (max_seats IN (5, 9)),
    small_blind NUMERIC(20, 9) NOT NULL,
    big_blind NUMERIC(20, 9) NOT NULL,
    min_buy_in NUMERIC(20, 9) NOT NULL,
    max_buy_in NUMERIC(20, 9) NOT NULL,
    rake_pct NUMERIC(5, 2) NOT NULL DEFAULT 5.00,
    rake_cap NUMERIC(20, 9) NOT NULL DEFAULT 0.50,
    turn_seconds SMALLINT NOT NULL DEFAULT 20,
    time_bank_seconds SMALLINT NOT NULL DEFAULT 30,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS poker_table_seats (
    table_id BIGINT NOT NULL REFERENCES poker_tables(id) ON DELETE CASCADE,
    seat_index SMALLINT NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id),
    locked_buy_in NUMERIC(20, 9) NOT NULL DEFAULT 0 CHECK (locked_buy_in >= 0),
    stack NUMERIC(20, 9) NOT NULL DEFAULT 0 CHECK (stack >= 0),
    is_sitting_out BOOLEAN NOT NULL DEFAULT FALSE,
    auto_top_up BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (table_id, seat_index),
    UNIQUE (table_id, user_id)
);

CREATE TABLE IF NOT EXISTS poker_hands (
    id BIGSERIAL PRIMARY KEY,
    table_id BIGINT NOT NULL REFERENCES poker_tables(id),
    hand_number BIGINT NOT NULL,
    pot_total NUMERIC(20, 9) NOT NULL,
    rake_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    rng_seed_hash VARCHAR(128) NOT NULL,
    summary_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS poker_hand_players (
    hand_id BIGINT NOT NULL REFERENCES poker_hands(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    bet_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    payout_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    PRIMARY KEY (hand_id, user_id)
);

CREATE TABLE IF NOT EXISTS daily_quests (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    quest_date DATE NOT NULL,
    quest_code VARCHAR(32) NOT NULL,
    progress INT NOT NULL DEFAULT 0,
    target INT NOT NULL,
    reward_ton NUMERIC(20, 9) NOT NULL,
    claimed BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (user_id, quest_date, quest_code)
);

CREATE INDEX IF NOT EXISTS idx_poker_hands_finished ON poker_hands(finished_at);
CREATE INDEX IF NOT EXISTS idx_matches_finished_at ON matches(finished_at) WHERE status = 'finished';

INSERT INTO games (code, name, commission_pct, min_stake, max_stake, is_active) VALUES
    ('checkers', 'Shashka', 6.00, 0.1, 100.0, TRUE),
    ('bura', 'Bura', 6.00, 0.1, 100.0, TRUE),
    ('chess', 'Shaxmat', 6.00, 0.1, 100.0, TRUE),
    ('poker', 'Poker', 5.00, 1.0, 200.0, TRUE)
ON CONFLICT (code) DO NOTHING;

INSERT INTO poker_tables (name, max_seats, small_blind, big_blind, min_buy_in, max_buy_in, rake_pct, rake_cap) VALUES
    ('Toshkent Micro #1', 5, 0.02, 0.05, 1.0, 5.0, 5.00, 0.25),
    ('Samarqand Low #2', 5, 0.10, 0.20, 4.0, 20.0, 5.00, 0.60),
    ('Grand Ring #1', 9, 0.05, 0.10, 2.0, 10.0, 5.00, 0.40),
    ('VIP Ring #2', 9, 0.50, 1.00, 20.0, 100.0, 4.50, 2.00)
ON CONFLICT (name) DO NOTHING;

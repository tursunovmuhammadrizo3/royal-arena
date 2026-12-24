ALTER TABLE matches ADD COLUMN IF NOT EXISTS is_bot_only BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE poker_hands ADD COLUMN IF NOT EXISTS is_bot_only BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS note TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS bot_profiles (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    persona_tier VARCHAR(16) NOT NULL DEFAULT 'strong',
    preferred_games TEXT[] NOT NULL DEFAULT ARRAY['poker','bura','chess','checkers'],
    active_hour_start SMALLINT NOT NULL DEFAULT 8,
    active_hour_end SMALLINT NOT NULL DEFAULT 23,
    daily_match_cap SMALLINT NOT NULL DEFAULT 6,
    aggression_factor SMALLINT NOT NULL DEFAULT 60,
    min_think_ms INT NOT NULL DEFAULT 1400,
    max_think_ms INT NOT NULL DEFAULT 4200,
    last_session_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS bot_pair_cooldowns (
    bot_a_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    bot_b_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    last_played_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bot_a_id, bot_b_id)
);

CREATE TABLE IF NOT EXISTS bot_pool_state (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    total_bot_wins NUMERIC(20, 9) NOT NULL DEFAULT 0,
    total_bot_losses NUMERIC(20, 9) NOT NULL DEFAULT 0,
    locked_house_profit NUMERIC(20, 9) NOT NULL DEFAULT 0,
    available_giveback_pool NUMERIC(20, 9) NOT NULL DEFAULT 0,
    reserved_giveback_pool NUMERIC(20, 9) NOT NULL DEFAULT 0,
    recovery_debt NUMERIC(20, 9) NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO bot_pool_state (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS human_bot_profile (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    matches_vs_bots INT NOT NULL DEFAULT 0,
    wins_vs_bots INT NOT NULL DEFAULT 0,
    consecutive_wins_vs_apex INT NOT NULL DEFAULT 0,
    consecutive_losses_vs_bots INT NOT NULL DEFAULT 0,
    net_profit_vs_bots NUMERIC(20, 9) NOT NULL DEFAULT 0,
    giveback_received_24h NUMERIC(20, 9) NOT NULL DEFAULT 0,
    giveback_count_24h INT NOT NULL DEFAULT 0,
    last_giveback_at TIMESTAMPTZ,
    shark_blocked_until TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS bot_house_ledger (
    id BIGSERIAL PRIMARY KEY,
    game_code VARCHAR(32) NOT NULL,
    reference_type VARCHAR(32) NOT NULL,
    reference_id BIGINT NOT NULL,
    human_user_id BIGINT NOT NULL REFERENCES users(id),
    bot_user_id BIGINT NOT NULL REFERENCES users(id),
    human_bet NUMERIC(20, 9) NOT NULL DEFAULT 0,
    human_payout NUMERIC(20, 9) NOT NULL DEFAULT 0,
    house_net_delta NUMERIC(20, 9) NOT NULL DEFAULT 0,
    locked_profit_delta NUMERIC(20, 9) NOT NULL DEFAULT 0,
    giveback_pool_delta NUMERIC(20, 9) NOT NULL DEFAULT 0,
    skill_mode_used VARCHAR(16) NOT NULL DEFAULT 'apex',
    was_reserved_giveback BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bot_house_ledger_created ON bot_house_ledger(created_at);
CREATE INDEX IF NOT EXISTS idx_bot_house_ledger_human ON bot_house_ledger(human_user_id, created_at);

INSERT INTO system_settings (key, value) VALUES
    ('bots_enabled', 'true'),
    ('bots_target_online', '18'),
    ('bots_giveback_share_pct', '80.0'),
    ('bots_max_single_giveback_share_pct', '25.0'),
    ('bots_max_giveback_per_user_24h', '2'),
    ('bots_bootstrap_max_stake', '0.25'),
    ('bots_max_1v1_stake', '5.0'),
    ('bots_max_poker_bb', '0.20'),
    ('bots_ambient_live_matches', '3')
ON CONFLICT (key) DO NOTHING;

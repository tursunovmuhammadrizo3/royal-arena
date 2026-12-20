CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    username VARCHAR(64) UNIQUE,
    referrer_id BIGINT REFERENCES users(id),
    role VARCHAR(20) NOT NULL DEFAULT 'player',
    is_blocked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE user_identities (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider VARCHAR(32) NOT NULL,
    provider_uid VARCHAR(128) NOT NULL,
    password_hash TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(provider, provider_uid)
);

CREATE TABLE wallets (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    currency VARCHAR(10) NOT NULL DEFAULT 'TON',
    balance NUMERIC(20, 9) NOT NULL DEFAULT 0 CHECK (balance >= 0),
    locked_balance NUMERIC(20, 9) NOT NULL DEFAULT 0 CHECK (locked_balance >= 0),
    wager_remaining NUMERIC(20, 9) NOT NULL DEFAULT 0 CHECK (wager_remaining >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE transactions (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    type VARCHAR(32) NOT NULL,
    amount NUMERIC(20, 9) NOT NULL,
    balance_after NUMERIC(20, 9) NOT NULL,
    reference_id BIGINT,
    status VARCHAR(20) NOT NULL DEFAULT 'completed',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE crypto_transfers (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    direction VARCHAR(10) NOT NULL,
    tx_hash VARCHAR(128) UNIQUE,
    wallet_address VARCHAR(128) NOT NULL,
    memo VARCHAR(64),
    amount NUMERIC(20, 9) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE games (
    id SMALLSERIAL PRIMARY KEY,
    code VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(64) NOT NULL,
    commission_pct NUMERIC(5, 2) NOT NULL DEFAULT 6.00,
    min_stake NUMERIC(20, 9) NOT NULL DEFAULT 0.1,
    max_stake NUMERIC(20, 9) NOT NULL DEFAULT 100.0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE tournaments (
    id BIGSERIAL PRIMARY KEY,
    game_id SMALLINT NOT NULL REFERENCES games(id),
    title VARCHAR(128) NOT NULL,
    entry_fee NUMERIC(20, 9) NOT NULL,
    prize_pool NUMERIC(20, 9) NOT NULL DEFAULT 0,
    max_players INT NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'scheduled',
    starts_at TIMESTAMPTZ NOT NULL,
    bracket_data JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE matches (
    id BIGSERIAL PRIMARY KEY,
    game_id SMALLINT NOT NULL REFERENCES games(id),
    tournament_id BIGINT REFERENCES tournaments(id),
    stake_amount NUMERIC(20, 9) NOT NULL,
    commission_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'waiting',
    winner_id BIGINT REFERENCES users(id),
    game_state JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

CREATE TABLE match_players (
    match_id BIGINT NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id),
    bet_amount NUMERIC(20, 9) NOT NULL,
    payout_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    PRIMARY KEY (match_id, user_id)
);

CREATE TABLE system_settings (
    key VARCHAR(64) PRIMARY KEY,
    value VARCHAR(128) NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE cashback_logs (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    week_start DATE NOT NULL,
    net_result NUMERIC(20, 9) NOT NULL,
    cashback_amount NUMERIC(20, 9) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, week_start)
);

INSERT INTO games (code, name, commission_pct) VALUES
    ('checkers', 'Shashka', 6.00),
    ('bura', 'Bura', 6.00),
    ('chess', 'Shaxmat', 6.00),
    ('poker', 'Poker', 6.00)
ON CONFLICT (code) DO NOTHING;

INSERT INTO system_settings (key, value) VALUES
    ('min_deposit', '1.0'),
    ('min_withdraw', '2.0'),
    ('referral_pct', '2.0'),
    ('cashback_pct', '1.0'),
    ('auto_withdraw_limit', '10.0'),
    ('hot_wallet_max_balance', '50.0')
ON CONFLICT (key) DO NOTHING;

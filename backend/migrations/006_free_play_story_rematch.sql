ALTER TABLE users ADD COLUMN IF NOT EXISTS onboarding_completed BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS free_games_used_today SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS free_games_reset_date DATE NOT NULL DEFAULT CURRENT_DATE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS freeroll_tickets INT NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS referral_ticket_awarded BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE matches ADD COLUMN IF NOT EXISTS is_free_game BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE poker_tables ADD COLUMN IF NOT EXISTS is_free_game BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE poker_hands ADD COLUMN IF NOT EXISTS is_free_hand BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS victory_share_cards (
    token VARCHAR(64) PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    username VARCHAR(64) NOT NULL DEFAULT '',
    game_code VARCHAR(32) NOT NULL,
    win_amount NUMERIC(20, 9) NOT NULL DEFAULT 0,
    is_free_game BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_victory_share_cards_created ON victory_share_cards(created_at);

INSERT INTO system_settings (key, value) VALUES
    ('free_daily_games_limit', '3'),
    ('story_share_min_poker_win_ton', '0.5')
ON CONFLICT (key) DO NOTHING;

INSERT INTO poker_tables (name, max_seats, small_blind, big_blind, min_buy_in, max_buy_in, rake_pct, rake_cap, is_free_game, is_active)
VALUES ('Тренировка / Бесплатный стол', 5, 10, 20, 500, 2000, 0.00, 0.00, TRUE, TRUE)
ON CONFLICT (name) DO NOTHING;

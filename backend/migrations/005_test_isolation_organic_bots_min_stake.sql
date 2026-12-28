ALTER TABLE users ADD COLUMN IF NOT EXISTS is_test BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS is_test_match BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE poker_hands ADD COLUMN IF NOT EXISTS is_test_hand BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_users_is_test ON users(is_test);

INSERT INTO system_settings (key, value) VALUES
    ('min_stake_ton', '0.1'),
    ('human_matchmaking_wait_min_sec', '8'),
    ('human_matchmaking_wait_max_sec', '18'),
    ('bots_min_online_night', '12'),
    ('bots_max_online_peak', '46'),
    ('bots_shark_max_apex_wins', '2'),
    ('bots_shark_max_net_profit', '1.0')
ON CONFLICT (key) DO NOTHING;

UPDATE system_settings SET value = '0.1' WHERE key = 'min_stake_ton';
UPDATE games SET min_stake = 0.1 WHERE min_stake < 0.1;

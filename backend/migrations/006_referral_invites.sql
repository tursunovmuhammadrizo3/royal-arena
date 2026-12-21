CREATE INDEX users_referrer_created_at_idx
    ON users (referrer_id, created_at DESC, id DESC)
    WHERE is_bot = FALSE;

CREATE INDEX crypto_transfers_user_direction_status_idx
    ON crypto_transfers (user_id, direction, status);

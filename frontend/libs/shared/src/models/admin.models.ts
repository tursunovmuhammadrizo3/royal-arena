import type { GameCode } from './domain.models';

export interface DashboardStats {
  total_users: number;
  total_deposits: string;
  total_withdrawals: string;
  total_commission_revenue: string;
  platform_commission: string;
  locked_house_profit?: string;
  available_giveback_pool?: string;
  reserved_giveback_pool?: string;
  recovery_debt?: string;
  active_matches: number;
  active_poker_players: number;
  pending_manual_withdrawals: number;
  hot_wallet_balance: string;
  hot_wallet_address: string;
  cold_wallet_address: string;
}

export interface AdminPokerTable {
  id: number;
  name: string;
  max_seats: number;
  small_blind: string;
  big_blind: string;
  min_buy_in: string;
  max_buy_in: string;
  rake_pct: string;
  rake_cap: string;
  turn_seconds: number;
  time_bank_seconds: number;
  is_active: boolean;
  occupied_seats: number;
  active_players: number;
  hand_count: number;
  rake_earned: string;
  created_at: string;
}

export interface CreatePokerTableRequest {
  name: string;
  max_seats: number;
  small_blind: string;
  big_blind: string;
  min_buy_in: string;
  max_buy_in: string;
  rake_pct?: string;
  rake_cap?: string;
  turn_seconds?: number;
  time_bank_seconds?: number;
  is_active?: boolean;
}

export interface UpdatePokerTableRequest {
  name?: string;
  max_seats?: number;
  small_blind?: string;
  big_blind?: string;
  min_buy_in?: string;
  max_buy_in?: string;
  rake_pct?: string;
  rake_cap?: string;
  turn_seconds?: number;
  time_bank_seconds?: number;
  is_active?: boolean;
}

export interface GameConfig {
  id: number;
  code: GameCode;
  name: string;
  commission_pct: string;
  min_stake: string;
  max_stake: string;
  is_active: boolean;
}

export interface UpdateGameRequest {
  is_active?: boolean;
  commission_pct?: string;
  min_stake?: string;
  max_stake?: string;
}

export interface CreateTournamentRequest {
  game_code: GameCode;
  title: string;
  entry_fee: string;
  max_players: number;
  starts_at: string;
}

export interface AdminUserRow {
  id: number;
  username: string;
  role: string;
  is_blocked: boolean;
  is_test: boolean;
  referrer_id?: number;
  telegram_id?: string;
  email?: string;
  balance: string;
  locked_balance: string;
  wager_remaining: string;
  created_at: string;
}

export interface UsersPage {
  items: AdminUserRow[];
  total: number;
  limit: number;
  offset: number;
}

export interface BlockUserRequest {
  is_blocked: boolean;
}

export interface BlockUserResponse {
  id: number;
  is_blocked: boolean;
}

export interface SetUserTestFlagRequest {
  is_test: boolean;
}

export interface SetUserTestFlagResponse {
  id: number;
  is_test: boolean;
}

export interface ResetSystemDataRequest {
  confirm: string;
  reset_real_balances: boolean;
}

export interface ResetSystemDataResponse {
  reset: boolean;
  reset_real_balances: boolean;
}

export interface WithdrawalRow {
  id: number;
  user_id: number;
  username: string;
  is_test?: boolean;
  direction: string;
  tx_hash?: string;
  wallet_address: string;
  memo?: string;
  amount: string;
  status: string;
  error_message?: string;
  rejection_reason?: string;
  created_at: string;
  updated_at?: string;
}

export interface ApproveWithdrawalRequest {
  tx_hash?: string;
}

export interface ApproveWithdrawalResponse {
  transfer_id: number;
  status: string;
  tx_hash: string;
}

export interface RejectWithdrawalRequest {
  reason: string;
}

export interface WithdrawalActionResponse {
  id: number;
  status: string;
  tx_hash?: string;
  reason?: string;
}

export interface AdjustUserBalanceRequest {
  amount: string;
  type: 'credit' | 'debit';
  add_wager: boolean;
  note: string;
}

export interface AdjustUserBalanceResponse {
  user_id: number;
  balance: string;
  locked_balance: string;
  wager_remaining: string;
}

export interface BotLedgerRow {
  id: number;
  game_code: string;
  reference_type: string;
  reference_id: number;
  human_user_id: number;
  human_username: string;
  bot_user_id: number;
  bot_username: string;
  human_bet: string;
  human_payout: string;
  house_net_delta: string;
  locked_profit_delta: string;
  giveback_pool_delta: string;
  skill_mode_used: string;
  was_reserved_giveback: boolean;
  created_at: string;
}

export interface SharkBlockedUser {
  user_id: number;
  username: string;
  matches_vs_bots: number;
  wins_vs_bots: number;
  consecutive_wins_vs_apex: number;
  net_profit_vs_bots: string;
  shark_blocked_until: string;
}

export interface BotConfigPayload {
  bots_enabled: boolean;
  bots_target_online: number;
  bots_min_online_night: number;
  bots_max_online_peak: number;
  bots_giveback_share_pct: string;
  bots_max_single_giveback_share_pct: string;
  bots_max_giveback_per_user_24h: number;
  bots_bootstrap_max_stake: string;
  bots_max_1v1_stake: string;
  bots_max_poker_bb: string;
  bots_ambient_live_matches: number;
  bots_shark_max_apex_wins: number;
  bots_shark_max_net_profit: string;
  min_stake_ton: string;
  human_matchmaking_wait_min_sec: number;
  human_matchmaking_wait_max_sec: number;
}

export interface BotConfigUpdateRequest {
  bots_enabled?: boolean;
  bots_target_online?: number;
  bots_min_online_night?: number;
  bots_max_online_peak?: number;
  bots_giveback_share_pct?: string;
  bots_max_single_giveback_share_pct?: string;
  bots_max_giveback_per_user_24h?: number;
  bots_bootstrap_max_stake?: string;
  bots_max_1v1_stake?: string;
  bots_max_poker_bb?: string;
  bots_ambient_live_matches?: number;
  bots_shark_max_apex_wins?: number;
  bots_shark_max_net_profit?: string;
  min_stake_ton?: string;
  human_matchmaking_wait_min_sec?: number;
  human_matchmaking_wait_max_sec?: number;
}

export interface BotStatsResponse {
  bots_enabled: boolean;
  total_bots: number;
  currently_online_bots: number;
  active_bot_poker_seats: number;
  active_bot_vs_human_matches: number;
  active_ambient_matches: number;
  total_bot_wins: string;
  total_bot_losses: string;
  locked_house_profit: string;
  available_giveback_pool: string;
  reserved_giveback_pool: string;
  recovery_debt: string;
  giveback_share_pct: string;
  scheduler_alive: boolean;
  last_scheduler_tick_at?: string;
  last_bot_move_at?: string;
  moves_last_5m: number;
  watchdog_recoveries_today: number;
  config: BotConfigPayload;
  recent_ledger: BotLedgerRow[];
  shark_blocked_users: SharkBlockedUser[];
}

export interface UnblockSharkResponse {
  user_id: number;
  unblocked: boolean;
}

export interface BotListRow {
  user_id: number;
  username: string;
  first_name: string;
  elo: number;
  persona_tier: string;
  preferred_games: string[];
  active_hour_start: number;
  active_hour_end: number;
  is_currently_online: boolean;
  current_activity: string;
  matches_today: number;
  wins_vs_humans: number;
  losses_vs_humans: number;
}

export interface BotListPage {
  items: BotListRow[];
  total: number;
  limit: number;
  offset: number;
}

export interface BotSyncResponse {
  synced: number;
}

export interface BotRecoverResponse {
  cleaned_matches: number;
  recovered_poker_tables: number;
  active_tables_after: number;
}

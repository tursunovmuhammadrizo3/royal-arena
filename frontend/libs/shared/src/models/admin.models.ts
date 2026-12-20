import type { GameCode } from './domain.models';

export interface DashboardStats {
  total_users: number;
  total_deposits: string;
  total_withdrawals: string;
  total_commission_revenue: string;
  platform_commission: string;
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

export interface WithdrawalRow {
  id: number;
  user_id: number;
  username: string;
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

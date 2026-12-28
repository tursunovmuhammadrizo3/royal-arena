export type GameCode = 'checkers' | 'bura' | 'chess' | 'poker';
export type TournamentStatus = 'scheduled' | 'active' | 'finished' | 'canceled';
export type WsConnectionState = 'disconnected' | 'connecting' | 'connected';

export interface ApiErrorResponse {
  error: string;
  code?: string;
}

export interface ItemsResponse<T> {
  items: T[];
}

export interface TelegramAuthRequest {
  init_data: string;
  dev_telegram_id?: number;
  username?: string;
}

export type AppLang = 'uz' | 'ru' | 'en';
export type AppTheme = 'royal_stake' | 'stake_ocean' | 'roobet_midnight';

export interface PlayerProfile {
  id: number;
  public_code: string;
  username: string;
  display_name?: string;
  elo_rating?: number;
  balance: string;
  locked_balance: string;
  wager_remaining: string;
  referral_link?: string;
  accepted_terms_at?: string | null;
  accepted_terms_version?: string;
  preferred_lang?: AppLang;
  preferred_theme?: AppTheme;
  onboarding_completed?: boolean;
  free_games_used_today?: number;
  free_games_remaining?: number;
  freeroll_tickets?: number;
}

export interface TelegramAuthResponse {
  token: string;
  user: PlayerProfile;
  start_param?: string;
}

export interface AdminLoginRequest {
  email: string;
  password: string;
}

export interface AdminProfile {
  id: number;
  email: string;
  username: string;
  role: string;
}

export interface AdminLoginResponse {
  token: string;
  admin: AdminProfile;
}

export interface WalletSummary {
  user_id: number;
  currency: string;
  balance: string;
  locked_balance: string;
  wager_remaining: string;
  min_deposit: string;
  min_withdraw: string;
  auto_withdraw_limit: string;
  can_withdraw: boolean;
  updated_at: string;
}

export interface Transaction {
  id: number;
  type: string;
  amount: string;
  balance_after: string;
  reference_id?: number;
  tx_hash?: string;
  status: string;
  created_at: string;
}

export interface TransactionsResponse {
  items: Transaction[];
  limit: number;
  offset: number;
}

export interface WithdrawRequest {
  amount: string;
  destination_address: string;
}

export interface Transfer {
  id: number;
  user_id: number;
  direction: string;
  wallet_address: string;
  amount: string;
  status: string;
  created_at: string;
}

export interface DepositInfo {
  destination_address: string;
  memo: string;
  min_deposit: string;
  network: 'testnet' | 'mainnet' | string;
}

export interface DevDepositRequest {
  amount: string;
}

export interface DevDepositResponse {
  transfer_id: number;
  amount: string;
  status: string;
}

export interface ReferralStats {
  referral_link: string;
  referral_pct: string;
  invited_count: number;
  active_depositors: number;
  total_earned: string;
}

export interface ReferralInvite {
  display_name: string;
  username: string;
  joined_at: string;
  has_deposited: boolean;
}

export interface ReferralInvitesResponse {
  items: ReferralInvite[];
  total: number;
  limit: number;
  offset: number;
}

export interface CashbackEntry {
  id: number;
  week_start: string;
  net_result: string;
  cashback_amount: string;
  created_at: string;
}

export interface CashbackHistory {
  cashback_pct: string;
  current_week_net: string;
  next_payout_utc: string;
  logs: CashbackEntry[];
  items: CashbackEntry[];
  limit: number;
  offset: number;
}

export interface TableSummary {
  id: number;
  game_code: GameCode;
  game_name: string;
  creator_id: number;
  creator_username: string;
  creator_elo?: number;
  stake_amount: string;
  pot_amount?: string;
  net_payout?: string;
  time_control_sec?: number;
  white_time_ms?: number;
  black_time_ms?: number;
  turn_started_at_unix_ms?: number;
  status: string;
  is_private?: boolean;
  is_free_game?: boolean;
  invite_code?: string;
  created_at: string;
}

export interface CreateTableRequest {
  game_code: GameCode;
  stake_amount: string;
  time_control_sec?: number;
  is_free_game?: boolean;
}

export interface LiveMatchPlayer {
  user_id: number;
  username: string;
  display_name: string;
  elo_rating: number;
  seat: number;
}

export interface LiveMatchItem {
  match_id: number;
  table_id?: number;
  game_code: GameCode;
  name?: string;
  max_seats?: number;
  small_blind?: string;
  big_blind?: string;
  min_buy_in?: string;
  max_buy_in?: string;
  occupied_seats?: number;
  active_players?: number;
  hand_number?: number;
  players: LiveMatchPlayer[];
  stake_amount: string;
  pot_amount: string;
  net_payout?: string;
  time_control_sec: number;
  white_time_ms: number;
  black_time_ms: number;
  turn_started_at_unix_ms: number;
  spectator_count: number;
  started_at: string;
}

export interface GameHistoryItem {
  match_id: number;
  table_id?: number;
  game_code: GameCode;
  players: LiveMatchPlayer[];
  winner_id?: number;
  winner_username: string;
  is_draw: boolean;
  stake_amount: string;
  pot_amount: string;
  payout_amount: string;
  net_payout: string;
  rng_seed_hash: string;
  finished_at: string;
}

export interface GameHistoryResponse {
  items: GameHistoryItem[];
  scope: 'all' | 'mine';
  limit: number;
}

export interface MatchInfo {
  id: number;
  game_code: GameCode;
  stake_amount: string;
  pot_amount?: string;
  net_payout?: string;
  time_control_sec?: number;
  white_time_ms?: number;
  black_time_ms?: number;
  turn_started_at_unix_ms?: number;
  status: string;
  player_ids: number[];
  current_turn: number;
  rng_seed_hash?: string;
  is_private?: boolean;
  is_free_game?: boolean;
  invite_code?: string;
  created_at: string;
}

export interface RematchResponse {
  status: 'offered' | 'started' | string;
  source_match_id: number;
  match_id?: number;
  game_code: GameCode;
  stake_amount: string;
  is_free_game: boolean;
  time_control_sec: number;
  opponent_id: number;
  expires_at?: string;
}

export interface QuickMatchResponse {
  matched: boolean;
  match_id: number;
  game_code: GameCode;
  stake_amount: string;
  status: string;
  player_ids: number[];
  current_turn: number;
  rng_seed_hash?: string;
  created_at: string;
}

export interface ActiveMatchSummary {
  id: number;
  game_code: GameCode;
  game_name: string;
  stake_amount: string;
  pot_amount?: string;
  net_payout?: string;
  time_control_sec?: number;
  white_time_ms?: number;
  black_time_ms?: number;
  turn_started_at_unix_ms?: number;
  status: string;
  is_private: boolean;
  is_free_game?: boolean;
  invite_code?: string;
  rng_seed_hash?: string;
  player_ids: number[];
  current_turn: number;
  opponent_username: string;
  opponent_display_name: string;
  created_at: string;
}

export interface MatchHistoryItem {
  id: number;
  game_code: GameCode;
  game_name: string;
  stake_amount: string;
  commission_amount: string;
  bet_amount: string;
  payout_amount: string;
  net_amount: string;
  winner_id?: number;
  is_draw: boolean;
  outcome: 'win' | 'loss' | 'draw';
  opponent_id?: number;
  opponent_username: string;
  rng_seed_hash: string;
  is_free_game?: boolean;
  tournament_id?: number;
  finished_at: string;
}

export interface MatchHistoryResponse {
  items: MatchHistoryItem[];
  limit: number;
  offset: number;
}

export interface MatchResult {
  finished: boolean;
  winner_id?: number;
  is_draw?: boolean;
  wager_eligible: boolean;
}

export interface CheckersLegalMove {
  from: [number, number];
  to: [number, number];
  capture: boolean;
}

export interface CheckersState {
  board: number[][];
  white_player_id: number;
  black_player_id: number;
  you_are: 'white' | 'black' | 'spectator';
  current_turn: number;
  move_count: number;
  must_capture: boolean;
  forced_piece?: [number, number];
  must_continue_from?: [number, number];
  legal_moves?: CheckersLegalMove[];
  finished: boolean;
  winner_id?: number;
}

export interface BuraState {
  phase: 'attack' | 'defend' | 'finished';
  current_turn: number;
  trump_suit: string;
  trump_card: string;
  hand: string[];
  opponent_card_count: number;
  deck_count: number;
  attack_cards: string[];
  own_points: number;
  tricks_played: number;
  can_declare_bura: boolean;
  finished: boolean;
  winner_id?: number;
  is_draw?: boolean;
}

export interface ChessState {
  fen: string;
  your_color: 'white' | 'black' | 'spectator';
  current_turn: number;
  legal_moves: string[];
  in_check: boolean;
  move_count: number;
  time_control_sec?: number;
  white_time_ms?: number;
  black_time_ms?: number;
  turn_started_at_unix_ms?: number;
  finished: boolean;
  winner_id?: number;
  is_draw?: boolean;
  outcome?: string;
}

export interface BracketMatch {
  round: number;
  slot: number;
  match_id?: number;
  player1?: number;
  player2?: number;
  winner_id?: number;
  loser_id?: number;
  is_bye?: boolean;
  status: string;
}

export interface BracketData {
  players: number[];
  size?: number;
  total_rounds?: number;
  rounds?: BracketMatch[][];
  champion_id?: number;
  runner_up_id?: number;
}

export interface Tournament {
  id: number;
  game_id: number;
  game_code: GameCode;
  game_name: string;
  title: string;
  entry_fee: string;
  prize_pool: string;
  max_players: number;
  player_count: number;
  status: TournamentStatus;
  starts_at: string;
  bracket_data: BracketData;
  created_at: string;
}

export interface FillBotsResponse {
  tournament: Tournament;
  bots_added: number;
}

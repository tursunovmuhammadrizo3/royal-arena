export type PokerStreet = 'waiting' | 'preflop' | 'flop' | 'turn' | 'river' | 'showdown';

export type PokerActionType =
  | 'fold'
  | 'check'
  | 'call'
  | 'raise'
  | 'all_in'
  | 'sit_out'
  | 'sit_in'
  | 'use_time_bank';

export interface PokerActionPayload {
  action: PokerActionType;
  amount?: string;
}

export interface PokerTableSummary {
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
  is_free_game?: boolean;
  occupied_seats: number;
  active_players: number;
  hand_number: number;
}

export interface PokerPot {
  label: string;
  amount: string;
  eligible_seats: number[];
  eligible_user_ids: number[];
}

export interface PokerSeat {
  seat_index: number;
  occupied: boolean;
  user_id?: number;
  username?: string;
  display_name?: string;
  is_bot?: boolean;
  stack?: string;
  street_bet?: string;
  hand_bet?: string;
  in_hand: boolean;
  folded: boolean;
  all_in: boolean;
  is_sitting_out: boolean;
  pending_stand?: boolean;
  auto_top_up?: boolean;
  time_bank_seconds?: number;
  has_cards: boolean;
  hole_cards?: string[];
  last_action?: string;
  last_action_amount?: string;
  last_payout?: string;
  last_hand_rank?: string;
  last_hand_rank_uz?: string;
  is_dealer: boolean;
  is_small_blind: boolean;
  is_big_blind: boolean;
  is_turn: boolean;
}

export interface PokerShowdown {
  hand_number: number;
  pot_total: string;
  rake_amount: string;
  community: string[];
  pots: PokerPot[];
  payouts: Record<string, string>;
  hole_cards?: Record<string, string[]>;
  hand_ranks?: Record<string, string>;
  hand_ranks_uz?: Record<string, string>;
  winning_cards?: Record<string, string[]>;
  winner_ids: number[];
  is_split_pot?: boolean;
  rng_seed_hash: string;
  rng_seed?: string;
}

export interface PokerState {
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
  is_free_game?: boolean;
  hand_number: number;
  hand_active: boolean;
  street: PokerStreet;
  dealer_seat: number;
  small_blind_seat: number;
  big_blind_seat: number;
  action_seat: number;
  current_turn: number;
  turn_deadline?: string;
  pot_total: string;
  pots: PokerPot[];
  current_bet: string;
  min_raise: string;
  to_call: string;
  min_raise_total: string;
  max_raise_total: string;
  can_check: boolean;
  can_raise: boolean;
  can_use_time_bank: boolean;
  hero_seat_index: number;
  hero_hand_label_uz?: string;
  community: string[];
  rng_seed_hash?: string;
  rng_seed?: string;
  seats: PokerSeat[];
  last_showdown?: PokerShowdown;
}

export interface PokerSitRequest {
  seat_index: number;
  buy_in: string;
  auto_top_up: boolean;
}

export interface PokerRebuyRequest {
  amount: string;
}

export interface PokerStandResult {
  table_id: number;
  status: 'stood' | 'pending_stand' | string;
  cashed_out: string;
}

export interface PokerShowdownInfo {
  hole_cards: Record<string, string[]>;
  community: string[];
  hand_ranks: Record<string, string>;
  winner_id?: number;
  is_split_pot?: boolean;
  pot: number;
}

export interface HeadsUpPokerState {
  hand_number: number;
  small_blind: number;
  big_blind: number;
  street: 'preflop' | 'flop' | 'turn' | 'river' | 'showdown';
  current_turn: number;
  pot: number;
  current_bet: number;
  min_raise: number;
  to_call: number;
  your_chips: number;
  opponent_chips: number;
  your_street_bet: number;
  opponent_street_bet: number;
  hole_cards: string[];
  opponent_hole_cards?: string[];
  community: string[];
  last_showdown?: PokerShowdownInfo;
  finished: boolean;
  winner_id?: number;
}

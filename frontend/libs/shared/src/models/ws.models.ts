import type { GameCode, MatchResult } from './domain.models';
import type { PokerActionPayload, PokerShowdown, PokerState } from './poker.models';

export interface WsStateMessage<T = unknown> {
  type: 'match_state';
  match_id: number;
  game_code: GameCode;
  turn_user_id: number;
  turn_deadline?: string;
  rng_seed_hash?: string;
  state: T;
}

export interface WsFinishedMessage<T = unknown> {
  type: 'match_finished';
  match_id: number;
  game_code: GameCode;
  result: MatchResult;
  reason: string;
  payout: string;
  is_free_game?: boolean;
  share_card_url?: string;
  share_bot_link?: string;
  rng_seed_hash?: string;
  rng_seed?: string;
  state: T;
}

export interface WsRematchOfferMessage {
  type: 'rematch_offer' | 'rematch_accepted' | 'rematch_expired';
  match_id: number;
  new_match_id?: number;
  from_user_id?: number;
  from_username?: string;
  game_code: GameCode;
  stake_amount: string;
  is_free_game: boolean;
  time_control_sec: number;
  expires_at?: string;
}

export interface WsPokerStateMessage {
  type: 'poker_state';
  table_id: number;
  state: PokerState;
}

export interface WsPokerHandFinishedMessage {
  type: 'poker_hand_finished';
  table_id: number;
  hand_number: number;
  pot_total: string;
  rake_amount: string;
  is_free_game?: boolean;
  share_card_url?: string;
  share_bot_link?: string;
  rng_seed_hash: string;
  rng_seed: string;
  showdown?: PokerShowdown;
  state: PokerState;
}

export interface WsOnlineCountMessage {
  type: 'online_count';
  count: number;
}

export interface WsLobbyUpdatedMessage {
  type: 'lobby_updated';
  game_code?: string;
  reason?: string;
}

export interface WsErrorMessage {
  type: 'error';
  match_id?: number;
  table_id?: number;
  error: string;
}

export interface WsPongMessage {
  type: 'pong';
}

export type WsServerMessage<T = unknown> =
  | WsStateMessage<T>
  | WsFinishedMessage<T>
  | WsRematchOfferMessage
  | WsPokerStateMessage
  | WsPokerHandFinishedMessage
  | WsOnlineCountMessage
  | WsLobbyUpdatedMessage
  | WsErrorMessage
  | WsPongMessage;

export interface WsJoinMatchMessage {
  type: 'join_match';
  match_id: number;
}

export interface WsSpectateMatchMessage {
  type: 'spectate_match';
  match_id: number;
}

export interface WsUnspectateMatchMessage {
  type: 'unspectate_match';
  match_id: number;
}

export interface WsMoveMessage {
  type: 'move';
  match_id: number;
  payload: unknown;
}

export interface WsForfeitMessage {
  type: 'forfeit';
  match_id: number;
}

export interface WsJoinPokerTableMessage {
  type: 'join_poker_table';
  table_id: number;
}

export interface WsLeavePokerTableMessage {
  type: 'leave_poker_table';
  table_id: number;
}

export interface WsPokerActionMessage {
  type: 'poker_action';
  table_id: number;
  payload: PokerActionPayload;
}

export interface WsPingMessage {
  type: 'ping';
}

export type WsClientMessage =
  | WsJoinMatchMessage
  | WsSpectateMatchMessage
  | WsUnspectateMatchMessage
  | WsMoveMessage
  | WsForfeitMessage
  | WsJoinPokerTableMessage
  | WsLeavePokerTableMessage
  | WsPokerActionMessage
  | WsPingMessage;

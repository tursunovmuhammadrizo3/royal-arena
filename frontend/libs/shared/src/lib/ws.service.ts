import { Injectable, inject, signal } from '@angular/core';
import type {
  PokerActionPayload,
  WsClientMessage,
  WsConnectionState,
  WsErrorMessage,
  WsFinishedMessage,
  WsLobbyUpdatedMessage,
  WsPokerHandFinishedMessage,
  WsPokerStateMessage,
  WsRematchOfferMessage,
  WsServerMessage,
  WsStateMessage,
} from '../models';
import { WS_BASE_URL } from './tokens';

const INITIAL_RECONNECT_MS = 1000;
const MAX_RECONNECT_MS = 15000;
const PING_INTERVAL_MS = 20000;

@Injectable({ providedIn: 'root' })
export class WsService {
  private readonly wsBaseUrl = inject(WS_BASE_URL);

  private socket: WebSocket | null = null;
  private activeToken: string | null = null;
  private manualClose = false;
  private reconnectDelay = INITIAL_RECONNECT_MS;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;

  readonly connected = signal<boolean>(false);
  readonly connectionState = signal<WsConnectionState>('disconnected');
  readonly onlineCount = signal<number>(0);
  readonly lastLobbyUpdated = signal<WsLobbyUpdatedMessage | null>(null);
  readonly lastMessage = signal<WsServerMessage | null>(null);
  readonly lastState = signal<WsStateMessage | null>(null);
  readonly lastFinished = signal<WsFinishedMessage | null>(null);
  readonly lastPokerState = signal<WsPokerStateMessage | null>(null);
  readonly lastPokerHandFinished = signal<WsPokerHandFinishedMessage | null>(null);
  readonly lastRematchOffer = signal<WsRematchOfferMessage | null>(null);
  readonly lastRematchAccepted = signal<WsRematchOfferMessage | null>(null);
  readonly lastRematchExpired = signal<WsRematchOfferMessage | null>(null);
  readonly lastError = signal<WsErrorMessage | null>(null);

  connect(token: string): void {
    if (!token) {
      return;
    }
    if (
      this.activeToken === token &&
      (this.socket?.readyState === WebSocket.OPEN || this.socket?.readyState === WebSocket.CONNECTING)
    ) {
      return;
    }
    this.activeToken = token;
    this.manualClose = false;
    this.reconnectDelay = INITIAL_RECONNECT_MS;
    this.clearReconnectTimer();
    this.openSocket();
  }

  disconnect(): void {
    this.manualClose = true;
    this.activeToken = null;
    this.clearReconnectTimer();
    this.stopPingTimer();
    if (this.socket) {
      this.socket.close();
      this.socket = null;
    }
    this.connected.set(false);
    this.connectionState.set('disconnected');
  }

  clearMatchSignals(): void {
    this.lastState.set(null);
    this.lastFinished.set(null);
    this.lastError.set(null);
  }

  clearPokerSignals(): void {
    this.lastPokerState.set(null);
    this.lastPokerHandFinished.set(null);
    this.lastError.set(null);
  }

  clearRematchSignals(): void {
    this.lastRematchOffer.set(null);
    this.lastRematchAccepted.set(null);
    this.lastRematchExpired.set(null);
  }

  joinMatch(matchId: number): boolean {
    return this.send({
      type: 'join_match',
      match_id: matchId,
    });
  }

  spectateMatch(matchId: number): boolean {
    return this.send({
      type: 'spectate_match',
      match_id: matchId,
    });
  }

  unspectateMatch(matchId: number): boolean {
    return this.send({
      type: 'unspectate_match',
      match_id: matchId,
    });
  }

  sendMove(matchId: number, payload: unknown): boolean {
    return this.send({
      type: 'move',
      match_id: matchId,
      payload,
    });
  }

  sendForfeit(matchId: number): boolean {
    return this.send({
      type: 'forfeit',
      match_id: matchId,
    });
  }

  joinPokerTable(tableId: number): boolean {
    return this.send({
      type: 'join_poker_table',
      table_id: tableId,
    });
  }

  leavePokerTable(tableId: number): boolean {
    return this.send({
      type: 'leave_poker_table',
      table_id: tableId,
    });
  }

  sendPokerAction(tableId: number, payload: PokerActionPayload): boolean {
    return this.send({
      type: 'poker_action',
      table_id: tableId,
      payload,
    });
  }

  send(message: WsClientMessage): boolean {
    if (this.socket?.readyState !== WebSocket.OPEN) {
      return false;
    }
    this.socket.send(JSON.stringify(message));
    return true;
  }

  private openSocket(): void {
    if (!this.activeToken) {
      return;
    }
    this.stopPingTimer();
    if (this.socket) {
      this.socket.close();
      this.socket = null;
    }

    this.connected.set(false);
    this.connectionState.set('connecting');
    const separator = this.wsBaseUrl.includes('?') ? '&' : '?';
    const ws = new WebSocket(`${this.wsBaseUrl}${separator}token=${encodeURIComponent(this.activeToken)}`);
    this.socket = ws;

    ws.onopen = () => {
      if (this.socket !== ws) {
        return;
      }
      this.reconnectDelay = INITIAL_RECONNECT_MS;
      this.connected.set(true);
      this.connectionState.set('connected');
      this.startPingTimer();
    };

    ws.onmessage = (event) => {
      if (this.socket !== ws) {
        return;
      }
      this.handleMessage(String(event.data));
    };

    ws.onclose = () => {
      if (this.socket !== ws) {
        return;
      }
      this.socket = null;
      this.stopPingTimer();
      this.connected.set(false);
      this.connectionState.set('disconnected');
      if (!this.manualClose && this.activeToken) {
        this.scheduleReconnect();
      }
    };

    ws.onerror = () => {
      ws.close();
    };
  }

  private handleMessage(raw: string): void {
    let parsed: WsServerMessage;
    try {
      parsed = JSON.parse(raw) as WsServerMessage;
    } catch {
      return;
    }

    this.lastMessage.set(parsed);
    if (parsed.type === 'match_state') {
      this.lastState.set(parsed);
    } else if (parsed.type === 'match_finished') {
      this.lastFinished.set(parsed);
    } else if (parsed.type === 'poker_state') {
      this.lastPokerState.set(parsed);
    } else if (parsed.type === 'poker_hand_finished') {
      this.lastPokerHandFinished.set(parsed);
    } else if (parsed.type === 'online_count') {
      this.onlineCount.set(parsed.count);
    } else if (parsed.type === 'lobby_updated') {
      this.lastLobbyUpdated.set(parsed);
    } else if (parsed.type === 'rematch_offer') {
      this.lastRematchOffer.set(parsed);
    } else if (parsed.type === 'rematch_accepted') {
      this.lastRematchAccepted.set(parsed);
    } else if (parsed.type === 'rematch_expired') {
      this.lastRematchExpired.set(parsed);
    } else if (parsed.type === 'error') {
      this.lastError.set(parsed);
    }
  }

  private scheduleReconnect(): void {
    this.clearReconnectTimer();
    const delay = this.reconnectDelay;
    this.reconnectDelay = Math.min(this.reconnectDelay * 2, MAX_RECONNECT_MS);
    this.reconnectTimer = setTimeout(() => {
      this.openSocket();
    }, delay);
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private startPingTimer(): void {
    this.stopPingTimer();
    this.pingTimer = setInterval(() => {
      this.send({ type: 'ping' });
    }, PING_INTERVAL_MS);
  }

  private stopPingTimer(): void {
    if (this.pingTimer !== null) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }
}

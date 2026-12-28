import { Component, OnDestroy, OnInit, computed, effect, inject, signal } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Subscription, firstValueFrom } from 'rxjs';
import {
  ApiService,
  AvatarTimerComponent,
  BuraState,
  CheckersState,
  ChessState,
  GameCode,
  HeadsUpPokerState,
  RematchResponse,
  SkeletonComponent,
  ToastService,
  TranslatePipe,
  TranslateService,
  WsFinishedMessage,
  WsService,
  WsStateMessage,
} from '@shared';
import { extractErrorCode, extractErrorMessage } from '../../core/errors';
import { isSpectatorWsState } from '../../core/game-routes';
import { calcDuelPayout, formatTon } from '../../core/money';
import { GAME_COMMISSIONS_BPS, GAME_LABELS, SessionService } from '../../core/session.service';
import { cleanHandle } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';
import { BuraTableComponent } from './components/bura-table/bura-table.component';
import { CheckersBoardComponent } from './components/checkers-board/checkers-board.component';
import { ChessBoardComponent } from './components/chess-board/chess-board.component';
import { MatchSheetsComponent } from './components/match-sheets/match-sheets.component';
import { RematchSheetComponent } from './components/rematch-sheet/rematch-sheet.component';
import { PokerTableComponent } from './poker-table.component';

const DEFAULT_TURN_SECONDS = 30;
const REMATCH_COUNTDOWN_SECONDS = 15;
const QUICK_REACTIONS = ['Zo‘r!', 'Omad!', 'Tezroq', 'Voy!'] as const;

@Component({
  selector: 'app-match',
  standalone: true,
  imports: [
    AvatarTimerComponent,
    BuraTableComponent,
    CheckersBoardComponent,
    ChessBoardComponent,
    PokerTableComponent,
    MatchSheetsComponent,
    RematchSheetComponent,
    SkeletonComponent,
    TranslatePipe,
  ],
  templateUrl: './match.component.html',
  styleUrl: './match.component.scss',
})
export class MatchComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly ws = inject(WsService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);
  readonly session = inject(SessionService);

  readonly quickReactions = QUICK_REACTIONS;

  readonly matchId = signal<number>(0);
  readonly spectateQuery = signal<boolean>(false);
  readonly gameCode = signal<GameCode | null>(null);
  readonly currentState = signal<unknown | null>(null);
  readonly turnUserId = signal<number>(0);
  readonly turnDeadlineMs = signal<number>(0);
  readonly turnTotalSeconds = signal<number>(DEFAULT_TURN_SECONDS);
  readonly secondsLeft = signal<number>(0);
  readonly finishedMessage = signal<WsFinishedMessage | null>(null);
  readonly moveError = signal<string>('');
  readonly cachedStakeRaw = signal<string>('0');
  readonly cachedIsFree = signal<boolean>(false);
  readonly activeRngHash = signal<string>('');

  readonly menuOpen = signal<boolean>(false);
  readonly fairPlayOpen = signal<boolean>(false);
  readonly helpOpen = signal<boolean>(false);
  readonly rematchOpen = signal<boolean>(false);
  readonly rematchSeconds = signal<number>(REMATCH_COUNTDOWN_SECONDS);
  readonly rematchSubmitting = signal<boolean>(false);
  readonly rematchOffered = signal<boolean>(false);
  readonly incomingRematchFrom = signal<string>('');
  readonly reactionsOpen = signal<boolean>(false);
  readonly activeReaction = signal<string>('');

  private routeSub: Subscription | null = null;
  private countdownTimer: ReturnType<typeof setInterval> | null = null;
  private rematchTimer: ReturnType<typeof setInterval> | null = null;
  private errorTimer: ReturnType<typeof setTimeout> | null = null;
  private reactionTimer: ReturnType<typeof setTimeout> | null = null;
  private lastConnected = false;

  readonly myUserId = computed(() => this.session.user()?.id ?? 0);
  readonly isSpectator = computed(
    () => this.spectateQuery() || isSpectatorWsState(this.currentState()),
  );
  readonly isMyTurn = computed(
    () => !this.isSpectator() && !!this.currentState() && this.turnUserId() === this.myUserId() && !this.finishedMessage(),
  );
  readonly isOpponentTurn = computed(
    () => !this.isSpectator() && !!this.currentState() && this.turnUserId() > 0 && this.turnUserId() !== this.myUserId() && !this.finishedMessage(),
  );

  readonly gameLabel = computed(() => {
    const code = this.gameCode();
    return code ? (GAME_LABELS[code] ?? code) : 'O‘yin';
  });

  readonly activeMatchSummary = computed(() =>
    this.session.activeMatches().find((item) => item.id === this.matchId()) ?? null,
  );

  readonly opponentName = computed(() => {
    const summary = this.activeMatchSummary();
    if (summary) {
      const display = summary.opponent_display_name?.trim();
      if (display) {
        return display;
      }
      const handle = cleanHandle(summary.opponent_username);
      if (handle) {
        return `@${handle}`;
      }
    }
    const match = this.session.activeMatch();
    if (match && match.id === this.matchId()) {
      const oppId = match.player_ids.find((id) => id !== this.myUserId());
      if (oppId) {
        return `Raqib #${oppId}`;
      }
    }
    return `Raqib`;
  });

  readonly stakeRaw = computed(() => {
    const cached = this.cachedStakeRaw();
    if (cached && cached !== '0') {
      return cached;
    }
    const match = this.session.activeMatch();
    if (match && match.id === this.matchId()) {
      return match.stake_amount;
    }
    const summary = this.activeMatchSummary();
    if (summary) {
      return summary.stake_amount;
    }
    return '0';
  });

  readonly isFreeMatch = computed(
    () => this.cachedIsFree() || Boolean(this.finishedMessage()?.is_free_game),
  );

  readonly netPotDisplay = computed(() => {
    if (this.isFreeMatch()) {
      return '0';
    }
    const code = this.gameCode() ?? 'bura';
    const preview = calcDuelPayout(this.stakeRaw(), GAME_COMMISSIONS_BPS[code]);
    if (preview) {
      return preview.netPayout;
    }
    return formatTon(this.stakeRaw());
  });

  readonly turnStatusLabel = computed(() => {
    this.i18n.lang();
    if (this.finishedMessage()) {
      return this.i18n.t('match.finished');
    }
    if (this.isSpectator()) {
      return this.i18n.t('spectate.badge');
    }
    return this.isMyTurn() ? this.i18n.t('match.your_turn') : this.i18n.t('match.opp_thinking');
  });

  constructor() {
    effect(() => {
      const connected = this.ws.connected();
      const id = this.matchId();
      if (connected && !this.lastConnected && id > 0) {
        if (this.spectateQuery()) {
          this.ws.spectateMatch(id);
        } else {
          this.ws.joinMatch(id);
        }
      }
      this.lastConnected = connected;
    });

    effect(() => {
      const msg = this.ws.lastState();
      if (msg && msg.match_id === this.matchId()) {
        this.applyStateMessage(msg);
      }
    });

    effect(() => {
      const msg = this.ws.lastFinished();
      if (msg && msg.match_id === this.matchId() && !this.finishedMessage()) {
        this.handleFinished(msg);
      }
    });

    effect(() => {
      const offer = this.ws.lastRematchOffer();
      if (!offer || offer.match_id !== this.matchId() || offer.from_user_id === this.myUserId()) {
        return;
      }
      const handle = cleanHandle(offer.from_username);
      const fromName = handle ? `@${handle}` : 'соперник';
      this.incomingRematchFrom.set(fromName);
      this.rematchOffered.set(false);
      this.rematchOpen.set(true);
      this.startRematchCountdown(offer.expires_at);
      this.telegram.haptic('medium');
      this.toast.info(`${fromName} предлагает реванш!`);
      this.ws.lastRematchOffer.set(null);
    });

    effect(() => {
      const expired = this.ws.lastRematchExpired();
      if (!expired || expired.match_id !== this.matchId()) {
        return;
      }
      this.rematchOffered.set(false);
      this.incomingRematchFrom.set('');
      this.stopRematchCountdown();
      this.toast.info('Время предложения реванша истекло.');
      this.ws.lastRematchExpired.set(null);
    });

    effect(() => {
      const err = this.ws.lastError();
      if (err && (!err.match_id || err.match_id === this.matchId())) {
        this.telegram.haptic('error');
        this.showMoveError(err.error);
      }
    });
  }

  ngOnInit(): void {
    this.routeSub = this.route.paramMap.subscribe((params) => {
      const idParam = Number(params.get('id'));
      if (!Number.isFinite(idParam) || idParam <= 0) {
        void this.router.navigate(['/lobby']);
        return;
      }
      const prevId = this.matchId();
      if (prevId > 0 && prevId !== idParam && this.spectateQuery()) {
        this.ws.unspectateMatch(prevId);
      }
      const spectateFlag = this.route.snapshot.queryParamMap.get('spectate') === '1';
      this.spectateQuery.set(spectateFlag);
      this.initializeMatch(idParam);
      if (spectateFlag) {
        this.ws.spectateMatch(idParam);
      }
    });
  }

  ngOnDestroy(): void {
    const id = this.matchId();
    if (id > 0 && this.spectateQuery()) {
      this.ws.unspectateMatch(id);
      this.ws.clearMatchSignals();
    }
    this.telegram.enableClosingConfirmation(false);
    this.routeSub?.unsubscribe();
    this.stopCountdown();
    this.stopRematchCountdown();
    this.clearTimers();
  }

  asBura(): BuraState {
    return this.currentState() as BuraState;
  }

  asCheckers(): CheckersState {
    return this.currentState() as CheckersState;
  }

  asChess(): ChessState {
    return this.currentState() as ChessState;
  }

  asPoker(): HeadsUpPokerState {
    return this.currentState() as HeadsUpPokerState;
  }

  openMenu(): void {
    this.telegram.haptic('light');
    this.reactionsOpen.set(false);
    this.menuOpen.set(true);
  }

  openFairPlaySheet(): void {
    this.menuOpen.set(false);
    this.fairPlayOpen.set(true);
  }

  openHelpSheet(): void {
    this.menuOpen.set(false);
    this.helpOpen.set(true);
  }

  toggleReactions(): void {
    this.telegram.haptic('light');
    this.reactionsOpen.update((open) => !open);
  }

  sendQuickReaction(phrase: string): void {
    this.telegram.haptic('light');
    this.reactionsOpen.set(false);
    this.activeReaction.set(phrase);
    if (this.reactionTimer !== null) {
      clearTimeout(this.reactionTimer);
    }
    this.reactionTimer = setTimeout(() => {
      this.activeReaction.set('');
    }, 2200);
  }

  sendMove(payload: unknown): void {
    if (this.isSpectator()) {
      return;
    }
    this.moveError.set('');
    const sent = this.ws.sendMove(this.matchId(), payload);
    if (!sent) {
      this.telegram.haptic('error');
      this.showMoveError('Aloqa uzilgan. Qayta ulanish kutilmoqda.');
    }
  }

  confirmForfeit(): void {
    if (this.isSpectator()) {
      this.menuOpen.set(false);
      return;
    }
    this.menuOpen.set(false);
    const sent = this.ws.sendForfeit(this.matchId());
    if (!sent) {
      this.telegram.haptic('error');
      this.showMoveError('Taslim bo‘lish so‘rovi yuborilmadi.');
    }
  }

  async requestRematch(): Promise<void> {
    const id = this.matchId();
    if (!id || this.rematchSubmitting()) {
      return;
    }
    this.rematchSubmitting.set(true);
    try {
      const res = await firstValueFrom(
        this.api.post<RematchResponse>(`/api/v1/matches/${id}/rematch`, {}),
      );
      if (res.status === 'started' && res.match_id) {
        this.telegram.haptic('success');
        this.session.activeMatch.set({
          id: res.match_id,
          game_code: res.game_code,
          stake_amount: res.stake_amount,
          is_free_game: res.is_free_game,
          time_control_sec: res.time_control_sec,
          status: 'active',
          player_ids: [this.myUserId(), res.opponent_id],
          current_turn: 0,
          created_at: new Date().toISOString(),
        });
        this.ws.clearMatchSignals();
        this.ws.clearRematchSignals();
        await Promise.all([
          this.session.refreshWallet(),
          this.session.refreshProfile(),
          this.session.refreshActiveMatches(),
        ]);
        await this.router.navigate(['/match', res.match_id]);
        return;
      }
      this.telegram.haptic('medium');
      this.rematchOffered.set(true);
      this.incomingRematchFrom.set('');
      this.startRematchCountdown(res.expires_at);
      this.toast.success('Предложение реванша отправлено!');
    } catch (err) {
      if (extractErrorCode(err) === 'FREE_GAMES_LIMIT_REACHED') {
        this.session.openFreeLimitSheet();
      } else {
        this.telegram.haptic('error');
        this.toast.error(extractErrorMessage(err, 'Не удалось запросить реванш.'));
      }
    } finally {
      this.rematchSubmitting.set(false);
    }
  }

  async backToLobby(): Promise<void> {
    const id = this.matchId();
    if (id > 0 && this.spectateQuery()) {
      this.ws.unspectateMatch(id);
    }
    this.telegram.enableClosingConfirmation(false);
    this.stopCountdown();
    this.stopRematchCountdown();
    this.session.activeMatch.set(null);
    this.ws.clearMatchSignals();
    await this.session.refreshWallet();
    await this.router.navigate(['/lobby']);
  }

  private initializeMatch(idParam: number): void {
    this.stopCountdown();
    this.stopRematchCountdown();
    this.matchId.set(idParam);
    this.finishedMessage.set(null);
    this.rematchOpen.set(false);
    this.menuOpen.set(false);
    this.fairPlayOpen.set(false);
    this.helpOpen.set(false);
    this.reactionsOpen.set(false);
    this.moveError.set('');
    this.currentState.set(null);
    this.turnUserId.set(0);
    this.turnDeadlineMs.set(0);
    this.turnTotalSeconds.set(DEFAULT_TURN_SECONDS);
    this.secondsLeft.set(0);
    this.cachedStakeRaw.set('0');
    this.cachedIsFree.set(false);
    this.rematchOffered.set(false);
    this.incomingRematchFrom.set('');
    this.activeRngHash.set('');

    this.telegram.enableClosingConfirmation(!this.spectateQuery());

    const active = this.session.activeMatch();
    if (active && active.id === idParam) {
      this.gameCode.set(active.game_code);
      this.turnUserId.set(active.current_turn);
      this.cachedStakeRaw.set(active.stake_amount);
      this.cachedIsFree.set(Boolean(active.is_free_game));
      if (active.rng_seed_hash) {
        this.activeRngHash.set(active.rng_seed_hash);
      }
    } else {
      const summary = this.session.activeMatches().find((item) => item.id === idParam);
      if (summary) {
        this.gameCode.set(summary.game_code);
        this.turnUserId.set(summary.current_turn);
        this.cachedStakeRaw.set(summary.stake_amount);
        this.cachedIsFree.set(Boolean(summary.is_free_game));
        if (summary.rng_seed_hash) {
          this.activeRngHash.set(summary.rng_seed_hash);
        }
      }
      void this.hydrateMatchSummary(idParam);
    }

    const latest = this.ws.lastState();
    if (latest && latest.match_id === idParam) {
      this.applyStateMessage(latest);
    }

    const latestFinished = this.ws.lastFinished();
    if (latestFinished && latestFinished.match_id === idParam) {
      this.handleFinished(latestFinished);
      return;
    }

    this.countdownTimer = setInterval(() => {
      this.updateCountdown();
    }, 500);
  }

  private async hydrateMatchSummary(matchId: number): Promise<void> {
    const items = await this.session.refreshActiveMatches();
    if (this.matchId() !== matchId) {
      return;
    }
    const found = items.find((item) => item.id === matchId);
    if (!found) {
      return;
    }
    if (!this.gameCode()) {
      this.gameCode.set(found.game_code);
    }
    if (this.cachedStakeRaw() === '0' && found.stake_amount) {
      this.cachedStakeRaw.set(found.stake_amount);
    }
    if (found.is_free_game) {
      this.cachedIsFree.set(true);
    }
    if (!this.activeRngHash() && found.rng_seed_hash) {
      this.activeRngHash.set(found.rng_seed_hash);
    }
  }

  private applyStateMessage(msg: WsStateMessage): void {
    this.gameCode.set(msg.game_code);
    this.currentState.set(msg.state);
    this.turnUserId.set(msg.turn_user_id);
    if (msg.rng_seed_hash) {
      this.activeRngHash.set(msg.rng_seed_hash);
    }
    if (msg.turn_deadline) {
      const ms = Date.parse(msg.turn_deadline);
      if (Number.isFinite(ms)) {
        this.turnDeadlineMs.set(ms);
        const span = Math.max(10, Math.ceil((ms - Date.now()) / 1000));
        this.turnTotalSeconds.set(Math.max(DEFAULT_TURN_SECONDS, span));
      } else {
        this.turnDeadlineMs.set(0);
      }
    } else {
      this.turnDeadlineMs.set(0);
    }
    this.updateCountdown();
  }

  private handleFinished(msg: WsFinishedMessage): void {
    this.finishedMessage.set(msg);
    this.gameCode.set(msg.game_code);
    this.currentState.set(msg.state);
    if (msg.is_free_game) {
      this.cachedIsFree.set(true);
    }
    if (msg.rng_seed_hash) {
      this.activeRngHash.set(msg.rng_seed_hash);
    }
    this.menuOpen.set(false);
    this.reactionsOpen.set(false);
    this.stopCountdown();
    this.telegram.enableClosingConfirmation(false);
    if (!this.isSpectator()) {
      this.rematchOpen.set(true);
      this.startRematchCountdown();
      if (msg.result.is_draw) {
        this.telegram.haptic('medium');
      } else if (msg.result.winner_id === this.myUserId()) {
        this.telegram.haptic('success');
      } else {
        this.telegram.haptic('error');
      }
      void Promise.all([this.session.refreshWallet(), this.session.refreshProfile()]);
    }
  }

  private updateCountdown(): void {
    const deadline = this.turnDeadlineMs();
    if (!deadline || this.finishedMessage()) {
      this.secondsLeft.set(0);
      return;
    }
    const diff = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
    this.secondsLeft.set(diff);
  }

  private startRematchCountdown(expiresAt?: string): void {
    this.stopRematchCountdown();
    let initial = REMATCH_COUNTDOWN_SECONDS;
    if (expiresAt) {
      const parsed = Date.parse(expiresAt);
      if (Number.isFinite(parsed)) {
        initial = Math.max(1, Math.min(REMATCH_COUNTDOWN_SECONDS, Math.ceil((parsed - Date.now()) / 1000)));
      }
    }
    this.rematchSeconds.set(initial);
    this.rematchTimer = setInterval(() => {
      const next = this.rematchSeconds() - 1;
      if (next <= 0) {
        this.rematchSeconds.set(0);
        this.stopRematchCountdown();
        return;
      }
      this.rematchSeconds.set(next);
    }, 1000);
  }

  private stopCountdown(): void {
    if (this.countdownTimer !== null) {
      clearInterval(this.countdownTimer);
      this.countdownTimer = null;
    }
  }

  private stopRematchCountdown(): void {
    if (this.rematchTimer !== null) {
      clearInterval(this.rematchTimer);
      this.rematchTimer = null;
    }
  }

  private clearTimers(): void {
    if (this.errorTimer !== null) {
      clearTimeout(this.errorTimer);
      this.errorTimer = null;
    }
    if (this.reactionTimer !== null) {
      clearTimeout(this.reactionTimer);
      this.reactionTimer = null;
    }
  }

  private showMoveError(message: string): void {
    this.moveError.set(message);
    if (this.errorTimer !== null) {
      clearTimeout(this.errorTimer);
    }
    this.errorTimer = setTimeout(() => {
      this.moveError.set('');
    }, 3500);
  }
}

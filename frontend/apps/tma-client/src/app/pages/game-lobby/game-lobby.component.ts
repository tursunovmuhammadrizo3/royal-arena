import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription, firstValueFrom } from 'rxjs';
import {
  ApiService,
  BottomSheetComponent,
  CreateTableRequest,
  GameCode,
  GameHistoryItem,
  GameHistoryResponse,
  ItemsResponse,
  LiveMatchItem,
  MatchInfo,
  PokerTableSummary,
  SkeletonComponent,
  TableSummary,
  ToastService,
  TonPipe,
  TranslatePipe,
  TranslateService,
  UserAvatarComponent,
  WsService,
  formatTon,
  isPositiveTon,
  parseNanoTon,
} from '@shared';
import { environment } from '../../../environments/environment';
import { extractErrorCode, extractErrorMessage } from '../../core/errors';
import { GameIconComponent } from '../../core/game-icon.component';
import { resolveGameCodeFromSlug } from '../../core/game-routes';
import { calcDuelPayout, compareTon } from '../../core/money';
import { GAME_COMMISSIONS_BPS, SessionService } from '../../core/session.service';
import { cleanHandle, copyTextToClipboard } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

type GameLobbyTab = 'open' | 'live' | 'history';
type PokerFilter = 'all' | '5' | '9' | 'open';
type ChessTimeFilter = 'all' | '180' | '300' | '600';
type StakeFilter = 'all' | 'low' | 'mid' | 'high';
type HistoryScope = 'all' | 'mine';

const MIN_STAKE_TON = '0.1';
const MIN_STAKE_NANO = 100_000_000n;
const CREATE_STAKES = ['0.1', '0.25', '0.5', '1', '2', '5'];
const QUICK_STAKES = ['0.1', '0.25', '0.5', '1'];
const TIME_CONTROLS = [
  { sec: 180, filter: '180' as ChessTimeFilter, labelKey: 'gamelobby.time_3', kind: 'bolt' as const },
  { sec: 300, filter: '300' as ChessTimeFilter, labelKey: 'gamelobby.time_5', kind: 'flame' as const },
  { sec: 600, filter: '600' as ChessTimeFilter, labelKey: 'gamelobby.time_10', kind: 'clock' as const },
];

@Component({
  selector: 'app-game-lobby',
  standalone: true,
  imports: [
    CommonModule,
    FormsModule,
    RouterLink,
    BottomSheetComponent,
    GameIconComponent,
    UserAvatarComponent,
    SkeletonComponent,
    TonPipe,
    TranslatePipe,
  ],
  templateUrl: './game-lobby.component.html',
  styleUrl: './game-lobby.component.scss',
})
export class GameLobbyComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);
  private readonly ws = inject(WsService);
  readonly session = inject(SessionService);

  constructor() {
    effect(() => {
      const lobbyEvt = this.ws.lastLobbyUpdated();
      if (!lobbyEvt) {
        return;
      }
      if (!lobbyEvt.game_code || lobbyEvt.game_code === this.gameCode()) {
        if (this.activeTab() === 'open') {
          void this.loadOpenTables(true);
        } else if (this.activeTab() === 'live') {
          void this.loadLiveMatches(true);
        }
      }
    });
  }

  private routeSub: Subscription | null = null;
  private pollTimer: ReturnType<typeof setInterval> | null = null;
  private clockTimer: ReturnType<typeof setInterval> | null = null;

  readonly createStakes = CREATE_STAKES;
  readonly quickStakes = QUICK_STAKES;
  readonly timeControls = TIME_CONTROLS;

  readonly gameCode = signal<GameCode>('poker');
  readonly activeTab = signal<GameLobbyTab>('open');
  readonly pokerFilter = signal<PokerFilter>('all');
  readonly chessTimeFilter = signal<ChessTimeFilter>('all');
  readonly stakeFilter = signal<StakeFilter>('all');
  readonly historyScope = signal<HistoryScope>('all');

  readonly pokerTables = signal<PokerTableSummary[]>([]);
  readonly duelTables = signal<TableSummary[]>([]);
  readonly liveMatches = signal<LiveMatchItem[]>([]);
  readonly historyItems = signal<GameHistoryItem[]>([]);

  readonly loadingOpen = signal<boolean>(true);
  readonly loadingLive = signal<boolean>(false);
  readonly loadingHistory = signal<boolean>(false);
  readonly submitting = signal<boolean>(false);
  readonly nowMs = signal<number>(Date.now());

  readonly createSheetOpen = signal<boolean>(false);
  readonly createIsFree = signal<boolean>(false);
  readonly createStake = signal<string>('1');
  readonly createTimeSec = signal<number>(300);

  readonly privateSheetOpen = signal<boolean>(false);
  readonly privateIsFree = signal<boolean>(false);
  readonly privateStake = signal<string>('1');
  readonly privateTimeSec = signal<number>(300);
  readonly createdPrivateCode = signal<string>('');
  readonly privateStakeDisplay = signal<string>('1');
  readonly privateCreatedIsFree = signal<boolean>(false);
  readonly joinCodeInput = signal<string>('');

  readonly fairPlayItem = signal<GameHistoryItem | null>(null);
  readonly copiedKey = signal<string>('');

  readonly isPoker = computed(() => this.gameCode() === 'poker');
  readonly isChess = computed(() => this.gameCode() === 'chess');
  readonly myUserId = computed(() => this.session.user()?.id ?? 0);

  readonly gameTitle = computed(() => {
    this.i18n.lang();
    const code = this.gameCode();
    return code === 'poker' ? this.i18n.t('game.poker_full') : this.i18n.t(`game.${code}`);
  });

  readonly liveSummaryCount = computed(() => {
    if (this.isPoker()) {
      return this.pokerTables().reduce((sum, t) => sum + (t.occupied_seats ?? 0), 0);
    }
    return this.duelTables().length + this.liveMatches().length;
  });

  readonly liveSummaryLabel = computed(() => {
    this.i18n.lang();
    const count = this.liveSummaryCount();
    return this.isPoker()
      ? this.i18n.t('lobby.players_count', { count })
      : this.i18n.t('lobby.tables_count', { count });
  });

  readonly hasZeroBalance = computed(() => (parseNanoTon(this.session.balanceText()) ?? 0n) === 0n);

  readonly firstOpenPokerTable = computed(() => {
    const tables = this.pokerTables().filter((t) => t.occupied_seats < t.max_seats);
    if (this.hasZeroBalance()) {
      return tables.find((t) => t.is_free_game) ?? tables[0] ?? null;
    }
    return tables[0] ?? null;
  });

  readonly filteredPokerTables = computed(() => {
    const filter = this.pokerFilter();
    let tables = [...this.pokerTables()];
    if (filter === '5') {
      tables = tables.filter((t) => t.max_seats === 5);
    } else if (filter === '9') {
      tables = tables.filter((t) => t.max_seats === 9);
    } else if (filter === 'open') {
      tables = tables.filter((t) => t.occupied_seats < t.max_seats);
    }
    tables.sort((a, b) => Number(Boolean(b.is_free_game)) - Number(Boolean(a.is_free_game)));
    return tables;
  });

  readonly filteredDuelTables = computed(() => {
    const list = this.duelTables();
    if (this.isChess()) {
      const filter = this.chessTimeFilter();
      if (filter === 'all') {
        return list;
      }
      const targetSec = Number(filter);
      return list.filter((t) => (t.time_control_sec || 300) === targetSec);
    }

    const stakeF = this.stakeFilter();
    if (stakeF === 'all') {
      return list;
    }
    const oneTon = 1_000_000_000n;
    const fiveTon = 5_000_000_000n;
    return list.filter((t) => {
      const nano = parseNanoTon(t.stake_amount) ?? 0n;
      if (stakeF === 'low') {
        return nano <= oneTon;
      }
      if (stakeF === 'mid') {
        return nano > oneTon && nano <= fiveTon;
      }
      return nano > fiveTon;
    });
  });

  readonly createPreview = computed(() =>
    calcDuelPayout(this.createStake(), GAME_COMMISSIONS_BPS[this.gameCode()]),
  );

  readonly privatePreview = computed(() =>
    calcDuelPayout(this.privateStake(), GAME_COMMISSIONS_BPS[this.gameCode()]),
  );

  ngOnInit(): void {
    this.routeSub = this.route.paramMap.subscribe((params) => {
      const resolved = resolveGameCodeFromSlug(params.get('code'));
      if (!resolved) {
        void this.router.navigate(['/lobby']);
        return;
      }
      this.gameCode.set(resolved);
      this.activeTab.set('open');
      this.pokerFilter.set('all');
      this.chessTimeFilter.set('all');
      this.stakeFilter.set('all');
      this.historyScope.set('all');
      this.liveMatches.set([]);
      this.historyItems.set([]);
      const stakeParam = this.route.snapshot.queryParamMap.get('stake')?.trim() ?? '';
      if (stakeParam) {
        const parsedStake = parseNanoTon(stakeParam);
        if (parsedStake !== null && parsedStake > 0n) {
          const normalizedStake = parsedStake < MIN_STAKE_NANO ? MIN_STAKE_TON : stakeParam;
          this.createStake.set(normalizedStake);
          this.privateStake.set(normalizedStake);
        }
      }
      void this.loadOpenTables(false);
      void this.loadLiveMatches(true);
    });

    this.pollTimer = setInterval(() => {
      if (this.activeTab() === 'open') {
        void this.loadOpenTables(true);
      } else if (this.activeTab() === 'live') {
        void this.loadLiveMatches(true);
      }
    }, 10000);

    this.clockTimer = setInterval(() => {
      if (this.activeTab() === 'live' && this.isChess()) {
        this.nowMs.set(Date.now());
      }
    }, 1000);
  }

  ngOnDestroy(): void {
    this.routeSub?.unsubscribe();
    if (this.pollTimer !== null) {
      clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
    if (this.clockTimer !== null) {
      clearInterval(this.clockTimer);
      this.clockTimer = null;
    }
  }

  setTab(tab: GameLobbyTab): void {
    this.telegram.haptic('light');
    this.activeTab.set(tab);
    if (tab === 'open') {
      void this.loadOpenTables(true);
    } else if (tab === 'live') {
      void this.loadLiveMatches(false);
    } else {
      void this.loadHistory(false);
    }
  }

  setPokerFilter(filter: PokerFilter): void {
    this.telegram.haptic('light');
    this.pokerFilter.set(filter);
  }

  setChessTimeFilter(filter: ChessTimeFilter): void {
    this.telegram.haptic('light');
    this.chessTimeFilter.set(filter);
  }

  setStakeFilter(filter: StakeFilter): void {
    this.telegram.haptic('light');
    this.stakeFilter.set(filter);
  }

  setHistoryScope(scope: HistoryScope): void {
    if (this.historyScope() === scope) {
      return;
    }
    this.telegram.haptic('light');
    this.historyScope.set(scope);
    void this.loadHistory(false);
  }

  onPrimaryAction(): void {
    this.telegram.haptic('light');
    if (this.isPoker()) {
      const target = this.firstOpenPokerTable();
      if (target) {
        void this.router.navigate(['/poker', target.id]);
      } else {
        this.toast.info(this.i18n.t('gamelobby.no_open_poker'));
      }
      return;
    }
    this.createIsFree.set(false);
    this.createStake.set('1');
    this.createTimeSec.set(300);
    this.createSheetOpen.set(true);
  }

  openPrivateSheet(): void {
    if (this.isPoker()) {
      return;
    }
    this.telegram.haptic('light');
    this.privateIsFree.set(false);
    this.privateStake.set('1');
    this.privateTimeSec.set(300);
    this.createdPrivateCode.set('');
    this.privateCreatedIsFree.set(false);
    this.privateSheetOpen.set(true);
  }

  selectCreateFree(): void {
    if (this.session.freeGamesRemaining() <= 0) {
      this.session.openFreeLimitSheet();
      return;
    }
    this.telegram.haptic('light');
    this.createIsFree.set(true);
  }

  selectCreateStake(stake: string): void {
    this.telegram.haptic('light');
    this.createIsFree.set(false);
    this.createStake.set(stake);
  }

  selectPrivateFree(): void {
    if (this.session.freeGamesRemaining() <= 0) {
      this.session.openFreeLimitSheet();
      return;
    }
    this.telegram.haptic('light');
    this.privateIsFree.set(true);
  }

  selectPrivateStake(stake: string): void {
    this.telegram.haptic('light');
    this.privateIsFree.set(false);
    this.privateStake.set(stake);
  }

  formatChips(raw: string): string {
    const num = Number(raw);
    if (!Number.isFinite(num)) {
      return raw;
    }
    return Math.round(num).toLocaleString('ru-RU');
  }

  seatDots(maxSeats: number): number[] {
    return Array.from({ length: maxSeats }, (_, idx) => idx);
  }

  handleClean(raw: string | undefined | null): string {
    return cleanHandle(raw);
  }

  formatTimeBadge(sec: number | undefined): { label: string; kind: 'bolt' | 'flame' | 'clock' } {
    const val = sec === 180 || sec === 600 ? sec : 300;
    if (val === 180) {
      return { label: this.i18n.t('gamelobby.time_3'), kind: 'bolt' };
    }
    if (val === 600) {
      return { label: this.i18n.t('gamelobby.time_10'), kind: 'clock' };
    }
    return { label: this.i18n.t('gamelobby.time_5'), kind: 'flame' };
  }

  formatLiveClockMs(baseMs: number, fallbackSec: number): string {
    const ms = Math.max(0, baseMs > 0 ? baseMs : fallbackSec * 1000);
    const totalSec = Math.floor(ms / 1000);
    const mins = Math.floor(totalSec / 60);
    const secs = totalSec % 60;
    return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  }

  duelPayoutText(table: TableSummary): string {
    if (table.net_payout) {
      return formatTon(table.net_payout, 2);
    }
    const preview = calcDuelPayout(table.stake_amount, GAME_COMMISSIONS_BPS[table.game_code]);
    return preview?.netPayout ?? formatTon(table.stake_amount, 2);
  }

  isBelowMinStake(stakeRaw: string): boolean {
    const nano = parseNanoTon(stakeRaw.trim());
    return nano === null || nano < MIN_STAKE_NANO;
  }

  onStakeInputChange(value: string | number | null | undefined, target: 'create' | 'private'): void {
    const normalized = value === null || value === undefined ? '' : String(value);
    if (target === 'create') {
      this.createIsFree.set(false);
      this.createStake.set(normalized);
      return;
    }
    this.privateIsFree.set(false);
    this.privateStake.set(normalized);
  }

  isInsufficient(stakeRaw: string): boolean {
    if (!isPositiveTon(stakeRaw)) {
      return false;
    }
    return compareTon(stakeRaw, this.session.balanceText()) > 0;
  }

  async loadOpenTables(silent: boolean): Promise<void> {
    if (!silent) {
      this.loadingOpen.set(true);
    }
    const code = this.gameCode();
    try {
      void this.session.refreshProfile();
      if (code === 'poker') {
        const resp = await firstValueFrom(
          this.api.get<ItemsResponse<PokerTableSummary>>('/api/v1/poker/tables'),
        );
        if (this.gameCode() === code) {
          this.pokerTables.set(resp.items ?? []);
        }
      } else {
        const resp = await firstValueFrom(
          this.api.get<ItemsResponse<TableSummary>>('/api/v1/games/tables', { game_code: code }),
        );
        if (this.gameCode() === code) {
          this.duelTables.set(resp.items ?? []);
        }
      }
    } catch {
      if (!silent) {
        this.toast.error(this.i18n.t('profile.load_err'));
      }
    } finally {
      this.loadingOpen.set(false);
    }
  }

  async loadLiveMatches(silent: boolean): Promise<void> {
    if (!silent) {
      this.loadingLive.set(true);
    }
    const code = this.gameCode();
    try {
      const resp = await firstValueFrom(
        this.api.get<ItemsResponse<LiveMatchItem>>(`/api/v1/games/${code}/live`),
      );
      if (this.gameCode() === code) {
        this.liveMatches.set(resp.items ?? []);
      }
    } catch {
      if (!silent) {
        this.toast.error(this.i18n.t('profile.load_err'));
      }
    } finally {
      this.loadingLive.set(false);
    }
  }

  async loadHistory(silent: boolean): Promise<void> {
    if (!silent) {
      this.loadingHistory.set(true);
    }
    const code = this.gameCode();
    const scope = this.historyScope();
    try {
      const resp = await firstValueFrom(
        this.api.get<GameHistoryResponse>(`/api/v1/games/${code}/history`, {
          scope,
          limit: 30,
        }),
      );
      if (this.gameCode() === code && this.historyScope() === scope) {
        this.historyItems.set(resp.items ?? []);
      }
    } catch {
      if (!silent) {
        this.toast.error(this.i18n.t('profile.history_err'));
      }
    } finally {
      this.loadingHistory.set(false);
    }
  }

  async submitCreateTable(): Promise<void> {
    const isFree = this.createIsFree();
    if (isFree && this.session.freeGamesRemaining() <= 0) {
      this.createSheetOpen.set(false);
      this.session.openFreeLimitSheet();
      return;
    }
    const stake = isFree ? '0' : this.createStake().trim();
    if (!isFree) {
      if (!isPositiveTon(stake)) {
        this.toast.error(this.i18n.t('lobby.stake_positive'));
        return;
      }
      if (this.isBelowMinStake(stake)) {
        this.toast.error(this.i18n.t('lobby.stake_min_error'));
        return;
      }
    }
    const payload: CreateTableRequest = {
      game_code: this.gameCode(),
      stake_amount: stake,
      is_free_game: isFree,
      ...(this.isChess() ? { time_control_sec: this.createTimeSec() } : {}),
    };
    this.submitting.set(true);
    try {
      const created = await firstValueFrom(
        this.api.post<TableSummary>('/api/v1/games/tables', payload),
      );
      this.telegram.haptic('success');
      this.toast.success(
        isFree
          ? `Бесплатный стол создан (#${created.id}).`
          : this.i18n.t('lobby.table_created', { game: this.gameTitle(), id: created.id }),
      );
      this.createSheetOpen.set(false);
      await Promise.all([this.loadOpenTables(true), this.session.refreshWallet(), this.session.refreshProfile()]);
    } catch (err) {
      if (extractErrorCode(err) === 'FREE_GAMES_LIMIT_REACHED') {
        this.createSheetOpen.set(false);
        this.session.openFreeLimitSheet();
      } else {
        this.telegram.haptic('error');
        this.toast.error(extractErrorMessage(err, this.i18n.t('lobby.table_create_error')));
      }
    } finally {
      this.submitting.set(false);
    }
  }

  async joinTable(tableId: number): Promise<void> {
    this.submitting.set(true);
    try {
      const match = await firstValueFrom(
        this.api.post<MatchInfo>(`/api/v1/games/tables/${tableId}/join`),
      );
      this.session.activeMatch.set(match);
      this.telegram.haptic('success');
      await Promise.all([
        this.session.refreshWallet(),
        this.session.refreshProfile(),
        this.session.refreshActiveMatches(),
      ]);
      await this.router.navigate(['/match', match.id]);
    } catch (err) {
      if (extractErrorCode(err) === 'FREE_GAMES_LIMIT_REACHED') {
        this.session.openFreeLimitSheet();
      } else {
        this.telegram.haptic('error');
        this.toast.error(extractErrorMessage(err, this.i18n.t('lobby.join_error')));
      }
    } finally {
      this.submitting.set(false);
    }
  }

  async cancelTable(tableId: number): Promise<void> {
    this.submitting.set(true);
    try {
      await firstValueFrom(this.api.delete(`/api/v1/games/tables/${tableId}`));
      this.telegram.haptic('light');
      this.toast.success(this.i18n.t('lobby.cancel_success', { id: tableId }));
      await Promise.all([this.loadOpenTables(true), this.session.refreshWallet()]);
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('lobby.cancel_error')));
    } finally {
      this.submitting.set(false);
    }
  }

  spectateLive(item: LiveMatchItem): void {
    this.telegram.haptic('light');
    if (item.game_code === 'poker') {
      void this.router.navigate(['/poker', item.table_id ?? item.match_id], {
        queryParams: { spectate: '1' },
      });
      return;
    }
    void this.router.navigate(['/match', item.match_id], {
      queryParams: { spectate: '1' },
    });
  }

  async createPrivateRoom(): Promise<void> {
    const isFree = this.privateIsFree();
    if (isFree && this.session.freeGamesRemaining() <= 0) {
      this.privateSheetOpen.set(false);
      this.session.openFreeLimitSheet();
      return;
    }
    const stake = isFree ? '0' : this.privateStake().trim();
    if (!isFree) {
      if (!isPositiveTon(stake)) {
        this.toast.error(this.i18n.t('lobby.stake_positive'));
        return;
      }
      if (this.isBelowMinStake(stake)) {
        this.toast.error(this.i18n.t('lobby.stake_min_error'));
        return;
      }
    }
    const payload: CreateTableRequest = {
      game_code: this.gameCode(),
      stake_amount: stake,
      is_free_game: isFree,
      ...(this.isChess() ? { time_control_sec: this.privateTimeSec() } : {}),
    };
    this.submitting.set(true);
    try {
      const created = await firstValueFrom(
        this.api.post<TableSummary>('/api/v1/matches/private', payload),
      );
      this.telegram.haptic('success');
      this.createdPrivateCode.set(created.invite_code ?? '');
      this.privateStakeDisplay.set(isFree ? '0' : created.stake_amount);
      this.privateCreatedIsFree.set(isFree);
      this.toast.success(this.i18n.t('lobby.private_created'));
      await Promise.all([this.loadOpenTables(true), this.session.refreshWallet(), this.session.refreshProfile()]);
    } catch (err) {
      if (extractErrorCode(err) === 'FREE_GAMES_LIMIT_REACHED') {
        this.privateSheetOpen.set(false);
        this.session.openFreeLimitSheet();
      } else {
        this.telegram.haptic('error');
        this.toast.error(extractErrorMessage(err, this.i18n.t('lobby.private_error')));
      }
    } finally {
      this.submitting.set(false);
    }
  }

  async submitJoinCode(): Promise<void> {
    const code = this.joinCodeInput().trim().toUpperCase();
    if (!code) {
      this.toast.error(this.i18n.t('lobby.enter_code'));
      return;
    }
    this.submitting.set(true);
    try {
      const joined = await this.session.joinByInviteCode(code);
      if (joined) {
        this.privateSheetOpen.set(false);
        this.joinCodeInput.set('');
      }
    } finally {
      this.submitting.set(false);
    }
  }

  async copyInviteLink(): Promise<void> {
    const url = this.buildInviteUrl();
    if (!url) {
      return;
    }
    const ok = await copyTextToClipboard(url);
    if (ok) {
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('lobby.invite_copied'));
    } else {
      this.telegram.haptic('error');
      this.toast.error(this.i18n.t('lobby.invite_copy_error'));
    }
  }

  shareInviteLink(): void {
    const url = this.buildInviteUrl();
    if (!url) {
      return;
    }
    const text = this.privateCreatedIsFree()
      ? `Приглашение на бесплатную дуэль ${this.gameTitle()} (0 TON)! Код: ${this.createdPrivateCode()}`
      : this.i18n.t('lobby.invite_share_text', {
          game: this.gameTitle(),
          amount: formatTon(this.privateStakeDisplay()),
          code: this.createdPrivateCode(),
        });
    this.telegram.haptic('light');
    this.telegram.shareLink(url, text);
  }

  async copyValue(value: string, messageKey: string, key: string): Promise<void> {
    const ok = await copyTextToClipboard(value);
    if (!ok) {
      this.toast.error(this.i18n.t('common.copy_failed'));
      return;
    }
    this.telegram.haptic('success');
    this.copiedKey.set(key);
    this.toast.success(this.i18n.t(messageKey));
    setTimeout(() => {
      if (this.copiedKey() === key) {
        this.copiedKey.set('');
      }
    }, 1600);
  }

  private buildInviteUrl(): string {
    const code = this.createdPrivateCode().trim();
    if (!code) {
      return '';
    }
    return `https://t.me/${environment.botUsername}?startapp=join_${code}`;
  }
}

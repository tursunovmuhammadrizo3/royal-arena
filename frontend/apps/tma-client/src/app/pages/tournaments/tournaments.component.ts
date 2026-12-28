import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  BottomSheetComponent,
  BracketMatch,
  FillBotsResponse,
  GameCode,
  ItemsResponse,
  SkeletonComponent,
  ToastService,
  TonPipe,
  Tournament,
  TranslatePipe,
  TranslateService,
  parseNanoTon,
} from '@shared';
import { environment } from '../../../environments/environment';
import { extractErrorMessage } from '../../core/errors';
import { GameIconComponent } from '../../core/game-icon.component';
import { calcTournamentPrizes } from '../../core/money';
import { GAME_COMMISSIONS_BPS, SessionService } from '../../core/session.service';
import { formatCountdown, isPastTimestamp } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

type StatusFilter = 'scheduled' | 'active' | 'finished';
type GameFilter = 'all' | GameCode;

@Component({
  selector: 'app-tournaments',
  standalone: true,
  imports: [
    CommonModule,
    RouterLink,
    BottomSheetComponent,
    GameIconComponent,
    SkeletonComponent,
    TonPipe,
    TranslatePipe,
  ],
  templateUrl: './tournaments.component.html',
  styleUrl: './tournaments.component.scss',
})
export class TournamentsComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  readonly session = inject(SessionService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);

  private clockHandle: ReturnType<typeof setInterval> | null = null;
  private pollHandle: ReturnType<typeof setInterval> | null = null;

  readonly isDev = environment.isDev;
  readonly tournaments = signal<Tournament[]>([]);
  readonly loading = signal<boolean>(true);
  readonly detailLoading = signal<boolean>(false);
  readonly joiningId = signal<number | null>(null);
  readonly fillingId = signal<number | null>(null);
  readonly selectedId = signal<number | null>(null);
  readonly statusFilter = signal<StatusFilter>('scheduled');
  readonly gameFilter = signal<GameFilter>('all');
  readonly error = signal<string>('');
  readonly nowMs = signal<number>(Date.now());

  readonly statusTabs: { id: StatusFilter; labelKey: string }[] = [
    { id: 'scheduled', labelKey: 'tournaments.tab_scheduled' },
    { id: 'active', labelKey: 'tournaments.tab_active' },
    { id: 'finished', labelKey: 'tournaments.tab_finished' },
  ];

  readonly gameFilters: { id: GameFilter; labelKey: string }[] = [
    { id: 'all', labelKey: 'common.all' },
    { id: 'poker', labelKey: 'game.poker' },
    { id: 'bura', labelKey: 'game.bura' },
    { id: 'checkers', labelKey: 'game.checkers' },
    { id: 'chess', labelKey: 'game.chess' },
  ];

  readonly myUserId = computed(() => this.session.user()?.id ?? 0);

  readonly statusCounts = computed<Record<StatusFilter, number>>(() => {
    const counts: Record<StatusFilter, number> = { scheduled: 0, active: 0, finished: 0 };
    for (const item of this.tournaments()) {
      if (item.status === 'scheduled' || item.status === 'active' || item.status === 'finished') {
        counts[item.status] += 1;
      }
    }
    return counts;
  });

  readonly filteredTournaments = computed(() => {
    const status = this.statusFilter();
    const game = this.gameFilter();
    return this.tournaments().filter((item) => {
      if (item.status !== status) {
        return false;
      }
      if (game !== 'all' && item.game_code !== game) {
        return false;
      }
      return true;
    });
  });

  readonly selectedTournament = computed(() => {
    const id = this.selectedId();
    if (id === null) {
      return null;
    }
    return this.tournaments().find((item) => item.id === id) ?? null;
  });

  readonly selectedSubtitle = computed(() => {
    this.i18n.lang();
    const item = this.selectedTournament();
    if (!item) {
      return '';
    }
    return this.i18n.t('tournaments.detail_sub', {
      game: this.gameLabel(item.game_code),
      status: this.statusLabel(item.status),
      count: item.player_count,
      max: item.max_players,
    });
  });

  readonly selectedPrizes = computed(() => {
    const item = this.selectedTournament();
    if (!item) {
      return null;
    }
    const commBps = GAME_COMMISSIONS_BPS[item.game_code] ?? 600n;
    return calcTournamentPrizes(item.prize_pool, commBps, this.prizeDistributionCount(item));
  });

  ngOnInit(): void {
    void this.session.refreshProfile();
    void this.loadTournaments(false);
    this.clockHandle = setInterval(() => {
      this.nowMs.set(Date.now());
    }, 1000);
    this.pollHandle = setInterval(() => {
      void this.loadTournaments(true);
    }, 20000);
  }

  ngOnDestroy(): void {
    if (this.clockHandle !== null) {
      clearInterval(this.clockHandle);
      this.clockHandle = null;
    }
    if (this.pollHandle !== null) {
      clearInterval(this.pollHandle);
      this.pollHandle = null;
    }
  }

  setStatusFilter(status: StatusFilter): void {
    this.telegram.haptic('light');
    this.statusFilter.set(status);
  }

  setGameFilter(game: GameFilter): void {
    this.telegram.haptic('light');
    this.gameFilter.set(game);
  }

  gameLabel(code: GameCode): string {
    return this.i18n.t(`game.${code}`);
  }

  statusLabel(status: Tournament['status']): string {
    switch (status) {
      case 'scheduled':
        return this.i18n.t('tournaments.tab_scheduled');
      case 'active':
        return this.i18n.t('tournaments.tab_active');
      case 'finished':
        return this.i18n.t('tournaments.tab_finished');
      default:
        return this.i18n.t('tournaments.tab_canceled');
    }
  }

  statusPillClass(status: Tournament['status']): string {
    switch (status) {
      case 'scheduled':
        return 'pill-gold';
      case 'active':
        return 'pill-emerald';
      case 'finished':
        return 'pill-muted';
      default:
        return 'pill-danger';
    }
  }

  seatPercent(item: Tournament): number {
    if (item.max_players <= 0) {
      return 0;
    }
    return Math.min(100, Math.round((item.player_count / item.max_players) * 100));
  }

  isExpired(item: Tournament): boolean {
    return isPastTimestamp(item.starts_at, this.nowMs());
  }

  countdownLabel(item: Tournament): string {
    if (item.status === 'active') {
      return this.i18n.t('common.live');
    }
    if (item.status === 'finished') {
      return this.i18n.t('common.finished');
    }
    if (this.isExpired(item)) {
      return this.i18n.t('tournaments.starting');
    }
    return formatCountdown(item.starts_at, this.nowMs());
  }

  isFreeroll(item: Tournament): boolean {
    return (parseNanoTon(item.entry_fee) ?? 0n) === 0n;
  }

  hasJoined(item: Tournament): boolean {
    const uid = this.myUserId();
    return uid > 0 && (item.bracket_data?.players ?? []).includes(uid);
  }

  joinButtonLabel(item: Tournament): string {
    if (this.joiningId() === item.id) {
      return this.i18n.t('tournaments.joining');
    }
    if (item.player_count >= item.max_players) {
      return this.i18n.t('tournaments.full');
    }
    if (this.isExpired(item)) {
      return this.i18n.t('tournaments.closed');
    }
    if (this.isFreeroll(item) && this.session.freerollTickets() < 1) {
      return 'Нужен 1 билет';
    }
    return this.i18n.t('common.join');
  }

  canShowDevFill(item: Tournament): boolean {
    return this.isDev && item.status === 'scheduled' && item.player_count < item.max_players;
  }

  prizeDistributionCount(item: Tournament): number {
    return item.status === 'scheduled' ? item.max_players : Math.max(item.player_count, 2);
  }

  playerLabel(userId: number | undefined): string {
    if (!userId) {
      return this.i18n.t('common.waiting');
    }
    if (userId === this.myUserId()) {
      return this.i18n.t('tournaments.player_you', { id: userId });
    }
    return `ID ${userId}`;
  }

  slotPlayerLabel(userId: number | undefined, isBye: boolean): string {
    if (isBye) {
      return this.i18n.t('tournaments.empty_slot');
    }
    return this.playerLabel(userId);
  }

  roundTitle(index: number, total: number): string {
    const remaining = total - index;
    if (remaining === 1) {
      return this.i18n.t('tournaments.round_final');
    }
    if (remaining === 2) {
      return this.i18n.t('tournaments.round_semi');
    }
    if (remaining === 3) {
      return this.i18n.t('tournaments.round_quarter');
    }
    if (remaining === 4) {
      return this.i18n.t('tournaments.round_16');
    }
    return this.i18n.t('tournaments.round_n', { n: index + 1 });
  }

  groupIntoPairs(round: BracketMatch[]): BracketMatch[][] {
    const pairs: BracketMatch[][] = [];
    for (let i = 0; i < round.length; i += 2) {
      pairs.push(round.slice(i, i + 2));
    }
    return pairs;
  }

  isMyActiveSlot(slot: BracketMatch): boolean {
    const uid = this.myUserId();
    return (
      uid > 0 &&
      slot.status === 'active' &&
      !!slot.match_id &&
      (slot.player1 === uid || slot.player2 === uid)
    );
  }

  async loadTournaments(silent = false): Promise<void> {
    if (!silent) {
      this.loading.set(true);
    }
    this.error.set('');
    try {
      const response = await firstValueFrom(
        this.api.get<ItemsResponse<Tournament>>('/api/v1/tournaments'),
      );
      const items = response.items ?? [];
      this.tournaments.set(items);
      if (this.filteredTournaments().length === 0 && items.length > 0) {
        const firstAvailable = this.statusTabs.find((tab) =>
          items.some((item) => item.status === tab.id),
        );
        if (firstAvailable && this.statusFilter() !== firstAvailable.id && this.statusCounts()[this.statusFilter()] === 0) {
          this.statusFilter.set(firstAvailable.id);
        }
      }
    } catch (err) {
      if (!silent) {
        this.error.set(extractErrorMessage(err, this.i18n.t('tournaments.load_error')));
      }
    } finally {
      this.loading.set(false);
    }
  }

  async joinTournament(item: Tournament): Promise<void> {
    this.joiningId.set(item.id);
    this.error.set('');
    try {
      const updated = await firstValueFrom(
        this.api.post<Tournament>(`/api/v1/tournaments/${item.id}/join`),
      );
      this.upsertTournament(updated);
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('tournaments.join_success', { title: updated.title }));
      await Promise.all([this.session.refreshWallet(), this.session.refreshProfile()]);
    } catch (err) {
      this.telegram.haptic('error');
      const msg = extractErrorMessage(err, this.i18n.t('tournaments.join_error'));
      this.error.set(msg);
      this.toast.error(msg);
    } finally {
      this.joiningId.set(null);
    }
  }

  async fillWithBots(item: Tournament): Promise<void> {
    if (!this.isDev) {
      return;
    }
    this.fillingId.set(item.id);
    try {
      const res = await firstValueFrom(
        this.api.post<FillBotsResponse>(`/api/v1/dev/tournaments/${item.id}/fill-bots`),
      );
      this.upsertTournament(res.tournament);
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('tournaments.bots_added', { count: res.bots_added }));
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('tournaments.bots_error')));
    } finally {
      this.fillingId.set(null);
    }
  }

  async openDetail(item: Tournament): Promise<void> {
    this.telegram.haptic('light');
    this.selectedId.set(item.id);
    this.detailLoading.set(true);
    try {
      const fresh = await firstValueFrom(
        this.api.get<Tournament>(`/api/v1/tournaments/${item.id}`),
      );
      this.upsertTournament(fresh);
    } catch {
      return;
    } finally {
      this.detailLoading.set(false);
    }
  }

  closeDetail(): void {
    this.selectedId.set(null);
  }

  private upsertTournament(updated: Tournament): void {
    this.tournaments.update((list) =>
      list.some((item) => item.id === updated.id)
        ? list.map((item) => (item.id === updated.id ? updated : item))
        : [updated, ...list],
    );
  }
}

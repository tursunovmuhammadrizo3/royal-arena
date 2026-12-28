import { CommonModule } from '@angular/common';
import {
  Component,
  ElementRef,
  OnDestroy,
  OnInit,
  ViewChild,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ActiveMatchSummary,
  ActivityTicker,
  ApiService,
  BottomSheetComponent,
  GameCode,
  GameCoverComponent,
  ItemsResponse,
  LiveMatchItem,
  PokerTableSummary,
  QuickMatchResponse,
  TableSummary,
  ToastService,
  TonPipe,
  Tournament,
  TranslatePipe,
  TranslateService,
  WsService,
  formatNanoTon,
  parseNanoTon,
} from '@shared';
import { extractErrorCode, extractErrorMessage } from '../../core/errors';
import { GameRouteSlug, routeSlugForGame } from '../../core/game-routes';
import { SessionService } from '../../core/session.service';
import { cleanHandle } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

interface GamePosterMeta {
  code: GameCode;
  slug: GameRouteSlug;
  titleKey: string;
  countMode: 'players' | 'tables';
}

interface PromoBannerMeta {
  id: 'tournaments' | 'referral' | 'poker' | 'cashback';
  tagKey: string;
  titleKey: string;
  subKey: string;
  ctaKey: string;
  link: string;
}

const GAME_POSTERS: readonly GamePosterMeta[] = [
  { code: 'poker', slug: 'poker', titleKey: 'game.poker_full', countMode: 'players' },
  { code: 'bura', slug: 'bura', titleKey: 'game.bura', countMode: 'tables' },
  { code: 'checkers', slug: 'shashka', titleKey: 'game.checkers', countMode: 'tables' },
  { code: 'chess', slug: 'shaxmat', titleKey: 'game.chess', countMode: 'tables' },
];

const PROMO_BANNERS: readonly PromoBannerMeta[] = [
  {
    id: 'tournaments',
    tagKey: 'lobby.carousel.b1_tag',
    titleKey: 'lobby.carousel.b1_title',
    subKey: 'lobby.carousel.b1_sub',
    ctaKey: 'lobby.carousel.b1_cta',
    link: '/tournaments',
  },
  {
    id: 'referral',
    tagKey: 'lobby.carousel.b2_tag',
    titleKey: 'lobby.carousel.b2_title',
    subKey: 'lobby.carousel.b2_sub',
    ctaKey: 'lobby.carousel.b2_cta',
    link: '/referral',
  },
  {
    id: 'poker',
    tagKey: 'lobby.carousel.b3_tag',
    titleKey: 'lobby.carousel.b3_title',
    subKey: 'lobby.carousel.b3_sub',
    ctaKey: 'lobby.carousel.b3_cta',
    link: '/games/poker',
  },
  {
    id: 'cashback',
    tagKey: 'lobby.carousel.b4_tag',
    titleKey: 'lobby.carousel.b4_title',
    subKey: 'lobby.carousel.b4_sub',
    ctaKey: 'lobby.carousel.b4_cta',
    link: '/profile/cashback',
  },
];

@Component({
  selector: 'app-lobby',
  standalone: true,
  imports: [CommonModule, RouterLink, BottomSheetComponent, GameCoverComponent, TonPipe, TranslatePipe],
  templateUrl: './lobby.component.html',
  styleUrl: './lobby.component.scss',
})
export class LobbyComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);
  readonly ws = inject(WsService);
  readonly session = inject(SessionService);

  @ViewChild('carouselTrack') private carouselTrack?: ElementRef<HTMLDivElement>;

  private tickerTimer: ReturnType<typeof setInterval> | null = null;
  private carouselTimer: ReturnType<typeof setInterval> | null = null;
  private livePollTimer: ReturnType<typeof setInterval> | null = null;
  private carouselPaused = false;

  readonly gamePosters = GAME_POSTERS;
  readonly promoBanners = PROMO_BANNERS;

  readonly pokerTables = signal<PokerTableSummary[]>([]);
  readonly duelTables = signal<TableSummary[]>([]);
  readonly liveCounts = signal<Record<GameCode, number>>({
    poker: 0,
    bura: 0,
    checkers: 0,
    chess: 0,
  });
  readonly liveTournamentPool = signal<string>('0.00');
  readonly tickers = signal<ActivityTicker[]>([]);
  readonly tickerIndex = signal<number>(0);
  readonly activeBannerIndex = signal<number>(0);
  readonly freePickerOpen = signal<boolean>(false);
  readonly startingFreeGame = signal<GameCode | null>(null);

  readonly freePokerTable = computed(
    () => this.pokerTables().find((table) => table.is_free_game) ?? null,
  );

  readonly activeTicker = computed(() => {
    const items = this.tickers();
    if (items.length === 0) {
      return null;
    }
    return items[this.tickerIndex() % items.length];
  });

  readonly primaryActiveMatch = computed(() => {
    const items = this.session.activeMatches();
    const active = items.find((item) => item.status === 'active');
    return active ?? items[0] ?? null;
  });

  readonly pokerPlayersOnline = computed(() =>
    this.pokerTables().reduce((sum, table) => sum + (table.occupied_seats ?? 0), 0),
  );

  constructor() {
    effect(() => {
      const finished = this.ws.lastFinished();
      if (finished) {
        void this.refreshAll();
      }
    });
    effect(() => {
      const lobbyEvt = this.ws.lastLobbyUpdated();
      if (lobbyEvt) {
        void this.refreshAll();
      }
    });
  }

  ngOnInit(): void {
    void this.refreshAll();
    this.startTimers();
  }

  ngOnDestroy(): void {
    if (this.tickerTimer !== null) {
      clearInterval(this.tickerTimer);
      this.tickerTimer = null;
    }
    if (this.carouselTimer !== null) {
      clearInterval(this.carouselTimer);
      this.carouselTimer = null;
    }
    if (this.livePollTimer !== null) {
      clearInterval(this.livePollTimer);
      this.livePollTimer = null;
    }
  }

  onLightTap(): void {
    this.telegram.haptic('light');
  }

  openFreePicker(): void {
    this.telegram.haptic('light');
    this.freePickerOpen.set(true);
  }

  async launchFreeGame(code: GameCode): Promise<void> {
    if (this.startingFreeGame()) {
      return;
    }
    this.telegram.haptic('light');
    if (code === 'poker') {
      this.freePickerOpen.set(false);
      const freeTable = this.freePokerTable();
      if (freeTable) {
        await this.router.navigate(['/poker', freeTable.id]);
      } else {
        await this.router.navigate(['/games', 'poker']);
      }
      return;
    }

    if (this.session.freeGamesRemaining() <= 0) {
      this.freePickerOpen.set(false);
      this.session.openFreeLimitSheet();
      return;
    }

    this.startingFreeGame.set(code);
    try {
      const res = await firstValueFrom(
        this.api.post<QuickMatchResponse>('/api/v1/matches/quick-match', {
          game_code: code,
          stake_amount: '0',
          is_free_game: true,
        }),
      );
      this.freePickerOpen.set(false);
      this.telegram.haptic('success');
      if (res.matched) {
        this.session.activeMatch.set({
          id: res.match_id,
          game_code: res.game_code,
          stake_amount: '0',
          is_free_game: true,
          status: res.status,
          player_ids: res.player_ids,
          current_turn: res.current_turn,
          rng_seed_hash: res.rng_seed_hash,
          created_at: res.created_at,
        });
        await Promise.all([this.session.refreshProfile(), this.session.refreshActiveMatches()]);
        await this.router.navigate(['/match', res.match_id]);
        return;
      }
      this.toast.success('Бесплатный стол создан! Ожидаем соперника.');
      await Promise.all([this.session.refreshProfile(), this.session.refreshActiveMatches()]);
      await this.router.navigate(['/games', routeSlugForGame(code)]);
    } catch (err) {
      if (extractErrorCode(err) === 'FREE_GAMES_LIMIT_REACHED') {
        this.freePickerOpen.set(false);
        this.session.openFreeLimitSheet();
      } else {
        this.telegram.haptic('error');
        this.toast.error(extractErrorMessage(err, 'Не удалось начать бесплатную игру.'));
      }
    } finally {
      this.startingFreeGame.set(null);
    }
  }

  pauseCarousel(): void {
    this.carouselPaused = true;
  }

  resumeCarousel(): void {
    this.carouselPaused = false;
  }

  onCarouselScroll(): void {
    const track = this.carouselTrack?.nativeElement;
    if (!track || track.clientWidth <= 0) {
      return;
    }
    const idx = Math.round(track.scrollLeft / track.clientWidth);
    const clamped = Math.max(0, Math.min(this.promoBanners.length - 1, idx));
    if (clamped !== this.activeBannerIndex()) {
      this.activeBannerIndex.set(clamped);
    }
  }

  goToBanner(index: number): void {
    const track = this.carouselTrack?.nativeElement;
    this.telegram.haptic('light');
    this.activeBannerIndex.set(index);
    if (!track) {
      return;
    }
    track.scrollTo({ left: index * track.clientWidth, behavior: 'smooth' });
  }

  gameLabel(code: GameCode): string {
    return this.i18n.t(`game.${code}`);
  }

  gameLocative(code: string): string {
    return this.i18n.t(`game.loc.${code}`);
  }

  gameSlug(code: GameCode): GameRouteSlug {
    return routeSlugForGame(code);
  }

  handleClean(raw: string): string {
    return cleanHandle(raw);
  }

  opponentText(match: ActiveMatchSummary): string {
    const handle = match.opponent_username ? `@${cleanHandle(match.opponent_username)}` : '';
    return match.opponent_display_name || handle || this.i18n.t('common.opponent');
  }

  posterCountText(card: GamePosterMeta): string {
    if (card.countMode === 'players') {
      return this.i18n.t('lobby.players_count', { count: this.pokerPlayersOnline() });
    }
    const open = this.duelTables().filter((t) => t.game_code === card.code).length;
    const live = this.liveCounts()[card.code] ?? 0;
    return this.i18n.t('lobby.tables_count', { count: open + live });
  }

  async refreshAll(): Promise<void> {
    const [pokerRes, duelRes, tickerRes, tournamentsRes, buraLive, checkersLive, chessLive] =
      await Promise.allSettled([
        firstValueFrom(this.api.get<ItemsResponse<PokerTableSummary>>('/api/v1/poker/tables')),
        firstValueFrom(this.api.get<ItemsResponse<TableSummary>>('/api/v1/games/tables')),
        firstValueFrom(
          this.api.get<ItemsResponse<ActivityTicker>>('/api/v1/activity/ticker', { limit: 12 }),
        ),
        firstValueFrom(this.api.get<ItemsResponse<Tournament>>('/api/v1/tournaments')),
        firstValueFrom(this.api.get<ItemsResponse<LiveMatchItem>>('/api/v1/games/bura/live')),
        firstValueFrom(this.api.get<ItemsResponse<LiveMatchItem>>('/api/v1/games/checkers/live')),
        firstValueFrom(this.api.get<ItemsResponse<LiveMatchItem>>('/api/v1/games/chess/live')),
        this.session.refreshActiveMatches(),
        this.session.refreshProfile(),
      ]);

    if (pokerRes.status === 'fulfilled') {
      this.pokerTables.set(pokerRes.value.items ?? []);
    }
    if (duelRes.status === 'fulfilled') {
      this.duelTables.set(duelRes.value.items ?? []);
    }
    if (tickerRes.status === 'fulfilled') {
      const minTickerNano = 100_000_000n;
      this.tickers.set(
        (tickerRes.value.items ?? []).filter(
          (item) => (parseNanoTon(item.payout_amount) ?? 0n) >= minTickerNano,
        ),
      );
    }
    if (tournamentsRes.status === 'fulfilled') {
      const activeOrScheduled = (tournamentsRes.value.items ?? []).filter(
        (t) => t.status === 'scheduled' || t.status === 'active',
      );
      let poolNano = 0n;
      for (const item of activeOrScheduled) {
        poolNano += parseNanoTon(item.prize_pool) ?? 0n;
      }
      this.liveTournamentPool.set(formatNanoTon(poolNano, 2));
    }
    this.liveCounts.set({
      poker: this.pokerPlayersOnline(),
      bura: buraLive.status === 'fulfilled' ? (buraLive.value.items ?? []).length : 0,
      checkers: checkersLive.status === 'fulfilled' ? (checkersLive.value.items ?? []).length : 0,
      chess: chessLive.status === 'fulfilled' ? (chessLive.value.items ?? []).length : 0,
    });
  }

  private startTimers(): void {
    this.tickerTimer = setInterval(() => {
      if (this.tickers().length > 1) {
        this.tickerIndex.update((current) => (current + 1) % this.tickers().length);
      }
    }, 4500);

    this.carouselTimer = setInterval(() => {
      if (this.carouselPaused) {
        return;
      }
      const next = (this.activeBannerIndex() + 1) % this.promoBanners.length;
      const track = this.carouselTrack?.nativeElement;
      if (track && track.clientWidth > 0) {
        this.activeBannerIndex.set(next);
        track.scrollTo({ left: next * track.clientWidth, behavior: 'smooth' });
      }
    }, 4800);

    this.livePollTimer = setInterval(() => {
      void this.refreshAll();
    }, 15000);
  }
}

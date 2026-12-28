import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, effect, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription, firstValueFrom } from 'rxjs';
import {
  ApiService,
  AvatarTimerComponent,
  BottomSheetComponent,
  ChipStackComponent,
  ItemsResponse,
  PlayingCardComponent,
  PokerActionType,
  PokerPot,
  PokerSeat,
  PokerStandResult,
  PokerState,
  PokerTableSummary,
  SkeletonComponent,
  ToastService,
  TranslatePipe,
  TranslateService,
  WsService,
} from '@shared';
import { extractErrorMessage } from '../../core/errors';
import { formatNanoTonExact, formatTon } from '../../core/money';
import { SessionService } from '../../core/session.service';
import { copyTextToClipboard } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';
import { StoryShareCardComponent } from '../../shared/story-share-card.component';
import { PokerDockComponent } from './poker-dock.component';
import { PokerSheetsComponent } from './poker-sheets.component';
import {
  ActionBadgeInfo,
  DisplayUnit,
  PreActionType,
  QUICK_REACTIONS,
  RaisePresetOption,
  RotatedSeatSlot,
  SLIDER_STEPS,
  buildEmptyPokerSeats,
  clampNano,
  collectSeatWinningCards,
  collectWinningCardSet,
  computeRaisePresets,
  formatActionBadge,
  formatNanoByUnit,
  formatPlayerName,
  formatPokerAmount,
  formatPokerCompact,
  formatStreetUz,
  nanoToSlider,
  parseTonOrZero,
  resolvePokerErrorUz,
  resolveRaiseTick,
  rotateSeats,
  sliderToNano,
} from './poker-table.utils';

@Component({
  selector: 'app-poker-table-page',
  standalone: true,
  imports: [
    CommonModule,
    RouterLink,
    BottomSheetComponent,
    PlayingCardComponent,
    ChipStackComponent,
    AvatarTimerComponent,
    StoryShareCardComponent,
    PokerDockComponent,
    PokerSheetsComponent,
    SkeletonComponent,
    TranslatePipe,
  ],
  templateUrl: './poker-table.component.html',
  styleUrl: './poker-table.component.scss',
})
export class PokerTablePageComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly ws = inject(WsService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);
  readonly session = inject(SessionService);

  private routeSub: Subscription | null = null;
  private tickTimer: ReturnType<typeof setInterval> | null = null;
  private reactionTimer: ReturnType<typeof setTimeout> | null = null;
  private wasHeroTurn = false;
  private lastAutoActedKey = '';
  private lastHandledErrorRef: unknown = null;
  private lastHandledFinishRef: unknown = null;
  private lastHandledStateRef: unknown = null;
  private lastConnected = false;
  private heroWasSeated = false;

  readonly sliderSteps = SLIDER_STEPS;
  readonly quickReactions = QUICK_REACTIONS;
  readonly communitySlots = [0, 1, 2, 3, 4] as const;

  readonly tableId = signal<number>(0);
  readonly spectateQuery = signal<boolean>(false);
  readonly tableSummary = signal<PokerTableSummary | null>(null);
  readonly pokerState = signal<PokerState | null>(null);
  readonly loading = signal<boolean>(true);
  readonly displayUnit = signal<DisplayUnit>('TON');
  readonly nowMs = signal<number>(Date.now());

  readonly preAction = signal<PreActionType>(null);
  readonly raiseTargetNano = signal<bigint>(0n);

  readonly reactionsOpen = signal<boolean>(false);
  readonly activeReactions = signal<Array<{ emoji: string; seq: number }>>([]);
  private reactionSeq = 0;

  readonly menuSheetOpen = signal<boolean>(false);
  readonly buyInSheetOpen = signal<boolean>(false);
  readonly rebuySheetOpen = signal<boolean>(false);
  readonly cashOutSheetOpen = signal<boolean>(false);
  readonly fairPlaySheetOpen = signal<boolean>(false);
  readonly helpSheetOpen = signal<boolean>(false);

  readonly buyInSeatIndex = signal<number>(0);
  readonly buyInAmountNano = signal<bigint>(0n);
  readonly buyInAutoTopUp = signal<boolean>(false);
  readonly rebuyAmountNano = signal<bigint>(0n);
  readonly submittingSit = signal<boolean>(false);
  readonly submittingRebuy = signal<boolean>(false);
  readonly submittingStand = signal<boolean>(false);

  readonly latestSeedHash = signal<string>('');
  readonly latestSeed = signal<string>('');
  readonly latestSeedHand = signal<number>(0);
  readonly pokerStoryShare = signal<{ shareCardUrl: string; shareBotLink: string; amountText: string } | null>(null);

  readonly isFreeTable = computed(
    () => Boolean(this.pokerState()?.is_free_game || this.tableSummary()?.is_free_game),
  );
  readonly maxSeats = computed(() => this.pokerState()?.max_seats ?? this.tableSummary()?.max_seats ?? 5);
  readonly isNineMax = computed(() => this.maxSeats() === 9);
  readonly tableName = computed(() => {
    if (this.isFreeTable()) {
      return 'Тренировка (0 TON)';
    }
    return this.pokerState()?.name ?? this.tableSummary()?.name ?? `Poker stol #${this.tableId()}`;
  });
  readonly smallBlindRaw = computed(() => this.pokerState()?.small_blind ?? this.tableSummary()?.small_blind ?? '0');
  readonly bigBlindRaw = computed(() => this.pokerState()?.big_blind ?? this.tableSummary()?.big_blind ?? '0');
  readonly bigBlindNano = computed(() => parseTonOrZero(this.bigBlindRaw()));
  readonly smallBlindNano = computed(() => parseTonOrZero(this.smallBlindRaw()));
  readonly minBuyInRaw = computed(() => this.pokerState()?.min_buy_in ?? this.tableSummary()?.min_buy_in ?? '0');
  readonly maxBuyInRaw = computed(() => this.pokerState()?.max_buy_in ?? this.tableSummary()?.max_buy_in ?? '0');
  readonly minBuyInNano = computed(() => {
    const parsed = parseTonOrZero(this.minBuyInRaw());
    if (this.isFreeTable()) {
      return parsed;
    }
    const minFloor = 100_000_000n;
    return parsed > 0n && parsed < minFloor ? minFloor : parsed;
  });
  readonly maxBuyInNano = computed(() => parseTonOrZero(this.maxBuyInRaw()));
  readonly turnTotalSeconds = computed(
    () => this.pokerState()?.turn_seconds ?? this.tableSummary()?.turn_seconds ?? 20,
  );
  readonly hapticsEnabled = computed(() => this.telegram.hapticsEnabled());
  readonly walletBalanceNano = computed(() => parseTonOrZero(this.session.balanceText()));

  readonly heroSeatIndex = computed(() => {
    const state = this.pokerState();
    return state ? state.hero_seat_index : -1;
  });

  readonly isHeroSeated = computed(() => this.heroSeatIndex() >= 0);
  readonly isSpectator = computed(() => this.spectateQuery() && !this.isHeroSeated());

  readonly rotatedSeats = computed<RotatedSeatSlot[]>(() => {
    const state = this.pokerState();
    const seats = state?.seats ?? buildEmptyPokerSeats(this.maxSeats());
    return rotateSeats(seats, this.maxSeats(), state ? state.hero_seat_index : -1);
  });

  readonly heroSlot = computed<RotatedSeatSlot | null>(() => this.rotatedSeats()[0] ?? null);
  readonly opponentSlots = computed<RotatedSeatSlot[]>(() => this.rotatedSeats().slice(1));
  readonly heroSeat = computed<PokerSeat | null>(() => (this.isHeroSeated() ? this.heroSlot()?.seat ?? null : null));

  readonly firstEmptySeatIndex = computed(() => {
    const seats = this.pokerState()?.seats ?? buildEmptyPokerSeats(this.maxSeats());
    const found = seats.find((seat) => !seat.occupied);
    return found ? found.seat_index : -1;
  });

  readonly isHeroTurn = computed(() => {
    const state = this.pokerState();
    if (!state || !state.hand_active || state.hero_seat_index < 0) {
      return false;
    }
    return state.action_seat === state.hero_seat_index;
  });

  readonly turnSecondsLeft = computed(() => {
    const deadline = this.pokerState()?.turn_deadline;
    if (!deadline || !this.pokerState()?.hand_active) {
      return null;
    }
    const deadlineMs = Date.parse(deadline);
    if (Number.isNaN(deadlineMs)) {
      return null;
    }
    return Math.max(0, (deadlineMs - this.nowMs()) / 1000);
  });

  readonly turnProgress = computed(() => {
    const left = this.turnSecondsLeft();
    const total = this.turnTotalSeconds();
    if (left === null || total <= 0) {
      return null;
    }
    return Math.max(0, Math.min(1, left / Math.max(total, left)));
  });

  readonly showTimeBankButton = computed(() => {
    const state = this.pokerState();
    const left = this.turnSecondsLeft();
    return Boolean(state && this.isHeroTurn() && state.can_use_time_bank && left !== null && left < 8);
  });

  readonly displayedPots = computed<PokerPot[]>(() => {
    const state = this.pokerState();
    if (!state) {
      return [];
    }
    if ((state.pots ?? []).length > 0) {
      return state.pots;
    }
    if (parseTonOrZero(state.pot_total) > 0n) {
      return [
        {
          label: 'Asosiy bank',
          amount: state.pot_total,
          eligible_seats: [],
          eligible_user_ids: [],
        },
      ];
    }
    return [];
  });

  readonly streetLabel = computed(() => formatStreetUz(this.pokerState()?.street));
  readonly winningCardSet = computed(() => collectWinningCardSet(this.pokerState()));

  readonly showdownBanner = computed(() => {
    const state = this.pokerState();
    if (!state || state.street !== 'showdown' || !state.last_showdown) {
      return '';
    }
    const sd = state.last_showdown;
    if (sd.hand_number !== state.hand_number) {
      return '';
    }
    const winners = sd.winner_ids ?? [];
    if (winners.length === 0) {
      return '';
    }
    if (sd.is_split_pot || winners.length > 1) {
      return `Bank bo‘lindi (${formatPokerAmount(sd.pot_total, this.displayUnit(), state.big_blind)})`;
    }
    const winnerId = winners[0];
    const seat = state.seats.find((item) => item.user_id === winnerId);
    const name = seat ? formatPlayerName(seat, 12) : `ID ${winnerId}`;
    const rankUz = sd.hand_ranks_uz?.[String(winnerId)] ?? '';
    const payout = sd.payouts?.[String(winnerId)] ?? '';
    const rankPart = rankUz ? ` · ${rankUz}` : '';
    const payoutPart = payout ? ` (+${formatPokerAmount(payout, this.displayUnit(), state.big_blind)})` : '';
    return `${name}${rankPart}${payoutPart}`;
  });

  readonly minRaiseNano = computed(() => parseTonOrZero(this.pokerState()?.min_raise_total));
  readonly maxRaiseNano = computed(() => parseTonOrZero(this.pokerState()?.max_raise_total));
  readonly raiseTickNano = computed(() =>
    resolveRaiseTick(this.smallBlindNano(), this.minRaiseNano(), this.maxRaiseNano()),
  );
  readonly showRaiseSlider = computed(() => {
    const state = this.pokerState();
    return Boolean(state && state.can_raise && this.maxRaiseNano() > this.minRaiseNano());
  });
  readonly raiseSliderValue = computed(() =>
    nanoToSlider(this.raiseTargetNano(), this.minRaiseNano(), this.maxRaiseNano()),
  );
  readonly raisePresets = computed<RaisePresetOption[]>(() => {
    const state = this.pokerState();
    return state ? computeRaisePresets(state) : [];
  });
  readonly isRaiseAllIn = computed(() => {
    const max = this.maxRaiseNano();
    return max > 0n && this.raiseTargetNano() >= max;
  });
  readonly isCallAllIn = computed(() => {
    const state = this.pokerState();
    const hero = this.heroSeat();
    if (!state || !hero || state.can_check) {
      return false;
    }
    const toCall = parseTonOrZero(state.to_call);
    const stack = parseTonOrZero(hero.stack);
    return toCall > 0n && stack > 0n && toCall >= stack;
  });

  readonly effectiveBuyInMaxNano = computed(() => {
    const tableMax = this.maxBuyInNano();
    if (this.isFreeTable()) {
      return tableMax;
    }
    const wallet = this.walletBalanceNano();
    return wallet < tableMax ? wallet : tableMax;
  });
  readonly canAffordMinBuyIn = computed(
    () => this.isFreeTable() || (this.minBuyInNano() > 0n && this.walletBalanceNano() >= this.minBuyInNano()),
  );
  readonly buyInTickNano = computed(() =>
    resolveRaiseTick(this.bigBlindNano() > 0n ? this.bigBlindNano() : this.smallBlindNano(), this.minBuyInNano(), this.effectiveBuyInMaxNano()),
  );
  readonly buyInSliderValue = computed(() =>
    nanoToSlider(this.buyInAmountNano(), this.minBuyInNano(), this.effectiveBuyInMaxNano()),
  );

  readonly heroStackNano = computed(() => parseTonOrZero(this.heroSeat()?.stack));
  readonly rebuyMaxAllowedNano = computed(() => {
    const room = this.maxBuyInNano() - this.heroStackNano();
    const capped = room > 0n ? room : 0n;
    if (this.isFreeTable()) {
      return capped;
    }
    const wallet = this.walletBalanceNano();
    return wallet < capped ? wallet : capped;
  });
  readonly isRebuyMaxZero = computed(() => this.rebuyMaxAllowedNano() <= 0n);
  readonly rebuyMinAllowedNano = computed(() => {
    const maxAllowed = this.rebuyMaxAllowedNano();
    if (maxAllowed <= 0n) {
      return 0n;
    }
    const needed = this.minBuyInNano() - this.heroStackNano();
    if (needed > 0n) {
      return needed;
    }
    const unitStep = this.bigBlindNano() > 0n ? this.bigBlindNano() : 10_000_000n;
    return unitStep <= maxAllowed ? unitStep : maxAllowed;
  });
  readonly canSubmitRebuy = computed(() => {
    const min = this.rebuyMinAllowedNano();
    const max = this.rebuyMaxAllowedNano();
    const val = this.rebuyAmountNano();
    return this.isHeroSeated() && max > 0n && min <= max && val >= min && val <= max;
  });
  readonly rebuyTickNano = computed(() =>
    resolveRaiseTick(this.smallBlindNano(), this.rebuyMinAllowedNano(), this.rebuyMaxAllowedNano()),
  );
  readonly rebuySliderValue = computed(() =>
    nanoToSlider(this.rebuyAmountNano(), this.rebuyMinAllowedNano(), this.rebuyMaxAllowedNano()),
  );

  readonly activeRngHash = computed(() => this.pokerState()?.rng_seed_hash || this.latestSeedHash());
  readonly activeRngSeed = computed(() => this.pokerState()?.rng_seed || this.pokerState()?.last_showdown?.rng_seed || this.latestSeed());
  readonly heroInActiveHand = computed(() => {
    const state = this.pokerState();
    const hero = this.heroSeat();
    return Boolean(state?.hand_active && hero && hero.in_hand && !hero.folded);
  });

  readonly chipUnit = computed<'TON' | 'BB' | 'ФИШ.'>(() =>
    this.isFreeTable() ? 'ФИШ.' : this.displayUnit(),
  );

  readonly blindsHeaderText = computed(() => {
    if (this.isFreeTable()) {
      return `${formatTon(this.smallBlindRaw(), 0)}/${formatTon(this.bigBlindRaw(), 0)} фишек`;
    }
    if (this.displayUnit() === 'BB') {
      return `1 BB = ${formatTon(this.bigBlindRaw())} TON`;
    }
    return `${formatTon(this.smallBlindRaw())}/${formatTon(this.bigBlindRaw())} TON`;
  });

  constructor() {
    effect(() => {
      const connected = this.ws.connected();
      const id = this.tableId();
      if (connected && !this.lastConnected && id > 0) {
        this.ws.joinPokerTable(id);
      }
      this.lastConnected = connected;
    });

    effect(() => {
      const seated = this.isHeroSeated();
      this.telegram.enableClosingConfirmation(seated);
      if (this.heroWasSeated && !seated && this.heroSeat()?.pending_stand !== true) {
        this.preAction.set(null);
      }
      this.heroWasSeated = seated;
    });

    effect(() => {
      const msg = this.ws.lastPokerState();
      if (!msg || msg === this.lastHandledStateRef || msg.table_id !== this.tableId()) {
        return;
      }
      this.lastHandledStateRef = msg;
      this.applyServerState(msg.state);
    });

    effect(() => {
      const msg = this.ws.lastPokerHandFinished();
      if (!msg || msg === this.lastHandledFinishRef || msg.table_id !== this.tableId()) {
        return;
      }
      this.lastHandledFinishRef = msg;
      this.latestSeedHash.set(msg.rng_seed_hash || this.latestSeedHash());
      this.latestSeed.set(msg.rng_seed || '');
      this.latestSeedHand.set(msg.hand_number);
      this.preAction.set(null);
      this.applyServerState(msg.state);

      const userId = this.session.user()?.id;
      if (userId && msg.showdown?.payouts) {
        const payoutStr = msg.showdown.payouts[String(userId)];
        const payout = parseTonOrZero(payoutStr);
        if (payout > 0n) {
          this.telegram.haptic('success');
        }
        if (msg.share_card_url?.trim()) {
          this.pokerStoryShare.set({
            shareCardUrl: msg.share_card_url.trim(),
            shareBotLink: msg.share_bot_link?.trim() || this.session.botReferralLink(),
            amountText: formatTon(payoutStr, 2),
          });
        }
      } else if (msg.share_card_url?.trim()) {
        this.pokerStoryShare.set({
          shareCardUrl: msg.share_card_url.trim(),
          shareBotLink: msg.share_bot_link?.trim() || this.session.botReferralLink(),
          amountText: formatTon(msg.pot_total, 2),
        });
      }
      if (!msg.is_free_game) {
        void this.session.refreshWallet();
      }
    });

    effect(() => {
      const err = this.ws.lastError();
      if (!err || err === this.lastHandledErrorRef) {
        return;
      }
      if (err.table_id !== undefined && err.table_id !== this.tableId()) {
        return;
      }
      this.lastHandledErrorRef = err;
      this.telegram.haptic('error');
      this.toast.error(resolvePokerErrorUz(err.error, 'Amal bajarilmadi.'));
    });
  }

  ngOnInit(): void {
    this.tickTimer = setInterval(() => {
      this.nowMs.set(Date.now());
    }, 200);

    this.routeSub = this.route.paramMap.subscribe((params) => {
      const nextId = Number(params.get('id'));
      const validId = Number.isInteger(nextId) && nextId > 0 ? nextId : 0;
      const prevId = this.tableId();
      if (prevId > 0 && prevId !== validId) {
        this.ws.leavePokerTable(prevId);
      }
      this.resetLocalTableView();
      this.spectateQuery.set(this.route.snapshot.queryParamMap.get('spectate') === '1');
      this.tableId.set(validId);
      if (validId > 0) {
        this.ws.joinPokerTable(validId);
        void this.loadTableSummary(validId);
      } else {
        this.loading.set(false);
      }
    });
  }

  ngOnDestroy(): void {
    const id = this.tableId();
    if (id > 0) {
      this.ws.leavePokerTable(id);
    }
    this.telegram.enableClosingConfirmation(false);
    this.routeSub?.unsubscribe();
    if (this.tickTimer !== null) {
      clearInterval(this.tickTimer);
      this.tickTimer = null;
    }
    if (this.reactionTimer !== null) {
      clearTimeout(this.reactionTimer);
      this.reactionTimer = null;
    }
  }

  toggleDisplayUnit(): void {
    this.telegram.haptic('light');
    this.displayUnit.update((unit) => (unit === 'TON' ? 'BB' : 'TON'));
  }

  toggleHaptics(): void {
    const next = !this.telegram.hapticsEnabled();
    this.telegram.setHapticsEnabled(next);
    if (next) {
      this.telegram.haptic('light');
    }
  }

  toggleReactions(): void {
    this.telegram.haptic('light');
    this.reactionsOpen.update((open) => !open);
  }

  sendReaction(emoji: string): void {
    this.telegram.haptic('light');
    this.reactionsOpen.set(false);
    this.reactionSeq += 1;
    const next = { emoji, seq: this.reactionSeq };
    this.activeReactions.set([next]);
    if (this.reactionTimer !== null) {
      clearTimeout(this.reactionTimer);
    }
    this.reactionTimer = setTimeout(() => {
      this.activeReactions.set([]);
      this.reactionTimer = null;
    }, 1800);
  }

  openMenu(): void {
    this.telegram.haptic('light');
    this.reactionsOpen.set(false);
    this.menuSheetOpen.set(true);
  }

  onEmptySeatClick(seatIndex: number): void {
    if (this.isHeroSeated() || this.isSpectator()) {
      return;
    }
    this.telegram.haptic('light');
    this.openBuyInSheet(seatIndex);
  }

  openBuyInSheet(seatIndex: number): void {
    if (this.isSpectator()) {
      return;
    }
    const targetSeat = seatIndex >= 0 ? seatIndex : this.firstEmptySeatIndex();
    if (targetSeat < 0) {
      this.toast.warning('Stolda bo‘sh o‘rin qolmagan.');
      return;
    }
    this.buyInSeatIndex.set(targetSeat);
    const min = this.minBuyInNano();
    const max = this.effectiveBuyInMaxNano();
    const suggested = max >= min ? clampNano(min * 2n, min, max) : min;
    this.buyInAmountNano.set(suggested);
    this.buyInAutoTopUp.set(false);
    this.buyInSheetOpen.set(true);
    void this.session.refreshWallet();
  }

  onBuyInSliderChange(step: number): void {
    const next = sliderToNano(
      Number(step),
      this.minBuyInNano(),
      this.effectiveBuyInMaxNano(),
      this.buyInTickNano(),
    );
    this.buyInAmountNano.set(next);
  }

  setBuyInPreset(kind: 'min' | 'mid' | 'max'): void {
    const min = this.minBuyInNano();
    const max = this.effectiveBuyInMaxNano();
    if (max < min) {
      return;
    }
    this.telegram.haptic('light');
    if (kind === 'min') {
      this.buyInAmountNano.set(min);
    } else if (kind === 'max') {
      this.buyInAmountNano.set(max);
    } else {
      const tick = this.buyInTickNano();
      const rawMid = (min + max) / 2n;
      const snapped = tick > 0n ? (rawMid / tick) * tick : rawMid;
      this.buyInAmountNano.set(clampNano(snapped, min, max));
    }
  }

  async confirmSit(): Promise<void> {
    if (this.submittingSit() || !this.canAffordMinBuyIn()) {
      return;
    }
    const id = this.tableId();
    const buyIn = clampNano(
      this.buyInAmountNano(),
      this.minBuyInNano(),
      this.effectiveBuyInMaxNano(),
    );
    this.submittingSit.set(true);
    try {
      const state = await firstValueFrom(
        this.api.post<PokerState>(`/api/v1/poker/tables/${id}/sit`, {
          seat_index: this.buyInSeatIndex(),
          buy_in: formatNanoTonExact(buyIn),
          auto_top_up: this.buyInAutoTopUp(),
        }),
      );
      this.telegram.haptic('success');
      this.buyInSheetOpen.set(false);
      this.applyServerState(state);
      this.ws.joinPokerTable(id);
      if (!this.isFreeTable()) {
        await this.session.refreshWallet();
      }
      this.toast.success(this.isFreeTable() ? 'Вы сели за тренировочный стол.' : 'Вы успешно сели за стол.');
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(resolvePokerErrorUz(extractErrorMessage(err, 'Stolga o‘tirib bo‘lmadi.'), 'Stolga o‘tirib bo‘lmadi.'));
    } finally {
      this.submittingSit.set(false);
    }
  }

  openRebuyFromMenu(): void {
    this.menuSheetOpen.set(false);
    if (!this.isHeroSeated()) {
      return;
    }
    void this.session.refreshWallet();
    const min = this.rebuyMinAllowedNano();
    const max = this.rebuyMaxAllowedNano();
    this.rebuyAmountNano.set(max > 0n && min <= max ? max : 0n);
    this.rebuySheetOpen.set(true);
  }

  onRebuySliderChange(step: number): void {
    const next = sliderToNano(
      Number(step),
      this.rebuyMinAllowedNano(),
      this.rebuyMaxAllowedNano(),
      this.rebuyTickNano(),
    );
    this.rebuyAmountNano.set(next);
  }

  async confirmRebuy(): Promise<void> {
    if (this.submittingRebuy() || !this.canSubmitRebuy()) {
      return;
    }
    this.submittingRebuy.set(true);
    try {
      const state = await firstValueFrom(
        this.api.post<PokerState>(`/api/v1/poker/tables/${this.tableId()}/rebuy`, {
          amount: formatNanoTonExact(this.rebuyAmountNano()),
        }),
      );
      this.telegram.haptic('success');
      this.rebuySheetOpen.set(false);
      this.applyServerState(state);
      if (!this.isFreeTable()) {
        await this.session.refreshWallet();
      }
      this.toast.success(
        this.heroInActiveHand()
          ? 'Фишки добавятся в следующей раздаче.'
          : 'Фишки добавлены к стеку.',
      );
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(resolvePokerErrorUz(extractErrorMessage(err, 'Rebuy bajarilmadi.'), 'Rebuy bajarilmadi.'));
    } finally {
      this.submittingRebuy.set(false);
    }
  }

  toggleSitOut(): void {
    const hero = this.heroSeat();
    if (!hero) {
      return;
    }
    const action: PokerActionType = hero.is_sitting_out ? 'sit_in' : 'sit_out';
    this.menuSheetOpen.set(false);
    this.preAction.set(null);
    this.emitPokerAction(action);
  }

  openCashOutFromMenu(): void {
    this.menuSheetOpen.set(false);
    if (!this.isHeroSeated()) {
      return;
    }
    this.cashOutSheetOpen.set(true);
  }

  async confirmCashOut(): Promise<void> {
    if (this.submittingStand() || !this.isHeroSeated()) {
      return;
    }
    this.submittingStand.set(true);
    try {
      const result = await firstValueFrom(
        this.api.post<PokerStandResult>(`/api/v1/poker/tables/${this.tableId()}/stand`),
      );
      this.cashOutSheetOpen.set(false);
      this.preAction.set(null);
      if (result.status === 'pending_stand') {
        this.telegram.haptic('medium');
        this.toast.info(
          this.isFreeTable()
            ? 'После завершения раздачи вы встанете из-за стола.'
            : 'После завершения раздачи стек вернётся в кошелёк.',
        );
      } else {
        this.telegram.haptic('success');
        if (this.isFreeTable()) {
          this.toast.success('Вы встали из-за тренировочного стола.');
        } else {
          this.toast.success(`${formatTon(result.cashed_out)} TON возвращено в кошелёк.`);
          await this.session.refreshWallet();
        }
      }
      this.ws.joinPokerTable(this.tableId());
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(resolvePokerErrorUz(extractErrorMessage(err, 'Stoldan turib bo‘lmadi.'), 'Stoldan turib bo‘lmadi.'));
    } finally {
      this.submittingStand.set(false);
    }
  }

  openFairPlayFromMenu(): void {
    this.menuSheetOpen.set(false);
    this.fairPlaySheetOpen.set(true);
  }

  openHelpFromMenu(): void {
    this.menuSheetOpen.set(false);
    this.helpSheetOpen.set(true);
  }

  goToLobby(): void {
    this.menuSheetOpen.set(false);
    void this.router.navigate(['/lobby']);
  }

  async copyText(value: string, label: string): Promise<void> {
    const ok = await copyTextToClipboard(value);
    if (ok) {
      this.telegram.haptic('light');
      this.toast.success(`${label} nusxalandi.`);
    } else {
      this.toast.error('Nusxalab bo‘lmadi.');
    }
  }

  onRaiseSliderChange(step: number): void {
    const next = sliderToNano(
      Number(step),
      this.minRaiseNano(),
      this.maxRaiseNano(),
      this.raiseTickNano(),
    );
    this.raiseTargetNano.set(next);
  }

  applyRaisePreset(preset: RaisePresetOption): void {
    if (preset.disabled) {
      return;
    }
    this.telegram.haptic('light');
    this.raiseTargetNano.set(preset.targetNano);
  }

  submitFold(): void {
    this.emitPokerAction('fold');
  }

  submitCheckOrCall(): void {
    const state = this.pokerState();
    if (!state) {
      return;
    }
    this.emitPokerAction(state.can_check ? 'check' : 'call');
  }

  submitRaise(): void {
    const state = this.pokerState();
    if (!state || !state.can_raise) {
      return;
    }
    const min = this.minRaiseNano();
    const max = this.maxRaiseNano();
    const target = clampNano(this.raiseTargetNano(), min, max);
    if (target >= max) {
      this.emitPokerAction('all_in');
      return;
    }
    this.emitPokerAction('raise', formatNanoTonExact(target));
  }

  submitTimeBank(): void {
    if (!this.showTimeBankButton()) {
      return;
    }
    this.telegram.haptic('medium');
    this.emitPokerAction('use_time_bank');
  }

  togglePreAction(kind: Exclude<PreActionType, null>): void {
    this.telegram.haptic('light');
    this.preAction.update((current) => (current === kind ? null : kind));
  }

  actionBadge(seat: PokerSeat): ActionBadgeInfo | null {
    return formatActionBadge(seat);
  }

  playerName(seat: PokerSeat, maxLength = 10): string {
    return formatPlayerName(seat, maxLength);
  }

  formatStack(raw: string | undefined | null): string {
    if (this.isFreeTable()) {
      return formatTon(raw, 0);
    }
    return formatPokerCompact(raw, this.displayUnit(), this.bigBlindRaw());
  }

  formatMoney(raw: string | undefined | null): string {
    if (this.isFreeTable()) {
      return `${formatTon(raw, 0)} фиш.`;
    }
    return formatPokerAmount(raw, this.displayUnit(), this.bigBlindRaw());
  }

  formatNano(amountNano: bigint): string {
    if (this.isFreeTable()) {
      return `${formatTon(formatNanoTonExact(amountNano), 0)} фишек`;
    }
    return formatNanoByUnit(amountNano, this.displayUnit(), this.bigBlindNano());
  }

  formatTonValue(raw: string | undefined | null): string {
    return formatTon(raw);
  }

  isCommunityWinning(code: string | undefined): boolean {
    if (!code) {
      return false;
    }
    return this.winningCardSet().has(code.trim().toUpperCase());
  }

  isSeatCardWinning(seat: PokerSeat, code: string | undefined): boolean {
    if (!code) {
      return false;
    }
    return collectSeatWinningCards(this.pokerState(), seat.user_id).has(code.trim().toUpperCase());
  }

  hasPositiveBet(raw: string | undefined | null): boolean {
    return parseTonOrZero(raw) > 0n;
  }

  private emitPokerAction(action: PokerActionType, amount?: string): void {
    const id = this.tableId();
    if (id <= 0) {
      return;
    }
    this.telegram.haptic('light');
    const ok = this.ws.sendPokerAction(id, amount ? { action, amount } : { action });
    if (!ok) {
      this.toast.warning('Server bilan aloqa tiklanmoqda, biroz kuting.');
    }
  }

  private applyServerState(state: PokerState): void {
    this.pokerState.set(state);
    this.loading.set(false);
    if (state.rng_seed_hash) {
      this.latestSeedHash.set(state.rng_seed_hash);
    }
    if (state.rng_seed) {
      this.latestSeed.set(state.rng_seed);
      this.latestSeedHand.set(state.hand_number);
    }

    const min = parseTonOrZero(state.min_raise_total);
    const max = parseTonOrZero(state.max_raise_total);
    if (state.can_raise && max > 0n) {
      const current = this.raiseTargetNano();
      if (current < min || current > max) {
        this.raiseTargetNano.set(min);
      }
    } else {
      this.raiseTargetNano.set(0n);
    }

    const isTurnNow = state.hand_active && state.hero_seat_index >= 0 && state.action_seat === state.hero_seat_index;
    const turnKey = `${state.hand_number}:${state.street}:${state.action_seat}:${state.current_bet}`;
    if (isTurnNow && !this.wasHeroTurn) {
      const queued = this.preAction();
      if (queued && turnKey !== this.lastAutoActedKey) {
        this.lastAutoActedKey = turnKey;
        this.executePreAction(queued, state);
      } else {
        this.telegram.haptic('medium');
      }
    }
    if (!state.hand_active || state.hero_seat_index < 0) {
      this.preAction.set(null);
    }
    this.wasHeroTurn = isTurnNow;
  }

  private executePreAction(queued: Exclude<PreActionType, null>, state: PokerState): void {
    this.preAction.set(null);
    if (queued === 'check_fold') {
      this.emitPokerAction(state.can_check ? 'check' : 'fold');
      return;
    }
    if (queued === 'check_only') {
      if (state.can_check) {
        this.emitPokerAction('check');
      }
      return;
    }
    if (queued === 'call_any') {
      this.emitPokerAction(state.can_check ? 'check' : 'call');
    }
  }

  private async loadTableSummary(id: number): Promise<void> {
    try {
      const response = await firstValueFrom(
        this.api.get<ItemsResponse<PokerTableSummary>>('/api/v1/poker/tables'),
      );
      const found = (response.items ?? []).find((item) => item.id === id) ?? null;
      this.tableSummary.set(found);
    } catch {
      this.tableSummary.set(null);
    } finally {
      this.loading.set(false);
    }
  }

  private resetLocalTableView(): void {
    this.pokerState.set(null);
    this.tableSummary.set(null);
    this.loading.set(true);
    this.preAction.set(null);
    this.raiseTargetNano.set(0n);
    this.reactionsOpen.set(false);
    this.activeReactions.set([]);
    this.menuSheetOpen.set(false);
    this.buyInSheetOpen.set(false);
    this.rebuySheetOpen.set(false);
    this.cashOutSheetOpen.set(false);
    this.fairPlaySheetOpen.set(false);
    this.helpSheetOpen.set(false);
    this.pokerStoryShare.set(null);
    this.wasHeroTurn = false;
    this.lastAutoActedKey = '';
  }
}

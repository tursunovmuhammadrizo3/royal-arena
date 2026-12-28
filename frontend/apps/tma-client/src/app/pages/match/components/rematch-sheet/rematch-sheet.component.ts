import { Component, computed, inject, input, output } from '@angular/core';
import {
  BottomSheetComponent,
  ToastService,
  TonPipe,
  TranslatePipe,
  TranslateService,
  WsFinishedMessage,
} from '@shared';
import { calcDuelPayout, formatTon, parseNanoTon } from '../../../../core/money';
import { GAME_COMMISSIONS_BPS, SessionService } from '../../../../core/session.service';
import { copyTextToClipboard, shortHash } from '../../../../core/social.utils';
import { TelegramService } from '../../../../core/telegram.service';
import { StoryShareCardComponent } from '../../../../shared/story-share-card.component';

const RU_GAME_QUERY: Record<string, string> = {
  chess: 'шахматы',
  checkers: 'шашки',
  bura: 'бура',
  poker: 'покер',
};

@Component({
  selector: 'app-rematch-sheet',
  standalone: true,
  imports: [BottomSheetComponent, StoryShareCardComponent, TonPipe, TranslatePipe],
  templateUrl: './rematch-sheet.component.html',
  styleUrl: './rematch-sheet.component.scss',
})
export class RematchSheetComponent {
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);
  private readonly session = inject(SessionService);

  readonly open = input<boolean>(false);
  readonly finished = input.required<WsFinishedMessage>();
  readonly myUserId = input.required<number>();
  readonly stakeRaw = input<string>('0');
  readonly isFreeGame = input<boolean>(false);
  readonly walletBalanceRaw = input<string>('0');
  readonly secondsLeft = input<number>(15);
  readonly submitting = input<boolean>(false);
  readonly rematchOffered = input<boolean>(false);
  readonly incomingOfferFrom = input<string>('');

  readonly closed = output<void>();
  readonly rematchClick = output<void>();
  readonly lobbyClick = output<void>();

  readonly outcome = computed<'win' | 'loss' | 'draw'>(() => {
    const fin = this.finished();
    if (fin.result.is_draw) {
      return 'draw';
    }
    return fin.result.winner_id === this.myUserId() ? 'win' : 'loss';
  });

  readonly effectiveIsFree = computed(
    () => this.isFreeGame() || Boolean(this.finished().is_free_game),
  );

  readonly commissionBps = computed(() => GAME_COMMISSIONS_BPS[this.finished().game_code] ?? 600n);

  readonly payoutPreview = computed(() =>
    this.effectiveIsFree() ? null : calcDuelPayout(this.stakeRaw(), this.commissionBps()),
  );

  readonly payoutFormatted = computed(() => formatTon(this.finished().payout));

  readonly hasShareCard = computed(
    () => this.outcome() === 'win' && Boolean(this.finished().share_card_url?.trim()),
  );

  readonly gameTitleRu = computed(() => {
    const code = this.finished().game_code;
    return RU_GAME_QUERY[code] ?? code;
  });

  readonly insufficientRematch = computed(() => {
    if (this.effectiveIsFree()) {
      return false;
    }
    const nano = parseNanoTon(this.stakeRaw());
    if (nano === null || nano <= 0n) {
      return false;
    }
    const bal = parseNanoTon(this.walletBalanceRaw());
    return bal !== null && nano > bal;
  });

  readonly heading = computed(() => {
    switch (this.outcome()) {
      case 'win':
        return 'Победа!';
      case 'draw':
        return 'Ничья';
      default:
        return 'Поражение';
    }
  });

  readonly heroTitle = computed(() => {
    if (this.outcome() === 'win') {
      return this.effectiveIsFree()
        ? 'ПОБЕДА · 0 TON'
        : `Победа! +${this.payoutFormatted()} TON`;
    }
    if (this.outcome() === 'draw') {
      return 'Ничья';
    }
    return 'Поражение';
  });

  readonly heroSubtitle = computed(() => {
    switch (this.outcome()) {
      case 'win':
        return this.effectiveIsFree()
          ? 'Рейтинг ELO обновлён'
          : 'Выигрыш зачислен на баланс';
      case 'draw':
        return this.effectiveIsFree()
          ? 'Рейтинг ELO обновлён'
          : 'Ваша ставка полностью возвращена';
      default:
        return 'Попробуйте реванш или позовите друга';
    }
  });

  readonly netDisplay = computed(() => {
    if (this.effectiveIsFree()) {
      return '0 TON';
    }
    if (this.outcome() === 'win') {
      return `+${this.payoutFormatted()} TON`;
    }
    if (this.outcome() === 'draw') {
      return `${this.payoutFormatted()} TON`;
    }
    return '0.00 TON';
  });

  readonly reasonText = computed(() => {
    switch (this.finished().reason) {
      case 'turn_timeout':
        return 'Время хода истекло.';
      case 'disconnect_forfeit':
        return 'Техническое поражение из-за разрыва связи.';
      case 'forfeit':
        return 'Игрок сдался.';
      case 'draw':
        return 'Игра завершилась вничью.';
      default:
        return 'Игра завершена.';
    }
  });

  readonly shortSeed = computed(() => shortHash(this.finished().rng_seed, 10, 8));

  readonly progressPercent = computed(() => {
    const clamped = Math.max(0, Math.min(15, this.secondsLeft()));
    return Math.round((clamped / 15) * 100);
  });

  readonly rematchButtonLabel = computed(() => {
    if (this.submitting()) {
      return 'Отправка...';
    }
    if (this.incomingOfferFrom()) {
      return '🔄 Принять реванш';
    }
    if (this.rematchOffered()) {
      return '🔄 Ожидание ответа...';
    }
    return '🔄 Реванш';
  });

  inviteFriend(): void {
    this.telegram.haptic('light');
    const game = this.gameTitleRu();
    const stakeLabel = this.effectiveIsFree() ? '' : ` ${formatTon(this.stakeRaw())}`;
    const queryText = `${game}${stakeLabel}`.trim();
    const fallbackUrl = this.finished().share_bot_link?.trim() || this.session.botReferralLink();
    const fallbackText = this.effectiveIsFree()
      ? `Сыграем бесплатно в ${game} в Duel Club?`
      : `Сыграем в ${game} на ${formatTon(this.stakeRaw())} TON в Duel Club?`;
    this.telegram.inviteFriendInline(queryText, fallbackUrl, fallbackText);
  }

  async copySeed(): Promise<void> {
    const seed = this.finished().rng_seed ?? '';
    const ok = await copyTextToClipboard(seed);
    if (ok) {
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('match.seed_copied'));
    } else {
      this.telegram.haptic('error');
      this.toast.error(this.i18n.t('common.copy_failed'));
    }
  }
}

import { Component, computed, inject, input, output } from '@angular/core';
import { BottomSheetComponent, ToastService, TonPipe, TranslatePipe, TranslateService, WsFinishedMessage } from '@shared';
import {
  calcDuelPayout,
  compareTon,
  formatNanoTon,
  formatTon,
  parseNanoTon,
} from '../../../../core/money';
import { GAME_COMMISSIONS_BPS } from '../../../../core/session.service';
import { copyTextToClipboard, shortHash } from '../../../../core/social.utils';
import { TelegramService } from '../../../../core/telegram.service';

@Component({
  selector: 'app-rematch-sheet',
  standalone: true,
  imports: [BottomSheetComponent, TonPipe, TranslatePipe],
  templateUrl: './rematch-sheet.component.html',
  styleUrl: './rematch-sheet.component.scss',
})
export class RematchSheetComponent {
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);

  readonly open = input<boolean>(false);
  readonly finished = input.required<WsFinishedMessage>();
  readonly myUserId = input.required<number>();
  readonly stakeRaw = input<string>('0');
  readonly walletBalanceRaw = input<string>('0');
  readonly secondsLeft = input<number>(10);
  readonly submitting = input<boolean>(false);

  readonly closed = output<void>();
  readonly rematchClick = output<void>();
  readonly doubleClick = output<void>();
  readonly lobbyClick = output<void>();

  readonly outcome = computed<'win' | 'loss' | 'draw'>(() => {
    const fin = this.finished();
    if (fin.result.is_draw) {
      return 'draw';
    }
    return fin.result.winner_id === this.myUserId() ? 'win' : 'loss';
  });

  readonly commissionBps = computed(() => GAME_COMMISSIONS_BPS[this.finished().game_code] ?? 600n);

  readonly payoutPreview = computed(() => calcDuelPayout(this.stakeRaw(), this.commissionBps()));

  readonly doubleStakeRaw = computed(() => {
    const nano = parseNanoTon(this.stakeRaw());
    if (nano === null || nano <= 0n) {
      return '0';
    }
    return formatNanoTon(nano * 2n);
  });

  readonly doubleStakeDisplay = computed(() => formatTon(this.doubleStakeRaw()));

  readonly insufficientRematch = computed(() => {
    const nano = parseNanoTon(this.stakeRaw());
    if (nano === null || nano <= 0n) {
      return true;
    }
    return compareTon(this.stakeRaw(), this.walletBalanceRaw()) > 0;
  });

  readonly insufficientDouble = computed(() => {
    const nano = parseNanoTon(this.doubleStakeRaw());
    if (nano === null || nano <= 0n) {
      return true;
    }
    return compareTon(this.doubleStakeRaw(), this.walletBalanceRaw()) > 0;
  });

  readonly payoutFormatted = computed(() => formatTon(this.finished().payout));

  readonly heading = computed(() => {
    this.i18n.lang();
    switch (this.outcome()) {
      case 'win':
        return this.i18n.t('match.win_title');
      case 'draw':
        return this.i18n.t('match.draw_title');
      default:
        return this.i18n.t('match.loss_title');
    }
  });

  readonly heroTitle = computed(() => {
    this.i18n.lang();
    switch (this.outcome()) {
      case 'win':
        return `${this.i18n.t('match.win_title')} +${this.payoutFormatted()} TON`;
      case 'draw':
        return this.i18n.t('match.draw_title');
      default:
        return this.i18n.t('match.loss_title');
    }
  });

  readonly heroSubtitle = computed(() => {
    this.i18n.lang();
    switch (this.outcome()) {
      case 'win':
        return this.i18n.t('match.win_sub');
      case 'draw':
        return this.i18n.t('match.draw_sub');
      default:
        return this.i18n.t('match.loss_sub');
    }
  });

  readonly netDisplay = computed(() => {
    if (this.outcome() === 'win') {
      return `+${this.payoutFormatted()} TON`;
    }
    if (this.outcome() === 'draw') {
      return `${this.payoutFormatted()} TON`;
    }
    return '0.00 TON';
  });

  readonly reasonText = computed(() => {
    this.i18n.lang();
    switch (this.finished().reason) {
      case 'turn_timeout':
        return this.i18n.t('match.reason_timeout');
      case 'disconnect_forfeit':
        return this.i18n.t('match.reason_disconnect');
      case 'forfeit':
        return this.i18n.t('match.reason_forfeit');
      case 'draw':
        return this.i18n.t('match.reason_draw');
      default:
        return this.i18n.t('match.reason_default');
    }
  });

  readonly shortSeed = computed(() => shortHash(this.finished().rng_seed, 10, 8));

  readonly progressPercent = computed(() => {
    const clamped = Math.max(0, Math.min(10, this.secondsLeft()));
    return clamped * 10;
  });

  readonly rematchLabel = computed(() => {
    this.i18n.lang();
    const sec = this.secondsLeft();
    const base = this.i18n.t('match.rematch');
    return sec > 0 ? `${base} (${sec}s)` : base;
  });

  formatTonValue(raw: string): string {
    return formatTon(raw);
  }

  async copySeed(): Promise<void> {
    const seed = this.finished().rng_seed ?? '';
    const ok = await copyTextToClipboard(seed);
    if (ok) {
      this.telegram.haptic('success');
      this.toast.success('Fair Play seed nusxalandi');
    } else {
      this.telegram.haptic('error');
      this.toast.error('Nusxalab bo‘lmadi.');
    }
  }
}

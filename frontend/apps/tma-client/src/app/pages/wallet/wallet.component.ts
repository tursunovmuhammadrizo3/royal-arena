import { CommonModule } from '@angular/common';
import { Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  BottomSheetComponent,
  DepositInfo,
  DevDepositResponse,
  SkeletonComponent,
  ToastService,
  TonPipe,
  Transaction,
  TransactionsResponse,
  Transfer,
  TranslatePipe,
  TranslateService,
} from '@shared';
import { environment } from '../../../environments/environment';
import { extractErrorMessage } from '../../core/errors';
import {
  addTon,
  compareTon,
  formatTon,
  isPositiveTon,
  parseSignedNanoTon,
  trimTonForInput,
  wagerProgressPercent,
} from '../../core/money';
import { SessionService } from '../../core/session.service';
import { TelegramService } from '../../core/telegram.service';
import { TonConnectService, isValidTonAddress, shortenMiddle } from '../../core/ton-connect.service';

type TxFilter = 'all' | 'deposit' | 'withdraw' | 'games' | 'bonuses';
type TxIconKind = 'in' | 'out' | 'lock' | 'game' | 'bonus';
type WithdrawRoute = 'auto' | 'manual' | 'none';

interface FilterOption {
  id: TxFilter;
  labelKey: string;
}

interface TxMeta {
  category: Exclude<TxFilter, 'all'>;
  icon: TxIconKind;
}

const TX_PAGE_SIZE = 100;
const QUICK_DEPOSIT_AMOUNTS = ['2', '5', '10', '25'];
const DEV_DEPOSIT_AMOUNT = '10';

const TX_FILTERS: FilterOption[] = [
  { id: 'all', labelKey: 'wallet.filter_all' },
  { id: 'deposit', labelKey: 'wallet.filter_deposit' },
  { id: 'withdraw', labelKey: 'wallet.filter_withdraw' },
  { id: 'games', labelKey: 'wallet.filter_games' },
  { id: 'bonuses', labelKey: 'wallet.filter_bonuses' },
];

const TX_META_MAP: Record<string, TxMeta> = {
  deposit: { category: 'deposit', icon: 'in' },
  withdraw_lock: { category: 'withdraw', icon: 'lock' },
  withdraw: { category: 'withdraw', icon: 'out' },
  withdraw_refund: { category: 'withdraw', icon: 'in' },
  stake_lock: { category: 'games', icon: 'lock' },
  stake_refund: { category: 'games', icon: 'in' },
  bet: { category: 'games', icon: 'out' },
  win: { category: 'games', icon: 'game' },
  commission: { category: 'games', icon: 'game' },
  poker_cash_out: { category: 'games', icon: 'game' },
  tournament_entry: { category: 'games', icon: 'out' },
  tournament_prize: { category: 'games', icon: 'bonus' },
  tournament_refund: { category: 'games', icon: 'in' },
  referral: { category: 'bonuses', icon: 'bonus' },
  cashback: { category: 'bonuses', icon: 'bonus' },
  quest_reward: { category: 'bonuses', icon: 'bonus' },
};

@Component({
  selector: 'app-wallet',
  standalone: true,
  imports: [CommonModule, FormsModule, BottomSheetComponent, SkeletonComponent, TonPipe, TranslatePipe],
  templateUrl: './wallet.component.html',
  styleUrl: './wallet.component.scss',
})
export class WalletComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);

  readonly session = inject(SessionService);
  readonly tonConnect = inject(TonConnectService);

  readonly isDev = environment.isDev;
  readonly quickAmounts = QUICK_DEPOSIT_AMOUNTS;
  readonly txFilters = TX_FILTERS;

  readonly depositInfo = signal<DepositInfo | null>(null);
  readonly depositInfoLoading = signal<boolean>(false);
  readonly depositInfoError = signal<string>('');

  readonly transactions = signal<Transaction[]>([]);
  readonly loadingTx = signal<boolean>(true);
  readonly loadingMoreTx = signal<boolean>(false);
  readonly hasMoreTx = signal<boolean>(false);
  readonly activeFilter = signal<TxFilter>('all');

  readonly submitting = signal<boolean>(false);
  readonly devSubmitting = signal<boolean>(false);

  readonly depositSheetOpen = signal<boolean>(false);
  readonly manualExpanded = signal<boolean>(false);
  readonly depositAmount = signal<string>('5');
  readonly depositError = signal<string>('');

  readonly withdrawSheetOpen = signal<boolean>(false);
  readonly withdrawAmount = signal<string>('');
  readonly withdrawAddress = signal<string>('');
  readonly withdrawError = signal<string>('');

  readonly copiedKey = signal<string>('');

  readonly totalBalanceText = computed(() =>
    addTon(this.session.balanceText(), this.session.wallet()?.locked_balance),
  );

  readonly wagerRemainingText = computed(() => this.session.wallet()?.wager_remaining ?? '0');

  readonly wagerPercent = computed(() =>
    wagerProgressPercent(this.session.balanceText(), this.wagerRemainingText()),
  );

  readonly minDepositText = computed(
    () => this.depositInfo()?.min_deposit ?? this.session.wallet()?.min_deposit ?? '1',
  );

  readonly minWithdrawText = computed(() => this.session.wallet()?.min_withdraw ?? '2');
  readonly autoWithdrawLimitText = computed(() => this.session.wallet()?.auto_withdraw_limit ?? '10');

  readonly withdrawRoute = computed<WithdrawRoute>(() => {
    const amount = this.withdrawAmount().trim();
    if (!isPositiveTon(amount)) {
      return 'none';
    }
    return compareTon(amount, this.autoWithdrawLimitText()) <= 0 ? 'auto' : 'manual';
  });

  readonly depositValidationError = computed<string>(() => {
    this.i18n.lang();
    const raw = this.depositAmount().trim();
    if (!raw) {
      return '';
    }
    if (!isPositiveTon(raw)) {
      return this.i18n.t('wallet.val_positive');
    }
    if (compareTon(raw, this.minDepositText()) < 0) {
      return this.i18n.t('wallet.val_min_deposit', { amount: formatTon(this.minDepositText()) });
    }
    return '';
  });

  readonly withdrawValidationError = computed<string>(() => {
    this.i18n.lang();
    if (this.session.isWagerPending()) {
      return '';
    }
    const rawAmount = this.withdrawAmount().trim();
    if (rawAmount) {
      if (!isPositiveTon(rawAmount)) {
        return this.i18n.t('wallet.val_positive');
      }
      if (compareTon(rawAmount, this.minWithdrawText()) < 0) {
        return this.i18n.t('wallet.val_min_withdraw', { amount: formatTon(this.minWithdrawText()) });
      }
      if (compareTon(rawAmount, this.session.balanceText()) > 0) {
        return this.i18n.t('wallet.val_insufficient');
      }
    }
    const addr = this.withdrawAddress().trim();
    if (addr && !isValidTonAddress(addr)) {
      return this.i18n.t('wallet.val_address');
    }
    return '';
  });

  readonly canSubmitDeposit = computed(
    () =>
      !this.submitting() &&
      Boolean(this.depositInfo()?.destination_address) &&
      isPositiveTon(this.depositAmount()) &&
      compareTon(this.depositAmount(), this.minDepositText()) >= 0,
  );

  readonly canSubmitWithdraw = computed(
    () =>
      !this.submitting() &&
      !this.session.isWagerPending() &&
      isPositiveTon(this.withdrawAmount()) &&
      compareTon(this.withdrawAmount(), this.minWithdrawText()) >= 0 &&
      compareTon(this.withdrawAmount(), this.session.balanceText()) <= 0 &&
      isValidTonAddress(this.withdrawAddress()),
  );

  readonly filteredTransactions = computed<Transaction[]>(() => {
    const filter = this.activeFilter();
    const items = this.transactions();
    if (filter === 'all') {
      return items;
    }
    return items.filter((tx) => this.txMeta(tx.type).category === filter);
  });

  readonly filterEmptyLabel = computed<string>(() => {
    this.i18n.lang();
    return this.i18n.t(`wallet.empty_${this.activeFilter()}`);
  });

  readonly depositActionLabel = computed<string>(() => {
    this.i18n.lang();
    return this.submitting() ? this.i18n.t('wallet.sending') : this.i18n.t('wallet.send_tc');
  });

  private copyResetTimer: ReturnType<typeof setTimeout> | null = null;

  ngOnInit(): void {
    this.tonConnect.init();
    this.destroyRef.onDestroy(() => {
      if (this.copyResetTimer) {
        clearTimeout(this.copyResetTimer);
      }
    });

    this.route.queryParamMap
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((params) => {
        const tab = params.get('tab');
        if (tab === 'deposit') {
          this.openDepositSheet();
          void this.clearTabQueryParam();
        } else if (tab === 'withdraw') {
          this.openWithdrawSheet();
          void this.clearTabQueryParam();
        }
      });

    void this.refreshAll();
  }

  shortText(value: string, head = 6, tail = 6): string {
    return shortenMiddle(value, head, tail);
  }

  txMeta(type: string): TxMeta {
    return TX_META_MAP[type] ?? { category: 'games', icon: 'game' };
  }

  txLabel(type: string): string {
    const key = `wallet.tx.${type}`;
    const translated = this.i18n.t(key);
    return translated === key ? type : translated;
  }

  statusLabel(status: string): string {
    const key = `wallet.st.${status}`;
    const translated = this.i18n.t(key);
    return translated === key ? status : translated;
  }

  statusPillClass(status: string): string {
    switch (status) {
      case 'completed':
      case 'confirmed':
        return 'pill-emerald';
      case 'pending':
      case 'queued':
      case 'sending':
        return 'pill-ton';
      case 'manual_review':
        return 'pill-gold';
      case 'rejected':
        return 'pill-danger';
      default:
        return 'pill-muted';
    }
  }

  amountDisplay(tx: Transaction): { text: string; tone: 'positive' | 'negative' | 'neutral' } {
    if (tx.type === 'commission') {
      return { text: `${formatTon(tx.amount)} TON`, tone: 'neutral' };
    }
    const nano = parseSignedNanoTon(tx.amount);
    if (nano === null || nano === 0n) {
      return { text: `${formatTon(tx.amount)} TON`, tone: 'neutral' };
    }
    if (nano < 0n) {
      return {
        text: `${formatTon(tx.amount)} TON`,
        tone: tx.type === 'stake_lock' || tx.type === 'withdraw_lock' ? 'neutral' : 'negative',
      };
    }
    return { text: `+${formatTon(tx.amount)} TON`, tone: 'positive' };
  }

  setFilter(filter: TxFilter): void {
    this.telegram.haptic('light');
    this.activeFilter.set(filter);
  }

  async refreshAll(): Promise<void> {
    await Promise.all([
      this.session.refreshWallet(),
      this.loadDepositInfo(),
      this.loadTransactions(true),
    ]);
  }

  async loadDepositInfo(): Promise<void> {
    this.depositInfoLoading.set(true);
    this.depositInfoError.set('');
    try {
      const info = await firstValueFrom(this.api.get<DepositInfo>('/api/v1/wallet/deposit-info'));
      this.depositInfo.set(info);
    } catch (err) {
      this.depositInfoError.set(extractErrorMessage(err, this.i18n.t('wallet.deposit_info_err')));
    } finally {
      this.depositInfoLoading.set(false);
    }
  }

  async loadTransactions(reset = true): Promise<void> {
    if (reset) {
      this.loadingTx.set(this.transactions().length === 0);
    } else {
      if (this.loadingMoreTx() || !this.hasMoreTx()) {
        return;
      }
      this.loadingMoreTx.set(true);
    }

    const offset = reset ? 0 : this.transactions().length;
    try {
      const res = await firstValueFrom(
        this.api.get<TransactionsResponse>('/api/v1/wallet/transactions', {
          limit: TX_PAGE_SIZE,
          offset,
        }),
      );
      const batch = res.items ?? [];
      this.transactions.set(reset ? batch : [...this.transactions(), ...batch]);
      this.hasMoreTx.set(batch.length === TX_PAGE_SIZE);
    } catch (err) {
      if (reset && this.transactions().length === 0) {
        this.toast.error(extractErrorMessage(err, this.i18n.t('wallet.tx_load_err')));
      }
    } finally {
      this.loadingTx.set(false);
      this.loadingMoreTx.set(false);
    }
  }

  openDepositSheet(): void {
    this.telegram.haptic('light');
    this.depositError.set('');
    this.withdrawSheetOpen.set(false);
    this.depositSheetOpen.set(true);
    if (!this.depositInfo() && !this.depositInfoLoading()) {
      void this.loadDepositInfo();
    }
  }

  closeDepositSheet(): void {
    this.depositSheetOpen.set(false);
    this.depositError.set('');
  }

  openWithdrawSheet(): void {
    this.telegram.haptic('light');
    this.withdrawError.set('');
    this.depositSheetOpen.set(false);
    if (!this.withdrawAddress().trim() && this.tonConnect.friendlyAddress()) {
      this.withdrawAddress.set(this.tonConnect.friendlyAddress());
    }
    this.withdrawSheetOpen.set(true);
  }

  closeWithdrawSheet(): void {
    this.withdrawSheetOpen.set(false);
    this.withdrawError.set('');
  }

  selectQuickDeposit(amount: string): void {
    this.telegram.haptic('light');
    this.depositError.set('');
    this.depositAmount.set(amount);
  }

  toggleManualDeposit(): void {
    this.telegram.haptic('light');
    this.manualExpanded.update((open) => !open);
  }

  fillMaxWithdraw(): void {
    this.telegram.haptic('light');
    this.withdrawError.set('');
    this.withdrawAmount.set(trimTonForInput(this.session.balanceText()));
  }

  fillConnectedAddress(): void {
    const addr = this.tonConnect.friendlyAddress();
    if (!addr) {
      return;
    }
    this.telegram.haptic('light');
    this.withdrawError.set('');
    this.withdrawAddress.set(addr);
  }

  async connectWallet(): Promise<void> {
    this.telegram.haptic('light');
    try {
      await this.tonConnect.connect();
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('wallet.tc_err')));
    }
  }

  async disconnectWallet(): Promise<void> {
    this.telegram.haptic('light');
    try {
      await this.tonConnect.disconnect();
      this.toast.info(this.i18n.t('wallet.tc_disconnected'));
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('wallet.tc_disconnect_err')));
    }
  }

  async depositWithTonConnect(): Promise<void> {
    this.depositError.set('');
    const info = this.depositInfo();
    if (!info?.destination_address) {
      this.depositError.set(this.i18n.t('wallet.not_configured'));
      return;
    }
    const validationErr = this.depositValidationError();
    if (validationErr || !isPositiveTon(this.depositAmount())) {
      this.depositError.set(
        validationErr || this.i18n.t('wallet.val_min_deposit', { amount: formatTon(info.min_deposit) }),
      );
      return;
    }

    this.submitting.set(true);
    try {
      const sent = await this.tonConnect.sendDeposit(
        info.destination_address,
        this.depositAmount().trim(),
        info.memo,
      );
      if (!sent) {
        this.toast.info(this.i18n.t('wallet.connect_first'));
        return;
      }
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('wallet.deposit_sent'));
      this.closeDepositSheet();
    } catch (err) {
      this.telegram.haptic('error');
      this.depositError.set(extractErrorMessage(err, this.i18n.t('wallet.deposit_err')));
    } finally {
      this.submitting.set(false);
    }
  }

  async triggerDevDeposit(): Promise<void> {
    if (!this.isDev || this.devSubmitting()) {
      return;
    }
    this.depositError.set('');
    this.devSubmitting.set(true);
    try {
      const res = await firstValueFrom(
        this.api.post<DevDepositResponse>('/api/v1/wallet/dev-deposit', {
          amount: DEV_DEPOSIT_AMOUNT,
        }),
      );
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t('wallet.dev_dep_ok', { amount: formatTon(res.amount) }));
      this.closeDepositSheet();
      await this.refreshAll();
    } catch (err) {
      this.telegram.haptic('error');
      this.depositError.set(extractErrorMessage(err, this.i18n.t('wallet.dev_dep_err')));
    } finally {
      this.devSubmitting.set(false);
    }
  }

  async requestWithdraw(): Promise<void> {
    this.withdrawError.set('');
    if (this.session.isWagerPending()) {
      this.withdrawError.set(
        `${this.i18n.t('wallet.wager_need')} ${formatTon(this.wagerRemainingText())} TON ${this.i18n.t('wallet.wager_need_end')}`.trim(),
      );
      return;
    }
    const validationErr = this.withdrawValidationError();
    if (validationErr || !isPositiveTon(this.withdrawAmount()) || !isValidTonAddress(this.withdrawAddress())) {
      this.withdrawError.set(validationErr || this.i18n.t('wallet.val_positive'));
      return;
    }

    this.submitting.set(true);
    try {
      const transfer = await firstValueFrom(
        this.api.post<Transfer>('/api/v1/wallet/withdraw', {
          amount: this.withdrawAmount().trim(),
          destination_address: this.withdrawAddress().trim(),
        }),
      );
      this.withdrawAmount.set('');
      this.telegram.haptic('success');
      const modeText =
        transfer.status === 'manual_review'
          ? this.i18n.t('wallet.withdraw_ok_manual')
          : this.i18n.t('wallet.withdraw_ok_auto');
      this.toast.success(`#${transfer.id}: ${modeText}.`);
      this.closeWithdrawSheet();
      await this.refreshAll();
    } catch (err) {
      this.telegram.haptic('error');
      this.withdrawError.set(extractErrorMessage(err, this.i18n.t('wallet.withdraw_err')));
    } finally {
      this.submitting.set(false);
    }
  }

  async copyText(value: string, messageKey: string, key = ''): Promise<void> {
    const trimmed = value.trim();
    if (!trimmed) {
      return;
    }
    try {
      await navigator.clipboard.writeText(trimmed);
      this.telegram.haptic('success');
      this.toast.success(this.i18n.t(messageKey));
      if (key) {
        this.copiedKey.set(key);
        if (this.copyResetTimer) {
          clearTimeout(this.copyResetTimer);
        }
        this.copyResetTimer = setTimeout(() => {
          if (this.copiedKey() === key) {
            this.copiedKey.set('');
          }
        }, 1800);
      }
    } catch {
      this.telegram.haptic('error');
      this.toast.error(this.i18n.t('common.copy_failed'));
    }
  }

  private async clearTabQueryParam(): Promise<void> {
    await this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { tab: null },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }
}

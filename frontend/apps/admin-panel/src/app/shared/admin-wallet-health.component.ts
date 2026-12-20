import { Component, Input, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ToastService, TonPipe } from '@shared';
import { calcRatioPercent, copyText, formatShortAddress, parseScaledDecimal } from '../core/format';

type WalletHealth = 'healthy' | 'warning' | 'critical' | 'unconfigured';

@Component({
  selector: 'app-admin-wallet-health',
  standalone: true,
  imports: [RouterLink, TonPipe],
  template: `
    <article class="admin-panel">
      <div class="admin-panel-head">
        <div class="flex items-center gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-[var(--accent-ton-border)] bg-[var(--accent-ton-bg)] text-[#60A5FA]">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <path d="M12 2.8 4.5 6.3v5.4c0 5 3.2 8.4 7.5 9.6 4.3-1.2 7.5-4.6 7.5-9.6V6.3L12 2.8Z" />
              <path d="m9 12 2 2 4-4" />
            </svg>
          </div>
          <div>
            <h3 class="admin-panel-title">Hot / Cold Wallet holati</h3>
            <p class="admin-panel-desc">Tezkor avtomatik chiqim balansi va sovuq hamyon nazorati</p>
          </div>
        </div>

        <div class="flex items-center gap-2">
          <span class="pill" [class]="statusPillClass()">{{ statusLabel() }}</span>
          <a routerLink="/settings" class="admin-btn admin-btn-secondary admin-btn-sm">
            Limitlar
          </a>
        </div>
      </div>

      <div class="admin-panel-body grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div class="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-app)] p-4 space-y-4">
          <div class="flex items-start justify-between gap-3">
            <div>
              <div class="flex items-center gap-2">
                <span class="inline-block h-2 w-2 rounded-full bg-[var(--accent-emerald)]"></span>
                <span class="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">Hot Wallet (Avtomatik)</span>
              </div>
              <p class="mt-2 text-2xl font-bold tracking-tight text-[var(--text-primary)] num">
                {{ hotBalance() | ton:'grouped' }}
                <span class="ml-1 text-sm font-semibold text-[var(--text-muted)]">TON</span>
              </p>
            </div>
            <div class="text-right">
              <p class="text-[11px] font-medium text-[var(--text-muted)]">Max limit</p>
              <p class="mt-0.5 text-sm font-semibold text-[var(--text-secondary)] num">
                {{ hasMaxLimit() ? (maxBalance() | ton:'grouped') + ' TON' : 'Sozlanmagan' }}
              </p>
            </div>
          </div>

          <div class="space-y-1.5">
            <div class="flex items-center justify-between text-[11px] text-[var(--text-muted)]">
              <span>Sig‘im to‘lishi</span>
              <span class="font-semibold num text-[var(--text-secondary)]">
                {{ hasMaxLimit() ? fillPct() + '%' : '—' }}
              </span>
            </div>
            <div class="admin-progress">
              <div
                class="admin-progress-fill"
                [class]="progressBarClass()"
                [style.width.%]="hasMaxLimit() ? fillPct() : 0"
              ></div>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-3">
            <div class="min-w-0">
              <p class="text-[11px] text-[var(--text-muted)]">Hot Wallet manzili</p>
              <p
                class="admin-mono truncate text-xs text-[var(--text-secondary)]"
                [title]="hotAddress() || ''"
              >
                {{ hotAddress() ? shortAddr(hotAddress()) : 'Kiritilmagan' }}
              </p>
            </div>
            @if (hotAddress()) {
              <button
                type="button"
                class="admin-copy-btn"
                [class.is-copied]="copiedTarget() === 'hot'"
                (click)="copyAddress('hot', hotAddress())"
              >
                @if (copiedTarget() === 'hot') {
                  Nusxa olindi
                } @else {
                  Nusxalash
                }
              </button>
            }
          </div>
        </div>

        <div class="flex flex-col justify-between rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-app)] p-4 space-y-4">
          <div class="space-y-3">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <span class="inline-block h-2 w-2 rounded-full bg-[var(--accent-ton)]"></span>
                <span class="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">Cold Wallet (Qo‘lda)</span>
              </div>
              <span class="pill pill-ton">Asosiy zaxira</span>
            </div>

            <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <div class="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5">
                <p class="text-[11px] text-[var(--text-muted)]">Avto-chiqim chegarasi</p>
                <p class="mt-0.5 text-sm font-bold text-[var(--text-primary)] num">
                  {{ autoWithdrawLimit() ? (autoWithdrawLimit() | ton:'grouped') + ' TON' : 'Sozlanmagan' }}
                </p>
              </div>
              <div class="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5">
                <p class="text-[11px] text-[var(--text-muted)]">Qo‘lda tekshiruvda</p>
                <p
                  class="mt-0.5 text-sm font-bold num"
                  [class]="pendingManual() > 0 ? 'text-[var(--accent-gold)]' : 'text-[var(--accent-emerald)]'"
                >
                  {{ pendingManual() }} ta so‘rov
                </p>
              </div>
            </div>

            @if (health() === 'critical') {
              <div class="admin-alert admin-alert-danger text-xs">
                <span>Hot Wallet balansi maksimal limitdan oshgan. Ortiqcha mablag‘ni Cold Wallet manziliga o‘tkazing.</span>
              </div>
            } @else if (health() === 'warning') {
              <div class="admin-alert admin-alert-gold text-xs">
                <span>Hot Wallet balansi limitga yaqinlashmoqda. Zaxira o‘tkazmasini rejalashtiring.</span>
              </div>
            }
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-3">
            <div class="min-w-0">
              <p class="text-[11px] text-[var(--text-muted)]">Cold Wallet manzili</p>
              <p
                class="admin-mono truncate text-xs text-[var(--text-secondary)]"
                [title]="coldAddress() || ''"
              >
                {{ coldAddress() ? shortAddr(coldAddress()) : 'Kiritilmagan' }}
              </p>
            </div>
            @if (coldAddress()) {
              <button
                type="button"
                class="admin-copy-btn"
                [class.is-copied]="copiedTarget() === 'cold'"
                (click)="copyAddress('cold', coldAddress())"
              >
                @if (copiedTarget() === 'cold') {
                  Nusxa olindi
                } @else {
                  Nusxalash
                }
              </button>
            }
          </div>
        </div>
      </div>
    </article>
  `,
})
export class AdminWalletHealthComponent {
  private readonly toast = inject(ToastService);

  readonly hotBalance = signal<string>('0');
  readonly hotAddress = signal<string>('');
  readonly coldAddress = signal<string>('');
  readonly maxBalance = signal<string>('');
  readonly autoWithdrawLimit = signal<string>('');
  readonly pendingManual = signal<number>(0);
  readonly copiedTarget = signal<'hot' | 'cold' | null>(null);

  @Input({ required: true }) set hotWalletBalance(val: string) {
    this.hotBalance.set(val || '0');
  }

  @Input() set hotWalletAddress(val: string) {
    this.hotAddress.set(val || '');
  }

  @Input() set coldWalletAddress(val: string) {
    this.coldAddress.set(val || '');
  }

  @Input() set hotWalletMaxBalance(val: string) {
    this.maxBalance.set(val || '');
  }

  @Input() set autoWithdrawLimitValue(val: string) {
    this.autoWithdrawLimit.set(val || '');
  }

  @Input() set pendingManualWithdrawals(val: number) {
    this.pendingManual.set(val || 0);
  }

  readonly hasMaxLimit = computed(() => {
    const parsed = parseScaledDecimal(this.maxBalance());
    return parsed !== null && parsed > 0n;
  });

  readonly fillPct = computed(() => calcRatioPercent(this.hotBalance(), this.maxBalance()));

  readonly health = computed<WalletHealth>(() => {
    const maxVal = parseScaledDecimal(this.maxBalance());
    const balVal = parseScaledDecimal(this.hotBalance()) ?? 0n;
    if (maxVal === null || maxVal <= 0n) {
      return 'unconfigured';
    }
    if (balVal > maxVal) {
      return 'critical';
    }
    if (balVal * 100n >= maxVal * 80n) {
      return 'warning';
    }
    return 'healthy';
  });

  readonly statusLabel = computed(() => {
    switch (this.health()) {
      case 'critical':
        return 'Limitdan oshgan';
      case 'warning':
        return 'Limitga yaqin';
      case 'healthy':
        return 'Me’yorda';
      default:
        return 'Limit sozlanmagan';
    }
  });

  readonly statusPillClass = computed(() => {
    switch (this.health()) {
      case 'critical':
        return 'pill-danger';
      case 'warning':
        return 'pill-gold';
      case 'healthy':
        return 'pill-emerald';
      default:
        return 'pill-muted';
    }
  });

  readonly progressBarClass = computed(() => {
    switch (this.health()) {
      case 'critical':
        return 'is-danger';
      case 'warning':
        return 'is-gold';
      default:
        return 'is-emerald';
    }
  });

  shortAddr(value: string): string {
    return formatShortAddress(value, 10, 8);
  }

  async copyAddress(target: 'hot' | 'cold', address: string): Promise<void> {
    const ok = await copyText(address);
    if (!ok) {
      this.toast.error('Manzildan nusxa olib bo‘lmadi.');
      return;
    }
    this.copiedTarget.set(target);
    this.toast.success(target === 'hot' ? 'Hot Wallet manzili nusxalandi.' : 'Cold Wallet manzili nusxalandi.');
    setTimeout(() => {
      if (this.copiedTarget() === target) {
        this.copiedTarget.set(null);
      }
    }, 1800);
  }
}

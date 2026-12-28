import { DatePipe } from '@angular/common';
import { Component, OnInit, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { ApiService, DashboardStats, TonPipe } from '@shared';
import { AdminAuthService } from '../../core/admin-auth.service';
import { extractErrorMessage, formatInteger } from '../../core/format';
import { AdminWalletHealthComponent } from '../../shared/admin-wallet-health.component';

@Component({
  selector: 'app-dashboard',
  standalone: true,
  imports: [DatePipe, RouterLink, TonPipe, AdminWalletHealthComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Dashboard</h2>
          <p class="admin-subtitle">
            Faqat haqiqiy o‘yinchilarning moliyaviy va o‘yin ko‘rsatkichlari (bot va sinov akkauntlarsiz)
            @if (lastUpdated(); as updated) {
              <span class="ml-2 text-[var(--text-muted)] num">· Yangilandi: {{ updated | date: 'HH:mm:ss' }}</span>
            }
          </p>
        </div>
        <div class="admin-head-actions">
          <a routerLink="/poker-tables" class="admin-btn admin-btn-secondary">
            Poker Stollari
          </a>
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadData()"
            class="admin-btn admin-btn-primary"
          >
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12a9 9 0 1 1-2.6-6.4L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
            <span>{{ loading() ? 'Yangilanmoqda...' : 'Yangilash' }}</span>
          </button>
        </div>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      @if (stats(); as data) {
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <article class="admin-panel p-5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Jami foydalanuvchilar</p>
              <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--bg-elevated)] text-[var(--text-secondary)]">
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                  <circle cx="9.5" cy="8" r="3.5" />
                  <path d="M3.5 19.5a6 6 0 0 1 12 0M16.5 6.8a3 3 0 0 1 0 5.4M18 19.5a4.8 4.8 0 0 0-2.4-4.1" />
                </svg>
              </span>
            </div>
            <p class="mt-3 text-[28px] font-bold tracking-tight text-[var(--text-primary)] num leading-none">
              {{ formatInteger(data.total_users) }}
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Ro‘yxatdan o‘tgan akkauntlar</p>
          </article>

          <article class="admin-panel p-5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Jami depozitlar</p>
              <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--accent-emerald-bg)] text-[var(--accent-emerald)]">
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M12 5v14M6 13l6 6 6-6" />
                </svg>
              </span>
            </div>
            <p class="mt-3 text-[28px] font-bold tracking-tight text-[var(--accent-emerald)] num leading-none">
              {{ data.total_deposits | ton:'grouped' }}
              <span class="ml-1 text-sm font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Tasdiqlangan kiruvchi o‘tkazmalar</p>
          </article>

          <article class="admin-panel p-5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Jami yechib olingan</p>
              <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--accent-danger-bg)] text-[var(--accent-danger)]">
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M12 19V5M6 11l6-6 6 6" />
                </svg>
              </span>
            </div>
            <p class="mt-3 text-[28px] font-bold tracking-tight text-[var(--text-primary)] num leading-none">
              {{ data.total_withdrawals | ton:'grouped' }}
              <span class="ml-1 text-sm font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Yakunlangan chiquvchi o‘tkazmalar</p>
          </article>

          <article class="admin-panel p-5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Sof komissiya / Rake daromadi</p>
              <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--accent-ton-bg)] text-[#60A5FA]">
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M4 17 9 12l4 4 7-8" />
                  <path d="M15 8h5v5" />
                </svg>
              </span>
            </div>
            <p class="mt-3 text-[28px] font-bold tracking-tight text-[#60A5FA] num leading-none">
              {{ (data.total_commission_revenue || data.platform_commission) | ton:'grouped' }}
              <span class="ml-1 text-sm font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">1v1 match komissiyasi va Poker rake</p>
          </article>

          <article class="admin-panel p-5">
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Faol o‘yinlar & Poker o‘yinchilari</p>
              <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--bg-elevated)] text-[var(--accent-gold)]">
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                  <rect x="3" y="7" width="18" height="10" rx="5" />
                  <path d="M8 12h2M9 11v2M15.5 11.5h.01M17.5 12.5h.01" />
                </svg>
              </span>
            </div>
            <div class="mt-3 flex items-baseline gap-5">
              <div>
                <span class="text-[28px] font-bold tracking-tight text-[var(--text-primary)] num leading-none">
                  {{ formatInteger(data.active_matches) }}
                </span>
                <span class="ml-1.5 text-xs font-medium text-[var(--text-muted)]">match</span>
              </div>
              <span class="h-5 w-px bg-[var(--border-subtle)]" aria-hidden="true"></span>
              <div>
                <span class="text-[28px] font-bold tracking-tight text-[var(--accent-emerald)] num leading-none">
                  {{ formatInteger(data.active_poker_players) }}
                </span>
                <span class="ml-1.5 text-xs font-medium text-[var(--text-muted)]">poker</span>
              </div>
            </div>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Hozirda real vaqtda davom etayotganlar</p>
          </article>

          <a
            routerLink="/withdrawals"
            class="admin-panel group block p-5 transition-colors"
            [class]="
              data.pending_manual_withdrawals > 0
                ? 'border border-[var(--accent-gold-border)] bg-[var(--accent-gold-bg)] hover:brightness-110'
                : 'hover:bg-[var(--bg-elevated)]'
            "
          >
            <div class="flex items-center justify-between gap-2">
              <p class="text-xs font-medium text-[var(--text-secondary)]">Qo‘lda tekshirish kutilayotgan</p>
              <span
                class="pill"
                [class]="data.pending_manual_withdrawals > 0 ? 'pill-gold' : 'pill-emerald'"
              >
                {{ data.pending_manual_withdrawals > 0 ? 'Navbat bor' : 'Toza' }}
              </span>
            </div>
            <p
              class="mt-3 text-[28px] font-bold tracking-tight num leading-none"
              [class]="data.pending_manual_withdrawals > 0 ? 'text-[var(--accent-gold)]' : 'text-[var(--text-primary)]'"
            >
              {{ formatInteger(data.pending_manual_withdrawals) }}
              <span class="ml-1 text-sm font-semibold text-[var(--text-muted)]">ta</span>
            </p>
            <p class="mt-2 flex items-center gap-1 text-xs font-medium text-[var(--accent-ton)] group-hover:underline">
              <span>Pul yechish navbatiga o‘tish</span>
              <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M6 3.5 10.5 8 6 12.5" />
              </svg>
            </p>
          </a>
        </div>

        <app-admin-wallet-health
          [hotWalletBalance]="data.hot_wallet_balance"
          [hotWalletAddress]="data.hot_wallet_address"
          [coldWalletAddress]="data.cold_wallet_address"
          [hotWalletMaxBalance]="hotWalletMaxBalance()"
          [autoWithdrawLimitValue]="autoWithdrawLimit()"
          [pendingManualWithdrawals]="data.pending_manual_withdrawals"
        />
      } @else if (loading()) {
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          @for (item of skeletons; track item) {
            <div class="admin-panel p-5 space-y-3">
              <div class="admin-skeleton h-4 w-36"></div>
              <div class="admin-skeleton h-8 w-44"></div>
              <div class="admin-skeleton h-3 w-28"></div>
            </div>
          }
        </div>
        <div class="admin-skeleton h-56 w-full"></div>
      }

      <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
        <a
          routerLink="/poker-tables"
          class="admin-panel p-4 transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--bg-elevated)]"
        >
          <p class="text-sm font-semibold text-[var(--text-primary)]">Poker Stollari</p>
          <p class="mt-1 text-xs text-[var(--text-secondary)]">5/9-max stollarni yaratish, tahrirlash va pauza qilish</p>
        </a>
        <a
          routerLink="/withdrawals"
          class="admin-panel p-4 transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--bg-elevated)]"
        >
          <p class="text-sm font-semibold text-[var(--text-primary)]">Pul yechish (Hot/Cold)</p>
          <p class="mt-1 text-xs text-[var(--text-secondary)]">Hot Hamyondan avtomatik yuborish, tasdiqlash yoki bekor qilish</p>
        </a>
        <a
          routerLink="/tournaments"
          class="admin-panel p-4 transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--bg-elevated)]"
        >
          <p class="text-sm font-semibold text-[var(--text-primary)]">Turnirlar</p>
          <p class="mt-1 text-xs text-[var(--text-secondary)]">Yangi turnir ochish va qaytarib bekor qilish</p>
        </a>
        <a
          routerLink="/settings"
          class="admin-panel p-4 transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--bg-elevated)]"
        >
          <p class="text-sm font-semibold text-[var(--text-primary)]">Sozlamalar va O‘yinlar</p>
          <p class="mt-1 text-xs text-[var(--text-secondary)]">Limitlar, referral, cashback va o‘yin stavkalari</p>
        </a>
      </div>
    </section>
  `,
})
export class DashboardComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AdminAuthService);

  readonly skeletons = [1, 2, 3, 4, 5, 6];
  readonly stats = signal<DashboardStats | null>(null);
  readonly hotWalletMaxBalance = signal<string>('');
  readonly autoWithdrawLimit = signal<string>('');
  readonly loading = signal<boolean>(false);
  readonly error = signal<string>('');
  readonly lastUpdated = signal<Date | null>(null);

  ngOnInit(): void {
    void this.loadData();
  }

  formatInteger(value: number): string {
    return formatInteger(value);
  }

  async loadData(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const [stats, settings] = await Promise.all([
        firstValueFrom(this.api.get<DashboardStats>('/api/admin/dashboard')),
        firstValueFrom(this.api.get<Record<string, string>>('/api/admin/settings')).catch(
          () => ({} as Record<string, string>),
        ),
      ]);
      this.stats.set(stats);
      this.auth.manualReviewCount.set(stats.pending_manual_withdrawals ?? 0);
      this.hotWalletMaxBalance.set(settings['hot_wallet_max_balance'] ?? '');
      this.autoWithdrawLimit.set(settings['auto_withdraw_limit'] ?? '');
      this.lastUpdated.set(new Date());
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Dashboard ma’lumotlarini yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }
}

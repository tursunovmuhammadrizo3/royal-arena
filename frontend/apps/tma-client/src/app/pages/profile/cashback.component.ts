import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  CashbackEntry,
  CashbackHistory,
  SkeletonComponent,
  TonPipe,
  TranslatePipe,
  TranslateService,
} from '@shared';
import { extractErrorMessage } from '../../core/errors';
import { calcEstimatedCashback, parseSignedNanoTon } from '../../core/money';
import { formatCountdown } from '../../core/social.utils';

@Component({
  selector: 'app-cashback',
  standalone: true,
  imports: [CommonModule, RouterLink, SkeletonComponent, TonPipe, TranslatePipe],
  template: `
    <section class="cb-page">
      <header class="sub-header">
        <a routerLink="/profile" class="back-btn" [attr.aria-label]="'common.back' | t">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
            <path d="M15 18l-6-6 6-6" />
          </svg>
        </a>
        <div>
          <h1 class="sub-title">{{ 'profile.cashback_page_title' | t }}</h1>
          <p class="sub-sub">{{ 'profile.cashback_sub' | t }}</p>
        </div>
      </header>

      @if (error()) {
        <div class="alert-danger">
          <span>{{ error() }}</span>
          <button type="button" class="inline-retry" (click)="load()">{{ 'common.retry' | t }}</button>
        </div>
      }

      <article class="card-elevated cb-hero">
        <div class="cb-hero-top">
          <span class="pill pill-violet num">{{ pctDisplay() }}% CASHBACK</span>
          <span class="cb-utc">{{ 'profile.monday_utc' | t }}</span>
        </div>
        <p class="cb-rule">{{ 'profile.cashback_rule' | t: { pct: pctDisplay() } }}</p>

        <div class="cb-grid">
          <div class="cb-tile">
            <span class="cb-lbl">{{ 'profile.week_result' | t }}</span>
            <span class="cb-val num" [class]="netClass(currentWeekNet())">
              {{ currentWeekNet() | ton: 'signed' }} TON
            </span>
            @if (hasEstimated()) {
              <span class="cb-est num">{{ 'profile.est_cashback' | t: { amount: (estimated() | ton) } }}</span>
            }
          </div>

          <div class="cb-tile">
            <span class="cb-lbl">{{ 'profile.next_payout' | t }}</span>
            <span class="cb-val num">{{ countdown() }}</span>
            <span class="cb-hint">{{ 'profile.monday_utc' | t }}</span>
          </div>
        </div>
      </article>

      <article class="card cb-logs">
        <h2 class="sec-title">{{ 'profile.cashback_title' | t }}</h2>
        @if (loading() && logs().length === 0) {
          <app-skeleton variant="tx-row" [count]="3" />
        } @else if (logs().length === 0) {
          <p class="empty-msg">{{ 'profile.cashback_empty' | t }}</p>
        } @else {
          @for (entry of logs(); track entry.id) {
            <div class="cb-row">
              <div class="cb-row-left">
                <span class="cb-week num">{{ 'profile.week_label' | t: { date: entry.week_start } }}</span>
                <span class="cb-net num">{{ 'profile.result_label' | t }} {{ entry.net_result | ton: 'signed' }} TON</span>
              </div>
              <span class="cb-amt num">+{{ entry.cashback_amount | ton }} TON</span>
            </div>
          }
        }
      </article>
    </section>
  `,
  styles: `
    .cb-page {
      display: flex;
      flex-direction: column;
      gap: 13px;
      padding-bottom: 14px;
    }

    .sub-header {
      display: flex;
      align-items: center;
      gap: 10px;
    }

    .back-btn {
      width: 38px;
      height: 38px;
      border-radius: 12px;
      background: var(--bg-surface);
      color: var(--text-primary);
      box-shadow: var(--shadow-surface);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      text-decoration: none;
    }

    .sub-title {
      margin: 0;
      font-size: 18px;
      font-weight: 900;
      color: var(--text-primary);
    }

    .sub-sub {
      margin: 1px 0 0;
      font-size: 11.5px;
      color: var(--text-secondary);
    }

    .cb-hero {
      padding: 16px;
      display: flex;
      flex-direction: column;
      gap: 12px;
      background-image: var(--glow-hero);
    }

    .cb-hero-top {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .cb-utc {
      font-size: 11px;
      font-weight: 700;
      color: var(--text-secondary);
    }

    .cb-rule {
      margin: 0;
      padding: 11px 12px;
      border-radius: var(--radius-md);
      background: var(--bg-inset);
      color: var(--text-secondary);
      font-size: 12px;
      line-height: 1.48;
    }

    .cb-grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 9px;
    }

    .cb-tile {
      padding: 12px;
      border-radius: var(--radius-md);
      background: var(--bg-surface);
      display: flex;
      flex-direction: column;
      gap: 4px;
    }

    .cb-lbl {
      font-size: 10.5px;
      font-weight: 700;
      color: var(--text-muted);
    }

    .cb-val {
      font-size: 15px;
      font-weight: 900;
      color: var(--text-primary);
    }

    .cb-est {
      font-size: 10.5px;
      font-weight: 700;
      color: var(--accent-emerald);
    }

    .cb-hint {
      font-size: 10.5px;
      color: var(--text-muted);
    }

    .cb-logs {
      padding: 14px;
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .sec-title {
      margin: 0;
      font-size: 14px;
      font-weight: 800;
    }

    .cb-row {
      padding: 10px 0;
      border-bottom: 1px solid var(--border-subtle);
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .cb-row:last-child {
      border-bottom: none;
    }

    .cb-row-left {
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .cb-week {
      font-size: 12.5px;
      font-weight: 700;
    }

    .cb-net {
      font-size: 11px;
      color: var(--text-muted);
    }

    .cb-amt {
      font-size: 13px;
      font-weight: 800;
      color: var(--accent-emerald);
    }

    .net-positive {
      color: var(--accent-emerald);
    }

    .net-negative {
      color: #FCA5A5;
    }

    .empty-msg {
      margin: 0;
      font-size: 12px;
      color: var(--text-secondary);
      text-align: center;
      padding: 14px 4px;
    }

    .inline-retry {
      border: none;
      background: transparent;
      color: var(--text-primary);
      font-size: 12px;
      font-weight: 800;
      cursor: pointer;
    }
  `,
})
export class CashbackComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly i18n = inject(TranslateService);

  private clockHandle: ReturnType<typeof setInterval> | null = null;

  readonly data = signal<CashbackHistory | null>(null);
  readonly loading = signal<boolean>(true);
  readonly error = signal<string>('');
  readonly nowMs = signal<number>(Date.now());

  readonly pctDisplay = computed(() => {
    const raw = (this.data()?.cashback_pct ?? '1').trim();
    return raw.includes('.') ? raw.replace(/\.?0+$/, '') : raw;
  });

  readonly currentWeekNet = computed(() => this.data()?.current_week_net ?? '0');

  readonly estimated = computed(() =>
    calcEstimatedCashback(this.currentWeekNet(), this.data()?.cashback_pct ?? '1'),
  );

  readonly hasEstimated = computed(() => {
    const nano = parseSignedNanoTon(this.currentWeekNet());
    return nano !== null && nano < 0n;
  });

  readonly countdown = computed(() => formatCountdown(this.data()?.next_payout_utc, this.nowMs()));

  readonly logs = computed<CashbackEntry[]>(() => {
    const h = this.data();
    return h?.logs ?? h?.items ?? [];
  });

  ngOnInit(): void {
    void this.load();
    this.clockHandle = setInterval(() => {
      this.nowMs.set(Date.now());
    }, 1000);
  }

  ngOnDestroy(): void {
    if (this.clockHandle !== null) {
      clearInterval(this.clockHandle);
      this.clockHandle = null;
    }
  }

  netClass(value: string): string {
    const nano = parseSignedNanoTon(value);
    if (nano === null || nano === 0n) {
      return '';
    }
    return nano > 0n ? 'net-positive' : 'net-negative';
  }

  async load(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const resp = await firstValueFrom(
        this.api.get<CashbackHistory>('/api/v1/cashback/history', { limit: 30, offset: 0 }),
      );
      this.data.set(resp);
    } catch (err) {
      this.error.set(extractErrorMessage(err, this.i18n.t('profile.load_err')));
    } finally {
      this.loading.set(false);
    }
  }
}

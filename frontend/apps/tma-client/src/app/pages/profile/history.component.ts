import { CommonModule } from '@angular/common';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  BottomSheetComponent,
  GameCode,
  MatchHistoryItem,
  MatchHistoryResponse,
  SkeletonComponent,
  ToastService,
  TonPipe,
  TranslatePipe,
  TranslateService,
} from '@shared';
import { extractErrorMessage } from '../../core/errors';
import { GameIconComponent } from '../../core/game-icon.component';
import { parseSignedNanoTon } from '../../core/money';
import { cleanHandle, copyTextToClipboard } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

type HistoryFilter = 'all' | GameCode;

const PAGE_SIZE = 20;

@Component({
  selector: 'app-profile-history',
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
  template: `
    <section class="hist-page">
      <header class="sub-header">
        <a routerLink="/profile" class="back-btn" [attr.aria-label]="'common.back' | t">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
            <path d="M15 18l-6-6 6-6" />
          </svg>
        </a>
        <div>
          <h1 class="sub-title">{{ 'profile.history_page_title' | t }}</h1>
          <p class="sub-sub">{{ 'profile.history_page_sub' | t }}</p>
        </div>
      </header>

      <div class="filter-row" role="group">
        @for (opt of filterOptions; track opt.id) {
          <button
            type="button"
            class="filter-chip"
            [class.filter-active]="gameFilter() === opt.id"
            (click)="setFilter(opt.id)"
          >
            {{ opt.labelKey | t }}
          </button>
        }
      </div>

      @if (loading() && items().length === 0) {
        <div class="card px-3.5 py-2">
          <app-skeleton variant="tx-row" [count]="5" />
        </div>
      } @else if (filteredItems().length === 0) {
        <div class="card empty-box">
          <p class="empty-msg">{{ 'profile.history_empty' | t }}</p>
        </div>
      } @else {
        <div class="card list-card">
          @for (match of filteredItems(); track match.id) {
            <article class="history-row">
              <div class="row-top">
                <div class="game-ico" [class]="'game-ico-' + match.game_code" aria-hidden="true">
                  <app-game-icon [game]="match.game_code" [size]="16" />
                </div>

                <div class="row-mid">
                  <div class="row-title-wrap">
                    <span class="row-title">{{ gameLabel(match.game_code) }}</span>
                    <span class="pill" [class]="outcomePillClass(match.outcome)">
                      {{ outcomeLabel(match.outcome) }}
                    </span>
                  </div>
                  <span class="row-sub">
                    {{ 'common.opponent' | t }}: {{ opponentLabel(match) }} · <span class="num">{{ match.finished_at | date: 'dd.MM HH:mm' }}</span>
                  </span>
                </div>

                <div class="row-right">
                  <span class="row-amt num" [class]="netClass(match.net_amount)">
                    {{ match.net_amount | ton: 'signed' }} TON
                  </span>
                  <span class="row-stake num">{{ 'common.stake' | t }}: {{ match.stake_amount | ton }} TON</span>
                </div>
              </div>

              <div class="row-actions">
                <button
                  type="button"
                  class="meta-chip num"
                  (click)="copyValue('' + match.id, 'profile.match_id_copied', 'm_' + match.id)"
                >
                  <span>ID #{{ match.id }}</span>
                </button>
                <button type="button" class="fair-chip" (click)="selected.set(match)">
                  <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z" /><path d="m9 12 2 2 4-4" /></svg>
                  <span>{{ 'profile.fair_play' | t }}</span>
                </button>
              </div>
            </article>
          }
        </div>

        @if (hasMore()) {
          <button
            type="button"
            class="btn btn-secondary full-btn"
            [disabled]="loadingMore()"
            (click)="loadMore()"
          >
            {{ loadingMore() ? ('common.loading_more' | t) : ('common.load_more' | t) }}
          </button>
        }
      }
    </section>

    <app-bottom-sheet
      [open]="selected() !== null"
      [title]="'profile.fair_title' | t"
      [subtitle]="selected() ? gameLabel(selected()!.game_code) + ' · #' + selected()!.id : ''"
      (closed)="selected.set(null)"
    >
      @if (selected(); as m) {
        <div class="sheet-stack">
          <div class="kv-grid">
            <div class="kv-box">
              <span class="kv-lbl">{{ 'profile.result' | t }}</span>
              <span class="kv-val num" [class]="netClass(m.net_amount)">
                {{ outcomeLabel(m.outcome) }} · {{ m.net_amount | ton: 'signed' }} TON
              </span>
            </div>
            <div class="kv-box">
              <span class="kv-lbl">{{ 'common.opponent' | t }}</span>
              <span class="kv-val">{{ opponentLabel(m) }}</span>
            </div>
            <div class="kv-box">
              <span class="kv-lbl">{{ 'common.stake' | t }}</span>
              <span class="kv-val num">{{ m.stake_amount | ton }} TON</span>
            </div>
            <div class="kv-box">
              <span class="kv-lbl">{{ 'common.payout' | t }}</span>
              <span class="kv-val net-positive num">{{ m.payout_amount | ton }} TON</span>
            </div>
          </div>

          <div class="rng-box">
            <div class="rng-head">
              <span class="kv-lbl">{{ 'profile.seed_hash' | t }}</span>
              @if (m.rng_seed_hash) {
                <button
                  type="button"
                  class="copy-inline-btn"
                  (click)="copyValue(m.rng_seed_hash, 'profile.rng_copied', 'rng_' + m.id)"
                >
                  {{ copiedKey() === 'rng_' + m.id ? ('common.copied' | t) : ('common.copy' | t) }}
                </button>
              }
            </div>
            @if (m.rng_seed_hash) {
              <code class="rng-hash">{{ m.rng_seed_hash }}</code>
            } @else {
              <p class="empty-msg">{{ 'profile.no_hash' | t }}</p>
            }
          </div>

          <p class="rule-note">{{ 'profile.rng_explain' | t }}</p>
        </div>
      }
      <div sheet-footer>
        <button type="button" class="btn btn-secondary full-btn" (click)="selected.set(null)">
          {{ 'common.close' | t }}
        </button>
      </div>
    </app-bottom-sheet>
  `,
  styles: `
    .hist-page,
    .sheet-stack {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }

    .hist-page {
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
    }

    .sub-sub {
      margin: 1px 0 0;
      font-size: 11.5px;
      color: var(--text-secondary);
    }

    .filter-row {
      display: flex;
      gap: 6px;
      overflow-x: auto;
      scrollbar-width: none;
    }

    .filter-row::-webkit-scrollbar {
      display: none;
    }

    .filter-chip {
      height: 32px;
      padding: 0 12px;
      border: none;
      border-radius: var(--radius-pill);
      background: var(--bg-surface);
      color: var(--text-secondary);
      font-size: 11.5px;
      font-weight: 700;
      white-space: nowrap;
      cursor: pointer;
    }

    .filter-active {
      background: var(--accent-primary);
      color: var(--text-on-primary);
    }

    .list-card {
      overflow: hidden;
    }

    .history-row {
      padding: 12px 14px;
      border-bottom: 1px solid var(--border-subtle);
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .history-row:last-child {
      border-bottom: none;
    }

    .row-top {
      display: flex;
      align-items: flex-start;
      gap: 10px;
    }

    .game-ico {
      width: 34px;
      height: 34px;
      border-radius: 10px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .game-ico-poker { background: rgba(16, 185, 129, 0.18); color: #34D399; }
    .game-ico-bura { background: rgba(244, 63, 94, 0.18); color: #FB7185; }
    .game-ico-checkers { background: rgba(56, 189, 248, 0.18); color: #38BDF8; }
    .game-ico-chess { background: rgba(245, 183, 0, 0.18); color: var(--accent-gold); }

    .row-mid {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      gap: 3px;
    }

    .row-title-wrap {
      display: flex;
      align-items: center;
      gap: 6px;
    }

    .row-title {
      font-size: 13px;
      font-weight: 800;
    }

    .row-sub {
      font-size: 11px;
      color: var(--text-secondary);
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .row-right {
      display: flex;
      flex-direction: column;
      align-items: flex-end;
      gap: 2px;
      flex-shrink: 0;
    }

    .row-amt {
      font-size: 13px;
      font-weight: 800;
    }

    .row-stake {
      font-size: 10px;
      color: var(--text-muted);
    }

    .row-actions {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .meta-chip,
    .fair-chip {
      height: 27px;
      padding: 0 9px;
      border: none;
      border-radius: var(--radius-pill);
      background: var(--bg-elevated);
      color: var(--text-secondary);
      font-size: 10.5px;
      font-weight: 700;
      display: inline-flex;
      align-items: center;
      gap: 5px;
      cursor: pointer;
    }

    .fair-chip {
      background: var(--accent-ton-bg);
      color: #60A5FA;
    }

    .net-positive { color: var(--accent-emerald); }
    .net-negative { color: #FCA5A5; }

    .empty-box {
      padding: 28px 16px;
      text-align: center;
    }

    .empty-msg {
      margin: 0;
      font-size: 12px;
      color: var(--text-secondary);
    }

    .kv-grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 8px;
    }

    .kv-box,
    .rng-box {
      padding: 11px 12px;
      border-radius: var(--radius-md);
      background: var(--bg-inset);
      display: flex;
      flex-direction: column;
      gap: 4px;
    }

    .kv-lbl {
      font-size: 10.5px;
      font-weight: 700;
      color: var(--text-muted);
    }

    .kv-val {
      font-size: 12.5px;
      font-weight: 800;
    }

    .rng-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
    }

    .copy-inline-btn {
      padding: 4px 10px;
      border: none;
      border-radius: var(--radius-pill);
      background: var(--accent-ton-bg);
      color: #60A5FA;
      font-size: 11px;
      font-weight: 700;
      cursor: pointer;
    }

    .rng-hash {
      word-break: break-all;
      font-size: 11.5px;
      color: var(--text-primary);
    }

    .rule-note {
      margin: 0;
      font-size: 11.5px;
      color: var(--text-secondary);
      line-height: 1.48;
    }

    .full-btn {
      width: 100%;
    }
  `,
})
export class ProfileHistoryComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);

  readonly filterOptions: readonly { id: HistoryFilter; labelKey: string }[] = [
    { id: 'all', labelKey: 'common.all' },
    { id: 'poker', labelKey: 'game.poker' },
    { id: 'bura', labelKey: 'game.bura' },
    { id: 'checkers', labelKey: 'game.checkers' },
    { id: 'chess', labelKey: 'game.chess' },
  ];

  readonly items = signal<MatchHistoryItem[]>([]);
  readonly gameFilter = signal<HistoryFilter>('all');
  readonly loading = signal<boolean>(true);
  readonly loadingMore = signal<boolean>(false);
  readonly hasMore = signal<boolean>(false);
  readonly selected = signal<MatchHistoryItem | null>(null);
  readonly copiedKey = signal<string>('');

  readonly filteredItems = computed(() => {
    const f = this.gameFilter();
    const list = this.items();
    return f === 'all' ? list : list.filter((item) => item.game_code === f);
  });

  ngOnInit(): void {
    void this.load(false);
  }

  setFilter(f: HistoryFilter): void {
    this.telegram.haptic('light');
    this.gameFilter.set(f);
  }

  gameLabel(code: GameCode): string {
    return this.i18n.t(`game.${code}`);
  }

  outcomeLabel(outcome: MatchHistoryItem['outcome']): string {
    return this.i18n.t(`profile.outcome_${outcome}`);
  }

  outcomePillClass(outcome: MatchHistoryItem['outcome']): string {
    if (outcome === 'win') {
      return 'pill-emerald';
    }
    if (outcome === 'loss') {
      return 'pill-danger';
    }
    return 'pill-muted';
  }

  netClass(value: string): string {
    const nano = parseSignedNanoTon(value);
    if (nano === null || nano === 0n) {
      return '';
    }
    return nano > 0n ? 'net-positive' : 'net-negative';
  }

  opponentLabel(match: MatchHistoryItem): string {
    const handle = cleanHandle(match.opponent_username);
    if (handle) {
      return `@${handle}`;
    }
    if (match.opponent_id) {
      return `ID ${match.opponent_id}`;
    }
    return this.i18n.t('common.opponent');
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

  async load(append: boolean): Promise<void> {
    if (append) {
      this.loadingMore.set(true);
    } else {
      this.loading.set(true);
    }
    try {
      const offset = append ? this.items().length : 0;
      const resp = await firstValueFrom(
        this.api.get<MatchHistoryResponse>('/api/v1/matches/history', {
          limit: PAGE_SIZE,
          offset,
        }),
      );
      const batch = resp.items ?? [];
      this.items.update((prev) => (append ? [...prev, ...batch] : batch));
      this.hasMore.set(batch.length === PAGE_SIZE);
    } catch (err) {
      this.toast.error(extractErrorMessage(err, this.i18n.t('profile.history_err')));
    } finally {
      this.loading.set(false);
      this.loadingMore.set(false);
    }
  }

  loadMore(): void {
    void this.load(true);
  }
}

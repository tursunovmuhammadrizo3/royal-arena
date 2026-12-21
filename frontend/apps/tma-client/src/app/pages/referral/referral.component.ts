import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  ReferralInvite,
  ReferralInvitesResponse,
  ReferralStats,
  SkeletonComponent,
  ToastService,
  TonPipe,
  Transaction,
  TransactionsResponse,
  TranslatePipe,
  TranslateService,
} from '@shared';
import { environment } from '../../../environments/environment';
import { SessionService } from '../../core/session.service';
import { copyTextToClipboard } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

@Component({
  selector: 'app-referral',
  standalone: true,
  imports: [CommonModule, SkeletonComponent, TonPipe, TranslatePipe],
  template: `
    <section class="ref-page">
      <div class="ref-hero card-elevated">
        <div class="ref-hero-glow" aria-hidden="true"></div>
        <div class="ref-hero-art" aria-hidden="true">
          <svg viewBox="0 0 132 132" width="118" height="118" fill="none">
            <defs>
              <linearGradient id="rfBox" x1="16" y1="22" x2="112" y2="118" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#C4B5FD" />
                <stop offset="48%" stop-color="#7C3AED" />
                <stop offset="100%" stop-color="#3B0764" />
              </linearGradient>
              <linearGradient id="rfGold" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FFFBEB" />
                <stop offset="52%" stop-color="#F5B700" />
                <stop offset="100%" stop-color="#B45309" />
              </linearGradient>
            </defs>
            <circle cx="66" cy="66" r="54" fill="#A78BFA" opacity="0.22" />
            <ellipse cx="66" cy="112" rx="44" ry="9" fill="#000000" opacity="0.38" />
            <rect x="26" y="54" width="76" height="54" rx="12" fill="url(#rfBox)" stroke="#EDE9FE" stroke-width="1.8" />
            <rect x="20" y="38" width="88" height="20" rx="7" fill="url(#rfBox)" stroke="#F5F3FF" stroke-width="1.8" />
            <rect x="56" y="38" width="16" height="70" fill="url(#rfGold)" />
            <path d="M64 38c-10-18-29-14-26-2 1.6 6.4 14.5 7 26 2ZM64 38c10-18 29-14 26-2-1.6 6.4-14.5 7-26 2Z" fill="url(#rfGold)" stroke="#78350F" stroke-width="1.2" />
            <g transform="translate(88 74)">
              <circle cx="0" cy="4" r="20" fill="#000000" opacity="0.35" />
              <circle cx="0" cy="0" r="19" fill="url(#rfGold)" stroke="#FFFBEB" stroke-width="2.2" />
              <circle cx="0" cy="0" r="14" fill="none" stroke="#92400E" stroke-opacity="0.45" stroke-width="1.2" />
              <text x="0" y="5.5" text-anchor="middle" fill="#451A03" font-size="13" font-weight="900" font-family="Inter, sans-serif">{{ pctDisplay() }}%</text>
            </g>
            <circle cx="28" cy="24" r="3" fill="#FEF08A" opacity="0.9" />
            <circle cx="104" cy="28" r="2.4" fill="#DDD6FE" opacity="0.85" />
          </svg>
        </div>

        <div class="ref-hero-copy">
          <span class="pill pill-gold num">{{ 'referral.hero_badge' | t: { pct: pctDisplay() } }}</span>
          <h1 class="ref-title">{{ 'referral.hero_title' | t }}</h1>
          <p class="ref-sub">{{ 'referral.hero_sub' | t: { pct: pctDisplay() } }}</p>
        </div>
      </div>

      <article class="card ref-link-card">
        <span class="ref-field-lbl">{{ 'referral.link_label' | t }}</span>
        <div class="ref-link-pill">
          <span class="ref-link-text font-mono">{{ effectiveLink() }}</span>
        </div>

        <div class="ref-btn-pair">
          <button type="button" class="btn btn-secondary ref-action-btn" (click)="copyLink()">
            @if (copied()) {
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="m5 12 4 4L19 6" />
              </svg>
              <span>{{ 'common.copied' | t }}</span>
            } @else {
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <rect x="9" y="9" width="11" height="11" rx="2" />
                <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
              </svg>
              <span>{{ 'common.copy' | t }}</span>
            }
          </button>

          <button type="button" class="btn btn-ton ref-action-btn" (click)="shareLink()">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="m22 2-7 20-4-9-9-4Z" />
              <path d="M22 2 11 13" />
            </svg>
            <span>{{ 'common.share_tg' | t }}</span>
          </button>
        </div>
      </article>

      <div class="kpi-grid">
        <div class="card kpi-tile">
          <span class="kpi-label">{{ 'profile.invited' | t }}</span>
          <span class="kpi-value num">{{ stats()?.invited_count ?? 0 }}</span>
        </div>
        <div class="card kpi-tile">
          <span class="kpi-label">{{ 'profile.active_dep' | t }}</span>
          <span class="kpi-value num">{{ stats()?.active_depositors ?? 0 }}</span>
        </div>
        <div class="card kpi-tile">
          <span class="kpi-label">{{ 'profile.total_earned' | t }}</span>
          <span class="kpi-value kpi-emerald num">{{ stats()?.total_earned | ton }} TON</span>
        </div>
      </div>

      <article class="card ref-invite-card">
        <div class="invite-heading">
          <h2 class="sec-title">{{ 'referral.invites_title' | t }}</h2>
          <span class="invite-total num">{{ inviteTotal() }}</span>
        </div>
        @if (loadingInvites() && invitees().length === 0) {
          <app-skeleton variant="tx-row" [count]="3" />
        } @else if (inviteListError() && invitees().length === 0) {
          <p class="empty-msg">{{ 'referral.invites_error' | t }}</p>
          <button type="button" class="btn btn-secondary invites-more" (click)="retryInvites()">
            {{ 'referral.invites_retry' | t }}
          </button>
        } @else if (invitees().length === 0) {
          <p class="empty-msg">{{ 'referral.invites_empty' | t }}</p>
        } @else {
          <div class="invite-list">
            @for (invite of invitees(); track $index) {
              <div class="invite-row">
                <span class="invite-avatar" aria-hidden="true">
                  {{ (invite.display_name || invite.username || 'D').charAt(0).toUpperCase() }}
                </span>
                <div class="invite-meta">
                  <span class="invite-name">{{ invite.display_name || (invite.username ? '@' + invite.username : 'Foydalanuvchi') }}</span>
                  @if (invite.username && invite.display_name) {
                    <span class="invite-handle">&#64;{{ invite.username }}</span>
                  }
                </div>
                <div class="invite-details">
                  <span class="invite-status" [class.invite-status-deposited]="invite.has_deposited">
                    {{ (invite.has_deposited ? 'referral.invite_deposited' : 'referral.invite_pending') | t }}
                  </span>
                  <span class="invite-date num">{{ invite.joined_at | date: 'dd.MM.yyyy' }}</span>
                </div>
              </div>
            }
          </div>
          @if (inviteListError()) {
            <p class="empty-msg">{{ 'referral.invites_error' | t }}</p>
            <button type="button" class="btn btn-secondary invites-more" (click)="retryInvites()">
              {{ 'referral.invites_retry' | t }}
            </button>
          } @else if (hasMoreInvites()) {
            <button
              type="button"
              class="btn btn-secondary invites-more"
              [disabled]="loadingMoreInvites()"
              (click)="loadMoreInvites()"
            >
              {{ (loadingMoreInvites() ? 'referral.invites_loading_more' : 'referral.invites_load_more') | t }}
            </button>
          }
        }
      </article>

      <article class="card ref-steps-card">
        <h2 class="sec-title">{{ 'referral.how_title' | t }}</h2>
        <div class="steps-grid">
          <div class="step-box">
            <span class="step-icon step-icon-violet" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="18" cy="5" r="3" />
                <circle cx="6" cy="12" r="3" />
                <circle cx="18" cy="19" r="3" />
                <path d="m8.6 13.5 6.8 4M15.4 6.5l-6.8 4" />
              </svg>
            </span>
            <span class="step-title">{{ 'referral.step1_t' | t }}</span>
            <span class="step-sub">{{ 'referral.step1_b' | t }}</span>
          </div>

          <div class="step-box">
            <span class="step-icon step-icon-ton" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 20L4.8 8.2C4.2 7.2 4.9 6 6 6h12c1.1 0 1.8 1.2 1.2 2.2L12 20Z" />
                <path d="M12 6v14" />
              </svg>
            </span>
            <span class="step-title">{{ 'referral.step2_t' | t }}</span>
            <span class="step-sub">{{ 'referral.step2_b' | t }}</span>
          </div>

          <div class="step-box">
            <span class="step-icon step-icon-gold" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="12" cy="12" r="9" />
                <path d="M12 7v10M9 10h6M9 14h6" />
              </svg>
            </span>
            <span class="step-title">{{ 'referral.step3_t' | t: { pct: pctDisplay() } }}</span>
            <span class="step-sub">{{ 'referral.step3_b' | t }}</span>
          </div>
        </div>
      </article>

      <article class="card ref-log-card">
        <h2 class="sec-title">{{ 'referral.log_title' | t }}</h2>
        @if (loading() && earnings().length === 0) {
          <app-skeleton variant="tx-row" [count]="3" />
        } @else if (earnings().length === 0) {
          <p class="empty-msg">{{ 'referral.log_empty' | t }}</p>
        } @else {
          <div class="log-list">
            @for (tx of earnings(); track tx.id) {
              <div class="log-row">
                <div class="log-left">
                  <span class="log-badge" aria-hidden="true">
                    <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round">
                      <path d="M12 5v14M5 12h14" />
                    </svg>
                  </span>
                  <div class="log-meta">
                    <span class="log-name">{{ 'referral.log_item' | t }}</span>
                    <span class="log-time num">{{ tx.created_at | date: 'dd.MM.yyyy HH:mm' }}</span>
                  </div>
                </div>
                <span class="log-amt num">+{{ tx.amount | ton }} TON</span>
              </div>
            }
          </div>
        }
      </article>
    </section>
  `,
  styles: `
    .ref-page {
      display: flex;
      flex-direction: column;
      gap: 13px;
      padding-bottom: 14px;
    }

    .ref-hero {
      position: relative;
      overflow: hidden;
      padding: 20px 16px;
      min-height: 162px;
      background: radial-gradient(circle at 86% 24%, rgba(167, 139, 250, 0.4) 0%, transparent 58%),
        linear-gradient(135deg, #24104A 0%, #5B21B6 58%, #1C1338 100%);
      box-shadow: var(--shadow-elevated), inset 0 1px 0 rgba(255, 255, 255, 0.16);
      display: flex;
      align-items: center;
    }

    .ref-hero-glow {
      position: absolute;
      inset: 0;
      background: radial-gradient(circle at 88% 82%, rgba(245, 183, 0, 0.24) 0%, transparent 55%);
      pointer-events: none;
    }

    .ref-hero-art {
      position: absolute;
      right: -2px;
      bottom: 6px;
      pointer-events: none;
      filter: drop-shadow(0 12px 18px rgba(0, 0, 0, 0.42));
    }

    .ref-hero-copy {
      position: relative;
      z-index: 2;
      max-width: 66%;
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 8px;
    }

    .ref-title {
      margin: 0;
      font-size: 20px;
      font-weight: 900;
      line-height: 1.15;
      letter-spacing: -0.025em;
      color: #FFFFFF;
    }

    .ref-sub {
      margin: 0;
      font-size: 12px;
      font-weight: 500;
      line-height: 1.42;
      color: rgba(248, 250, 252, 0.86);
    }

    .ref-link-card,
    .ref-steps-card,
    .ref-log-card {
      padding: 14px;
      display: flex;
      flex-direction: column;
      gap: 11px;
    }

    .ref-field-lbl {
      font-size: 11.5px;
      font-weight: 700;
      color: var(--text-secondary);
    }

    .ref-link-pill {
      padding: 11px 13px;
      border-radius: var(--radius-md);
      background: var(--bg-inset);
      box-shadow: inset 0 2px 6px rgba(0, 0, 0, 0.36);
      overflow: hidden;
    }

    .ref-link-text {
      display: block;
      font-size: 12px;
      color: var(--text-primary);
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .ref-btn-pair {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 9px;
    }

    .ref-action-btn {
      width: 100%;
    }

    .kpi-grid {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 8px;
    }

    .kpi-tile {
      padding: 12px 10px;
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 4px;
    }

    .kpi-label {
      font-size: 10.5px;
      font-weight: 700;
      color: var(--text-muted);
      line-height: 1.2;
    }

    .kpi-value {
      font-size: 15px;
      font-weight: 900;
      color: var(--text-primary);
      line-height: 1.15;
    }

    .kpi-emerald {
      color: var(--accent-emerald);
      font-size: 13px;
    }

    .ref-invite-card {
      padding: 14px;
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .invite-heading {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .invite-total {
      min-width: 26px;
      padding: 4px 8px;
      border-radius: var(--radius-pill);
      background: var(--accent-violet-bg);
      color: #C4B5FD;
      font-size: 11px;
      font-weight: 800;
      text-align: center;
    }

    .invite-list {
      display: flex;
      flex-direction: column;
    }

    .invite-row {
      display: flex;
      align-items: center;
      gap: 9px;
      padding: 10px 0;
      border-bottom: 1px solid var(--border-subtle);
    }

    .invite-row:last-child {
      border-bottom: none;
    }

    .invite-avatar {
      width: 34px;
      height: 34px;
      border-radius: 11px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      background: var(--accent-violet-bg);
      color: #C4B5FD;
      font-size: 13px;
      font-weight: 900;
    }

    .invite-meta {
      min-width: 0;
      flex: 1;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .invite-name {
      overflow: hidden;
      color: var(--text-primary);
      font-size: 12px;
      font-weight: 800;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .invite-handle,
    .invite-date {
      color: var(--text-muted);
      font-size: 10px;
    }

    .invite-details {
      display: flex;
      flex-direction: column;
      align-items: flex-end;
      gap: 4px;
      flex-shrink: 0;
    }

    .invite-status {
      padding: 4px 7px;
      border-radius: var(--radius-pill);
      background: var(--accent-gold-bg);
      color: var(--accent-gold);
      font-size: 9px;
      font-weight: 800;
      white-space: nowrap;
    }

    .invite-status-deposited {
      background: var(--accent-emerald-bg);
      color: var(--accent-emerald);
    }

    .invites-more {
      width: 100%;
      min-height: 38px;
    }

    .sec-title {
      margin: 0;
      font-size: 14px;
      font-weight: 800;
      color: var(--text-primary);
    }

    .steps-grid {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 8px;
    }

    .step-box {
      padding: 11px 8px;
      border-radius: var(--radius-md);
      background: var(--bg-inset);
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 6px;
    }

    .step-icon {
      width: 32px;
      height: 32px;
      border-radius: 10px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
    }

    .step-icon-violet {
      background: var(--accent-violet-bg);
      color: #C4B5FD;
    }

    .step-icon-ton {
      background: var(--accent-ton-bg);
      color: #60A5FA;
    }

    .step-icon-gold {
      background: var(--accent-gold-bg);
      color: var(--accent-gold);
    }

    .step-title {
      font-size: 11px;
      font-weight: 800;
      color: var(--text-primary);
      line-height: 1.25;
    }

    .step-sub {
      font-size: 10px;
      font-weight: 500;
      color: var(--text-secondary);
      line-height: 1.3;
    }

    .log-list {
      display: flex;
      flex-direction: column;
    }

    .log-row {
      padding: 10px 0;
      border-bottom: 1px solid var(--border-subtle);
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .log-row:last-child {
      border-bottom: none;
    }

    .log-left {
      display: flex;
      align-items: center;
      gap: 9px;
      min-width: 0;
    }

    .log-badge {
      width: 30px;
      height: 30px;
      border-radius: 9px;
      background: var(--accent-emerald-bg);
      color: var(--accent-emerald);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .log-meta {
      display: flex;
      flex-direction: column;
      gap: 1px;
      min-width: 0;
    }

    .log-name {
      font-size: 12.5px;
      font-weight: 700;
      color: var(--text-primary);
    }

    .log-time {
      font-size: 10.5px;
      color: var(--text-muted);
    }

    .log-amt {
      font-size: 13px;
      font-weight: 800;
      color: var(--accent-emerald);
      white-space: nowrap;
    }

    .empty-msg {
      margin: 0;
      font-size: 12px;
      color: var(--text-secondary);
      text-align: center;
      padding: 14px 4px;
    }
  `,
})
export class ReferralComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);

  private copyTimer: ReturnType<typeof setTimeout> | null = null;

  readonly stats = signal<ReferralStats | null>(null);
  readonly earnings = signal<Transaction[]>([]);
  readonly invitees = signal<ReferralInvite[]>([]);
  readonly inviteTotal = signal<number>(0);
  readonly loading = signal<boolean>(true);
  readonly loadingInvites = signal<boolean>(true);
  readonly loadingMoreInvites = signal<boolean>(false);
  readonly inviteListError = signal<boolean>(false);
  readonly copied = signal<boolean>(false);
  readonly hasMoreInvites = computed(() => this.invitees().length < this.inviteTotal());

  readonly pctDisplay = computed(() => {
    const raw = (this.stats()?.referral_pct ?? '2').trim();
    return raw.includes('.') ? raw.replace(/\.?0+$/, '') : raw;
  });

  readonly effectiveLink = computed(() => {
    const serverLink = this.stats()?.referral_link?.trim();
    if (serverLink) {
      return serverLink;
    }
    const profileLink = this.session.user()?.referral_link?.trim();
    if (profileLink) {
      return profileLink;
    }
    const publicCode = this.session.user()?.public_code;
    return publicCode ? `https://t.me/${environment.botUsername}?startapp=ref_${publicCode}` : '';
  });

  ngOnInit(): void {
    void this.loadData();
  }

  ngOnDestroy(): void {
    if (this.copyTimer !== null) {
      clearTimeout(this.copyTimer);
      this.copyTimer = null;
    }
  }

  async copyLink(): Promise<void> {
    const ok = await copyTextToClipboard(this.effectiveLink());
    if (!ok) {
      this.telegram.haptic('error');
      this.toast.error(this.i18n.t('common.copy_failed'));
      return;
    }
    this.telegram.haptic('success');
    this.copied.set(true);
    this.toast.success(this.i18n.t('profile.ref_copied'));
    if (this.copyTimer !== null) {
      clearTimeout(this.copyTimer);
    }
    this.copyTimer = setTimeout(() => {
      this.copied.set(false);
    }, 1800);
  }

  shareLink(): void {
    this.telegram.haptic('light');
    this.telegram.shareLink(this.effectiveLink(), this.i18n.t('profile.share_text'));
  }

  async retryInvites(): Promise<void> {
    try {
      await this.fetchInvitePage(0, false);
    } catch {
      this.toast.error(this.i18n.t('referral.invites_error'));
    }
  }

  async loadMoreInvites(): Promise<void> {
    if (this.loadingMoreInvites() || !this.hasMoreInvites()) {
      return;
    }
    try {
      await this.fetchInvitePage(this.invitees().length, true);
    } catch {
      this.toast.error(this.i18n.t('referral.invites_error'));
    }
  }

  private async loadData(): Promise<void> {
    this.loading.set(true);
    try {
      const [statsRes, txRes, invitesRes] = await Promise.allSettled([
        firstValueFrom(this.api.get<ReferralStats>('/api/v1/referrals/stats')),
        firstValueFrom(
          this.api.get<TransactionsResponse>('/api/v1/wallet/transactions', {
            type: 'referral',
            limit: 20,
            offset: 0,
          }),
        ),
        this.fetchInvitePage(0, false),
      ]);
      if (statsRes.status === 'fulfilled') {
        this.stats.set(statsRes.value);
      }
      if (txRes.status === 'fulfilled') {
        this.earnings.set(txRes.value.items ?? []);
      }
      if (invitesRes.status === 'rejected') {
        this.toast.error(this.i18n.t('referral.invites_error'));
      }
    } finally {
      this.loading.set(false);
    }
  }

  private async fetchInvitePage(offset: number, append: boolean): Promise<void> {
    if (append) {
      this.loadingMoreInvites.set(true);
    } else {
      this.loadingInvites.set(true);
    }
    try {
      const response = await firstValueFrom(
        this.api.get<ReferralInvitesResponse>('/api/v1/referrals/invites', {
          limit: 20,
          offset,
        }),
      );
      this.invitees.update((current) => append ? [...current, ...response.items] : response.items);
      this.inviteTotal.set(response.total);
      this.inviteListError.set(false);
    } catch (error) {
      this.inviteListError.set(true);
      throw error;
    } finally {
      this.loadingInvites.set(false);
      this.loadingMoreInvites.set(false);
    }
  }
}

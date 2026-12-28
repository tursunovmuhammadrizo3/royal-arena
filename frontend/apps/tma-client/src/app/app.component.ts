import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import {
  SplashScreenComponent,
  ThemeService,
  ToastContainerComponent,
  ToastService,
  TonPipe,
  TranslatePipe,
  TranslateService,
  UserAvatarComponent,
  WsService,
  formatNanoTon,
  parseSignedNanoTon,
} from '@shared';
import { environment } from '../environments/environment';
import { isSpectatorWsState } from './core/game-routes';
import { SessionService } from './core/session.service';
import { TelegramService } from './core/telegram.service';
import { FreeLimitSheetComponent } from './shared/free-limit-sheet.component';
import { OnboardingOverlayComponent } from './shared/onboarding-overlay.component';
import { TermsGateComponent } from './shared/terms-gate.component';

interface BalanceDeltaToast {
  seq: number;
  text: string;
  positive: boolean;
}

@Component({
  selector: 'app-root',
  standalone: true,
  imports: [
    CommonModule,
    FormsModule,
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    ToastContainerComponent,
    SplashScreenComponent,
    TermsGateComponent,
    OnboardingOverlayComponent,
    FreeLimitSheetComponent,
    UserAvatarComponent,
    TonPipe,
    TranslatePipe,
  ],
  template: `
    <app-toast-container />
    <app-splash-screen [visible]="showSplash()" />
    <app-free-limit-sheet />
    @if (session.needsOnboarding()) {
      <app-onboarding-overlay />
    }

    @if (session.authState() === 'dev_login' && showDevControls()) {
      <main class="shell-outer">
        <div class="shell-center state-center">
          <div class="card-elevated dev-card">
            <div class="dev-head">
              <span class="pill pill-violet">{{ 'auth.dev_badge' | t }}</span>
              <h1 class="dev-title">{{ 'brand.name' | t }}</h1>
              <p class="dev-subtitle">{{ 'auth.dev_subtitle' | t }}</p>
            </div>

            @if (session.authError()) {
              <div class="alert-danger">{{ session.authError() }}</div>
            }

            <div class="dev-presets">
              <button
                type="button"
                class="dev-account-btn"
                (click)="loginDemo(1001, 'dev_1001')"
              >
                <app-user-avatar [userId]="1001" name="dev_1001" [elo]="1480" [size]="42" />
                <span class="dev-account-info">
                  <span class="dev-account-name">Dev ID: 1001</span>
                  <span class="dev-account-meta">&#64;dev_1001</span>
                </span>
                <span class="pill pill-emerald">{{ 'auth.login' | t }}</span>
              </button>

              <button
                type="button"
                class="dev-account-btn"
                (click)="loginDemo(1002, 'dev_1002')"
              >
                <app-user-avatar [userId]="1002" name="dev_1002" [elo]="1320" [size]="42" />
                <span class="dev-account-info">
                  <span class="dev-account-name">Dev ID: 1002</span>
                  <span class="dev-account-meta">&#64;dev_1002</span>
                </span>
                <span class="pill pill-ton">{{ 'auth.login' | t }}</span>
              </button>
            </div>

            <div class="dev-divider"></div>

            <div class="dev-custom">
              <span class="dev-custom-label">{{ 'auth.other_id' | t }}</span>
              <div class="dev-custom-grid">
                <input
                  type="number"
                  min="1"
                  [(ngModel)]="customTelegramId"
                  placeholder="TG ID"
                  class="input num"
                />
                <input
                  type="text"
                  [(ngModel)]="customUsername"
                  placeholder="username"
                  class="input"
                />
              </div>
              <button type="button" class="btn btn-primary full-btn" (click)="loginCustom()">
                {{ 'auth.login' | t }}
              </button>
            </div>
          </div>
        </div>
      </main>
    } @else if (session.authState() === 'error' || (session.authState() === 'dev_login' && !showDevControls())) {
      <main class="shell-outer">
        <div class="shell-center state-center">
          <div class="card-elevated error-card">
            <h1 class="dev-title">{{ 'brand.name' | t }}</h1>
            <p class="error-copy">{{ session.authError() || ('auth.open_in_tg' | t) }}</p>
            <button type="button" class="btn btn-primary full-btn" (click)="retryAuth()">
              {{ 'common.retry' | t }}
            </button>
          </div>
        </div>
      </main>
    } @else if (session.needsTermsConsent()) {
      <app-terms-gate />
    } @else if (session.authState() === 'authenticated') {
      <div class="shell-outer">
        <div class="shell-frame" [class.shell-with-nav]="!isImmersiveRoute()">
          @if (!isImmersiveRoute()) {
            <header class="top-header">
              <a routerLink="/lobby" class="brand-cluster" (click)="onTabTap()">
                <span class="brand-name">{{ 'brand.name' | t }}</span>
                <img class="brand-wolf" src="/wolf-mark.png" alt="" aria-hidden="true" />
              </a>

              <div class="wallet-cluster">
                <div class="balance-wrap">
                  <a routerLink="/wallet" class="balance-pill" (click)="onTabTap()">
                    <span class="ton-mark" aria-hidden="true">
                      <svg viewBox="0 0 24 24" width="14" height="14" fill="none">
                        <path d="M12 20L4.8 8.2C4.2 7.2 4.9 6 6 6h12c1.1 0 1.8 1.2 1.2 2.2L12 20Z" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round" />
                        <path d="M12 6v14" stroke="currentColor" stroke-width="2" />
                      </svg>
                    </span>
                    <span class="balance-value num">{{ session.balanceText() | ton }}</span>
                    <span class="balance-unit">TON</span>
                  </a>

                  @if (balanceDelta(); as delta) {
                    <span
                      class="balance-delta num"
                      [class.balance-delta-pos]="delta.positive"
                      [class.balance-delta-neg]="!delta.positive"
                      [attr.data-seq]="delta.seq"
                    >
                      {{ delta.text }}
                    </span>
                  }
                </div>

                <a
                  routerLink="/wallet"
                  [queryParams]="{ tab: 'deposit' }"
                  class="deposit-btn"
                  [attr.aria-label]="'auth.deposit_aria' | t"
                  (click)="onTabTap()"
                >
                  <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round">
                    <path d="M12 5v14M5 12h14" />
                  </svg>
                </a>

                @if (showDevControls()) {
                  <button
                    type="button"
                    class="dev-exit-btn"
                    [title]="'auth.logout' | t"
                    [attr.aria-label]="'auth.logout' | t"
                    (click)="logout()"
                  >
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                      <path d="M16 17l5-5-5-5M21 12H9" />
                    </svg>
                  </button>
                }
              </div>
            </header>
          }

          @if (showReconnectBanner()) {
            <div class="reconnect-banner" role="status" aria-live="polite">
              <span class="reconnect-dot" aria-hidden="true"></span>
              <span>{{ 'common.reconnecting' | t }}</span>
            </div>
          }

          <main class="shell-main" [class.shell-main-immersive]="isImmersiveRoute()">
            <router-outlet />
          </main>

          @if (!isImmersiveRoute()) {
            <nav class="bottom-nav" [attr.aria-label]="'nav.aria' | t">
              <div class="bottom-nav-inner">
                <a
                  routerLink="/lobby"
                  class="nav-item"
                  [class.nav-item-active]="isLobbyNavActive()"
                  (click)="onTabTap()"
                >
                  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="3" y="3" width="7" height="7" rx="1.8" />
                    <rect x="14" y="3" width="7" height="7" rx="1.8" />
                    <rect x="3" y="14" width="7" height="7" rx="1.8" />
                    <rect x="14" y="14" width="7" height="7" rx="1.8" />
                  </svg>
                  <span>{{ 'nav.lobby' | t }}</span>
                </a>

                <a routerLink="/tournaments" routerLinkActive="nav-item-active" class="nav-item" (click)="onTabTap()">
                  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M8 21h8M12 17v4M7 4h10v4a5 5 0 0 1-10 0V4Z" />
                    <path d="M7 6H4v1a3 3 0 0 0 3 3M17 6h3v1a3 3 0 0 1-3 3" />
                  </svg>
                  <span>{{ 'nav.tournaments' | t }}</span>
                </a>

                <a routerLink="/referral" routerLinkActive="nav-item-active" class="nav-item" (click)="onTabTap()">
                  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="3" y="8" width="18" height="4" rx="1" />
                    <path d="M12 8v13M19 12v7a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-7" />
                    <path d="M7.5 8a2.5 2.5 0 0 1 0-5C10 3 12 8 12 8s2-5 4.5-5a2.5 2.5 0 0 1 0 5" />
                  </svg>
                  <span>{{ 'nav.referral' | t }}</span>
                </a>

                <a routerLink="/wallet" routerLinkActive="nav-item-active" class="nav-item" (click)="onTabTap()">
                  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="3" y="6" width="18" height="13" rx="2" />
                    <path d="M16 12.5h5M3 10h18" />
                  </svg>
                  <span>{{ 'nav.wallet' | t }}</span>
                </a>

                <a
                  routerLink="/profile"
                  class="nav-item"
                  [class.nav-item-active]="isProfileNavActive()"
                  (click)="onTabTap()"
                >
                  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <circle cx="12" cy="8" r="4" />
                    <path d="M4 20a8 8 0 0 1 16 0" />
                  </svg>
                  <span>{{ 'nav.profile' | t }}</span>
                </a>
              </div>
            </nav>
          }
        </div>
      </div>
    }
  `,
  styles: `
    .shell-outer {
      min-height: 100dvh;
      display: flex;
      justify-content: center;
    }

    .shell-frame {
      width: 100%;
      max-width: 460px;
      min-height: 100dvh;
      display: flex;
      flex-direction: column;
      position: relative;
    }

    .shell-with-nav {
      padding-bottom: calc(82px + env(safe-area-inset-bottom));
    }

    .shell-center {
      width: 100%;
      max-width: 460px;
      padding: 24px 16px;
    }

    .state-center {
      display: flex;
      align-items: center;
      justify-content: center;
      min-height: 100dvh;
    }

    .dev-card {
      width: 100%;
      padding: 24px 18px;
      display: flex;
      flex-direction: column;
      gap: 16px;
      background-image: var(--glow-hero);
    }

    .dev-head {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 8px;
      text-align: center;
    }

    .dev-title {
      margin: 0;
      font-size: 22px;
      font-weight: 800;
      letter-spacing: -0.025em;
    }

    .dev-subtitle {
      margin: 0;
      font-size: 12px;
      color: var(--text-secondary);
    }

    .dev-presets {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .dev-account-btn {
      width: 100%;
      min-height: 60px;
      padding: 10px 12px;
      border-radius: var(--radius-md);
      border: none;
      background-color: var(--bg-surface);
      box-shadow: var(--shadow-surface);
      display: flex;
      align-items: center;
      gap: 12px;
      text-align: left;
      cursor: pointer;
      transition: transform 110ms var(--ease-tactile), background-color 150ms var(--ease-tactile);
    }

    .dev-account-btn:hover {
      background-color: var(--bg-hover);
    }

    .dev-account-btn:active {
      transform: scale(0.985);
    }

    .dev-account-info {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .dev-account-name {
      font-size: 14px;
      font-weight: 800;
      color: var(--text-primary);
    }

    .dev-account-meta {
      font-size: 12px;
      color: var(--text-secondary);
    }

    .dev-divider {
      height: 1px;
      background-color: var(--border-subtle);
    }

    .dev-custom {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .dev-custom-label {
      font-size: 12px;
      font-weight: 700;
      color: var(--text-secondary);
    }

    .dev-custom-grid {
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: 8px;
    }

    .error-card {
      width: 100%;
      padding: 26px 20px;
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 14px;
    }

    .error-copy {
      margin: 0;
      font-size: 13px;
      color: #FCA5A5;
    }

    .full-btn {
      width: 100%;
    }

    .top-header {
      position: sticky;
      top: 0;
      z-index: 30;
      height: 60px;
      padding: 0 12px;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      background-color: var(--header-glass);
      backdrop-filter: blur(14px);
      -webkit-backdrop-filter: blur(14px);
      box-shadow: 0 6px 22px rgba(0, 0, 0, 0.28);
    }

    .brand-cluster {
      min-width: 0;
      display: flex;
      align-items: center;
      gap: 8px;
      text-decoration: none;
      color: inherit;
    }

    .brand-name {
      font-size: 17px;
      font-weight: 900;
      color: var(--text-primary);
      line-height: 1;
      letter-spacing: -0.04em;
      white-space: nowrap;
    }

    .brand-wolf {
      width: 34px;
      height: 34px;
      border-radius: 8px;
      object-fit: cover;
      flex-shrink: 0;
    }

    .wallet-cluster {
      display: flex;
      align-items: center;
      gap: 6px;
      flex-shrink: 0;
    }

    .balance-wrap {
      position: relative;
      display: inline-flex;
    }

    .balance-pill {
      height: 36px;
      padding: 0 11px;
      border-radius: var(--radius-pill);
      background-color: var(--bg-inset);
      box-shadow: inset 0 2px 6px rgba(0, 0, 0, 0.38), 0 1px 0 rgba(255, 255, 255, 0.06);
      display: inline-flex;
      align-items: center;
      gap: 5px;
      text-decoration: none;
      transition: background-color 140ms var(--ease-tactile);
    }

    .balance-pill:hover {
      background-color: var(--bg-elevated);
    }

    .balance-delta {
      position: absolute;
      right: 6px;
      bottom: -14px;
      padding: 2px 6px;
      border-radius: var(--radius-pill);
      font-size: 10px;
      font-weight: 800;
      line-height: 1.1;
      pointer-events: none;
      white-space: nowrap;
      animation: deltaFloat 1.9s var(--ease-tactile) forwards;
    }

    .balance-delta-pos {
      background-color: var(--accent-emerald-bg);
      color: var(--accent-emerald);
      box-shadow: 0 2px 10px rgba(0, 231, 1, 0.25);
    }

    .balance-delta-neg {
      background-color: var(--accent-danger-bg);
      color: #FCA5A5;
      box-shadow: 0 2px 10px rgba(240, 68, 56, 0.25);
    }

    .ton-mark {
      color: #38BDF8;
      display: inline-flex;
      align-items: center;
    }

    .balance-value {
      font-size: 13px;
      font-weight: 800;
      color: var(--text-primary);
      line-height: 1;
    }

    .balance-unit {
      font-size: 10px;
      font-weight: 700;
      color: var(--text-muted);
    }

    .deposit-btn {
      width: 36px;
      height: 36px;
      border-radius: 12px;
      background: linear-gradient(180deg, var(--accent-ton-hover) 0%, var(--accent-ton) 100%);
      color: #FFFFFF;
      box-shadow: 0 3px 0 var(--accent-ton-lip), 0 6px 14px rgba(20, 117, 225, 0.35), inset 0 1px 0 rgba(255, 255, 255, 0.28);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      text-decoration: none;
      transition: transform 90ms var(--ease-tactile), box-shadow 90ms var(--ease-tactile);
    }

    .deposit-btn:active {
      transform: translateY(2px);
      box-shadow: 0 1px 0 var(--accent-ton-lip), 0 2px 6px rgba(20, 117, 225, 0.3);
    }

    .dev-exit-btn {
      width: 34px;
      height: 34px;
      border-radius: 10px;
      border: none;
      background-color: var(--bg-surface);
      color: var(--text-secondary);
      box-shadow: 0 2px 0 rgba(0, 0, 0, 0.3);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      cursor: pointer;
      flex-shrink: 0;
    }

    .dev-exit-btn:hover {
      background-color: var(--bg-hover);
      color: var(--text-primary);
    }

    .reconnect-banner {
      display: flex;
      align-items: center;
      justify-content: center;
      gap: 8px;
      padding: 7px 12px;
      background-color: var(--accent-gold-bg);
      color: var(--accent-gold);
      font-size: 12px;
      font-weight: 700;
    }

    .reconnect-dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      background-color: var(--accent-gold);
      animation: pulseLive 1.2s ease-in-out infinite;
    }

    .shell-main {
      flex: 1;
      padding: 12px 12px 20px;
    }

    .shell-main-immersive {
      padding: 0 10px 16px;
    }

    .bottom-nav {
      position: fixed;
      bottom: max(10px, env(safe-area-inset-bottom));
      left: 50%;
      transform: translateX(-50%);
      width: calc(100% - 20px);
      max-width: 440px;
      z-index: 30;
      border-radius: 22px;
      background-color: var(--nav-glass);
      backdrop-filter: blur(18px);
      -webkit-backdrop-filter: blur(18px);
      box-shadow: 0 12px 32px rgba(0, 0, 0, 0.56), inset 0 1px 0 rgba(255, 255, 255, 0.1);
    }

    .bottom-nav-inner {
      height: 62px;
      display: grid;
      grid-template-columns: repeat(5, minmax(0, 1fr));
      padding: 5px;
      gap: 3px;
    }

    .nav-item {
      position: relative;
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      gap: 3px;
      border-radius: 16px;
      color: var(--text-muted);
      font-size: 10px;
      font-weight: 700;
      text-decoration: none;
      transition: color 150ms var(--ease-tactile), background-color 150ms var(--ease-tactile);
    }

    .nav-item:hover {
      color: var(--text-secondary);
    }

    .nav-item-active {
      color: var(--accent-primary);
      background: linear-gradient(180deg, rgba(255, 255, 255, 0.08) 0%, rgba(255, 255, 255, 0.02) 100%);
    }

    .nav-item-active::before {
      content: '';
      position: absolute;
      top: 0;
      width: 22px;
      height: 3px;
      border-radius: 0 0 4px 4px;
      background-color: var(--accent-primary);
    }

    @keyframes deltaFloat {
      0% {
        opacity: 0;
        transform: translateY(4px) scale(0.92);
      }
      16% {
        opacity: 1;
        transform: translateY(0) scale(1);
      }
      76% {
        opacity: 1;
        transform: translateY(-6px) scale(1);
      }
      100% {
        opacity: 0;
        transform: translateY(-16px) scale(0.94);
      }
    }
  `,
})
export class AppComponent implements OnInit, OnDestroy {
  private readonly router = inject(Router);
  private readonly telegram = inject(TelegramService);
  private readonly themeService = inject(ThemeService);
  private readonly i18n = inject(TranslateService);
  private readonly toast = inject(ToastService);
  readonly session = inject(SessionService);
  readonly ws = inject(WsService);

  private splashTimer: ReturnType<typeof setTimeout> | null = null;
  private deltaTimer: ReturnType<typeof setTimeout> | null = null;
  private previousBalanceUserId: number | null = null;
  private previousBalanceNano: bigint | null = null;
  private deltaSeq = 0;

  readonly currentUrl = signal<string>(this.router.url);
  readonly isImmersiveRoute = computed(() => this.matchesImmersive(this.currentUrl()));
  readonly isLobbyNavActive = computed(() => {
    const clean = this.cleanPath(this.currentUrl());
    return clean === '/' || clean.startsWith('/lobby') || clean.startsWith('/games/');
  });
  readonly isProfileNavActive = computed(() => {
    const clean = this.cleanPath(this.currentUrl());
    return clean.startsWith('/profile');
  });

  readonly splashDone = signal<boolean>(false);
  readonly showSplash = computed(() => !this.splashDone() || this.session.authState() === 'loading');
  readonly showDevControls = computed(() => environment.isDev && !this.telegram.isInsideTelegram);
  readonly showReconnectBanner = computed(
    () => this.session.authState() === 'authenticated' && !this.ws.connected(),
  );
  readonly balanceDelta = signal<BalanceDeltaToast | null>(null);

  customTelegramId = 1003;
  customUsername = 'dev_1003';

  constructor() {
    void this.themeService.theme();
    this.router.events
      .pipe(filter((event) => event instanceof NavigationEnd))
      .subscribe((event) => {
        this.currentUrl.set(event.urlAfterRedirects);
      });

    effect(() => {
      const stateMsg = this.ws.lastState();
      if (!stateMsg || this.session.authState() !== 'authenticated' || this.session.needsTermsConsent()) {
        return;
      }
      if (isSpectatorWsState(stateMsg.state)) {
        return;
      }
      if (this.ws.lastFinished()?.match_id === stateMsg.match_id) {
        return;
      }
      const target = `/match/${stateMsg.match_id}`;
      if (!this.router.url.startsWith(target)) {
        void this.router.navigate(['/match', stateMsg.match_id]);
      }
    });

    effect(() => {
      const auth = this.session.authState();
      const userId = this.session.user()?.id ?? null;
      const balanceNano = parseSignedNanoTon(this.session.balanceText());
      if (auth !== 'authenticated' || userId === null || balanceNano === null) {
        this.previousBalanceUserId = null;
        this.previousBalanceNano = null;
        return;
      }
      if (this.previousBalanceUserId !== userId || this.previousBalanceNano === null) {
        this.previousBalanceUserId = userId;
        this.previousBalanceNano = balanceNano;
        return;
      }
      const diff = balanceNano - this.previousBalanceNano;
      this.previousBalanceNano = balanceNano;
      if (diff !== 0n) {
        this.showBalanceDelta(diff);
      }
    });

    effect(() => {
      const accepted = this.ws.lastRematchAccepted();
      if (!accepted || !accepted.new_match_id || this.session.authState() !== 'authenticated') {
        return;
      }
      const target = `/match/${accepted.new_match_id}`;
      this.ws.clearRematchSignals();
      this.ws.clearMatchSignals();
      this.telegram.haptic('success');
      if (!this.router.url.startsWith(target)) {
        void this.router.navigate(['/match', accepted.new_match_id]);
      }
    });

    effect(() => {
      const offer = this.ws.lastRematchOffer();
      if (!offer || this.session.authState() !== 'authenticated') {
        return;
      }
      if (offer.from_user_id === this.session.user()?.id) {
        return;
      }
      const matchRoute = `/match/${offer.match_id}`;
      if (this.router.url.startsWith(matchRoute)) {
        return;
      }
      const name = offer.from_username ? `@${offer.from_username.replace(/^@+/, '')}` : 'Соперник';
      this.toast.info(`${name} предлагает реванш!`);
      this.ws.lastRematchOffer.set(null);
    });
  }

  ngOnInit(): void {
    this.splashTimer = setTimeout(() => {
      this.splashDone.set(true);
    }, 950);
    void this.session.init();
  }

  ngOnDestroy(): void {
    if (this.splashTimer !== null) {
      clearTimeout(this.splashTimer);
      this.splashTimer = null;
    }
    if (this.deltaTimer !== null) {
      clearTimeout(this.deltaTimer);
      this.deltaTimer = null;
    }
  }

  onTabTap(): void {
    this.telegram.haptic('light');
  }

  retryAuth(): void {
    this.session.authState.set('loading');
    void this.session.init();
  }

  loginDemo(telegramId: number, username: string): void {
    this.telegram.haptic('light');
    void this.session.devLogin(telegramId, username).then(() => {
      if (this.session.authState() === 'authenticated' && this.router.url === '/') {
        void this.router.navigate(['/lobby']);
      }
    });
  }

  loginCustom(): void {
    const id = Number(this.customTelegramId);
    if (!Number.isInteger(id) || id <= 0) {
      this.session.authError.set(this.i18n.t('auth.invalid_tg_id'));
      return;
    }
    this.loginDemo(id, this.customUsername);
  }

  logout(): void {
    this.telegram.haptic('light');
    this.session.logout();
    void this.router.navigate(['/lobby']);
  }

  private showBalanceDelta(diffNano: bigint): void {
    const formatted = formatNanoTon(diffNano < 0n ? -diffNano : diffNano, 2);
    if (formatted === '0.00') {
      return;
    }
    const positive = diffNano > 0n;
    this.deltaSeq += 1;
    this.balanceDelta.set({
      seq: this.deltaSeq,
      text: `${positive ? '+' : '-'}${formatted}`,
      positive,
    });
    if (this.deltaTimer !== null) {
      clearTimeout(this.deltaTimer);
    }
    this.deltaTimer = setTimeout(() => {
      this.balanceDelta.set(null);
      this.deltaTimer = null;
    }, 1950);
  }

  private cleanPath(url: string): string {
    return url.split('?')[0].split('#')[0];
  }

  private matchesImmersive(url: string): boolean {
    const clean = this.cleanPath(url);
    return clean.startsWith('/poker/') || clean.startsWith('/match/') || clean.startsWith('/practice/');
  }
}

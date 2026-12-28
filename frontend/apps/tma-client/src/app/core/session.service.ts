import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ActiveMatchSummary,
  ApiService,
  AppLang,
  AppTheme,
  GameCode,
  ItemsResponse,
  MatchInfo,
  PlayerProfile,
  TelegramAuthResponse,
  ThemeService,
  ToastService,
  TranslateService,
  WalletSummary,
  WsService,
} from '@shared';
import { environment } from '../../environments/environment';
import { extractErrorMessage } from './errors';
import { parseNanoTon } from './money';
import { TelegramService } from './telegram.service';

export type AuthState = 'loading' | 'authenticated' | 'dev_login' | 'error';

export const GAME_LABELS: Record<GameCode, string> = {
  poker: 'Poker',
  bura: 'Bura',
  checkers: 'Shashka',
  chess: 'Shaxmat',
};

export const GAME_LOCATIVE: Record<string, string> = {
  poker: 'Pokerda',
  bura: 'Burada',
  checkers: 'Shashkada',
  chess: 'Shaxmatda',
};

export const GAME_OPTIONS: { code: GameCode; label: string }[] = [
  { code: 'poker', label: 'Poker' },
  { code: 'bura', label: 'Bura' },
  { code: 'checkers', label: 'Shashka' },
  { code: 'chess', label: 'Shaxmat' },
];

export const DUEL_GAME_CODES: GameCode[] = ['bura', 'checkers', 'chess'];

export const GAME_COMMISSIONS_BPS: Record<GameCode, bigint> = {
  poker: 500n,
  bura: 600n,
  checkers: 600n,
  chess: 600n,
};

@Injectable({ providedIn: 'root' })
export class SessionService {
  private readonly api = inject(ApiService);
  private readonly ws = inject(WsService);
  private readonly telegram = inject(TelegramService);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly themeService = inject(ThemeService);
  private readonly i18n = inject(TranslateService);

  private handledJoinCode: string | null = null;
  private pendingStartParam: string | undefined;

  readonly authState = signal<AuthState>('loading');
  readonly authError = signal<string>('');
  readonly user = signal<PlayerProfile | null>(null);
  readonly wallet = signal<WalletSummary | null>(null);
  readonly activeMatch = signal<MatchInfo | null>(null);
  readonly activeMatches = signal<ActiveMatchSummary[]>([]);
  readonly activePokerTable = signal<{ id: number; name: string } | null>(null);
  readonly onboardingDismissed = signal<boolean>(this.readOnboardedFlag());
  readonly onboardingSubmitting = signal<boolean>(false);
  readonly freeLimitSheetOpen = signal<boolean>(false);

  readonly needsTermsConsent = computed(() => {
    const profile = this.user();
    if (this.authState() !== 'authenticated' || !profile) {
      return false;
    }
    return !profile.accepted_terms_at;
  });

  readonly needsOnboarding = computed(() => {
    const profile = this.user();
    if (this.authState() !== 'authenticated' || this.needsTermsConsent() || !profile) {
      return false;
    }
    return !profile.onboarding_completed && !this.onboardingDismissed();
  });

  readonly freeGamesUsedToday = computed(() => Math.max(0, this.user()?.free_games_used_today ?? 0));

  readonly freeGamesRemaining = computed(() => {
    const profile = this.user();
    if (!profile) {
      return 3;
    }
    return Math.max(0, profile.free_games_remaining ?? 0);
  });

  readonly freeDailyGamesLimit = computed(() => {
    const profile = this.user();
    if (!profile || (profile.free_games_used_today === undefined && profile.free_games_remaining === undefined)) {
      return 3;
    }
    return Math.max(0, (profile.free_games_used_today ?? 0) + (profile.free_games_remaining ?? 0));
  });

  readonly freerollTickets = computed(() => Math.max(0, this.user()?.freeroll_tickets ?? 0));

  readonly botReferralLink = computed(() => {
    const serverLink = this.user()?.referral_link?.trim();
    if (serverLink) {
      return serverLink;
    }
    const code = this.user()?.public_code?.trim();
    return code
      ? `https://t.me/${environment.botUsername}?startapp=ref_${code}`
      : `https://t.me/${environment.botUsername}`;
  });

  readonly balanceText = computed(() => this.wallet()?.balance ?? this.user()?.balance ?? '0.000000000');
  readonly isWagerPending = computed(() => {
    const rem = this.wallet()?.wager_remaining ?? this.user()?.wager_remaining ?? '0';
    const nano = parseNanoTon(rem);
    return nano !== null && nano > 0n;
  });

  readonly displayName = computed(() => {
    const u = this.user();
    if (!u) {
      return this.i18n.t('common.player');
    }
    return u.display_name?.trim() || u.username?.trim() || `ID ${u.id}`;
  });

  readonly handleLabel = computed(() => {
    const u = this.user();
    if (!u) {
      return '';
    }
    return u.username ? `@${u.username.replace(/^@+/, '')}` : `ID ${u.id}`;
  });

  readonly eloRating = computed(() => this.user()?.elo_rating ?? 1200);

  readonly initials = computed(() => {
    const source = this.displayName().replace(/^@+/, '').trim();
    if (!source) {
      return 'P';
    }
    const parts = source.split(/[\s_.-]+/).filter(Boolean);
    if (parts.length >= 2) {
      return (parts[0][0] + parts[1][0]).toUpperCase();
    }
    return source.slice(0, 2).toUpperCase();
  });

  readonly avatarUrl = computed(() => this.telegram.user?.photo_url ?? '');

  constructor() {
    effect(() => {
      const pokerMsg = this.ws.lastPokerState();
      if (!pokerMsg) {
        return;
      }
      if (pokerMsg.state.hero_seat_index >= 0) {
        this.activePokerTable.set({
          id: pokerMsg.table_id,
          name: pokerMsg.state.name,
        });
      } else if (this.activePokerTable()?.id === pokerMsg.table_id) {
        this.activePokerTable.set(null);
      }
    });
  }

  async init(): Promise<void> {
    this.telegram.init();

    const initData = this.telegram.initData;
    if (!initData) {
      if (environment.isDev) {
        const savedToken = this.api.getToken();
        if (savedToken && (await this.tryResumeDevSession(savedToken))) {
          return;
        }
        this.authError.set('');
        this.authState.set('dev_login');
        return;
      }
      this.authError.set(this.i18n.t('auth.open_in_tg'));
      this.authState.set('error');
      return;
    }

    try {
      const startParam = this.telegram.startParam;
      const response = await firstValueFrom(
        this.api.post<TelegramAuthResponse>('/api/v1/auth/telegram', {
          init_data: initData,
          ...(startParam ? { start_param: startParam } : {}),
        }),
      );
      await this.completeLogin(response);
    } catch {
      this.api.clearToken();
      this.authError.set(this.i18n.t('auth.tg_error'));
      this.authState.set('error');
    }
  }

  async devLogin(telegramId: number, username: string): Promise<void> {
    if (!environment.isDev) {
      return;
    }
    this.authError.set('');
    this.authState.set('loading');
    try {
      const response = await firstValueFrom(
        this.api.post<TelegramAuthResponse>('/api/v1/dev/login', {
          telegram_id: telegramId,
          username: username.trim(),
        }),
      );
      await this.completeLogin(response);
    } catch (err) {
      this.api.clearToken();
      this.authError.set(extractErrorMessage(err, this.i18n.t('auth.dev_error')));
      this.authState.set('dev_login');
    }
  }

  logout(): void {
    this.ws.disconnect();
    this.ws.clearMatchSignals();
    this.ws.clearPokerSignals();
    this.ws.clearRematchSignals();
    this.api.clearToken();
    this.handledJoinCode = null;
    this.pendingStartParam = undefined;
    this.user.set(null);
    this.wallet.set(null);
    this.activeMatch.set(null);
    this.activeMatches.set([]);
    this.activePokerTable.set(null);
    this.freeLimitSheetOpen.set(false);
    this.onboardingDismissed.set(this.readOnboardedFlag());
    this.authError.set('');
    this.authState.set(environment.isDev ? 'dev_login' : 'error');
  }

  async completeOnboarding(): Promise<void> {
    if (this.onboardingSubmitting()) {
      return;
    }
    this.onboardingSubmitting.set(true);
    this.telegram.haptic('light');
    try {
      const updated = await firstValueFrom(
        this.api.post<PlayerProfile>('/api/v1/profile/onboarding-complete', {}),
      );
      this.user.set(updated);
    } catch {
      const current = this.user();
      if (current) {
        this.user.set({ ...current, onboarding_completed: true });
      }
    } finally {
      this.writeOnboardedFlag();
      this.onboardingDismissed.set(true);
      this.onboardingSubmitting.set(false);
      await this.router.navigate(['/lobby']);
    }
  }

  openFreeLimitSheet(): void {
    this.telegram.haptic('error');
    this.freeLimitSheetOpen.set(true);
  }

  closeFreeLimitSheet(): void {
    this.freeLimitSheetOpen.set(false);
  }

  async refreshProfile(): Promise<void> {
    try {
      const profile = await firstValueFrom(this.api.get<PlayerProfile>('/api/v1/profile'));
      this.user.set(profile);
    } catch {
      return;
    }
  }

  async acceptTerms(version = '1.0'): Promise<boolean> {
    try {
      const updated = await firstValueFrom(
        this.api.post<PlayerProfile>('/api/v1/auth/accept-terms', { version }),
      );
      this.user.set(updated);
      this.syncPreferencesFromUser(updated);
      this.telegram.haptic('success');
      if (this.pendingStartParam !== undefined) {
        const param = this.pendingStartParam;
        this.pendingStartParam = undefined;
        await this.handleDeepLink(param);
      }
      return true;
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('terms_gate.error')));
      return false;
    }
  }

  setLanguage(lang: AppLang): void {
    this.telegram.haptic('light');
    this.i18n.setLang(lang, () => {
      if (this.authState() === 'authenticated') {
        void this.savePreferences({ lang });
      }
    });
  }

  setTheme(theme: AppTheme): void {
    this.telegram.haptic('light');
    this.themeService.setTheme(theme, () => {
      if (this.authState() === 'authenticated') {
        void this.savePreferences({ theme });
      }
    });
  }

  async refreshWallet(): Promise<void> {
    try {
      const summary = await firstValueFrom(this.api.get<WalletSummary>('/api/v1/wallet'));
      this.wallet.set(summary);
      const current = this.user();
      if (current) {
        this.user.set({
          ...current,
          balance: summary.balance,
          locked_balance: summary.locked_balance,
          wager_remaining: summary.wager_remaining,
        });
      }
    } catch {
      return;
    }
  }

  async refreshActiveMatches(): Promise<ActiveMatchSummary[]> {
    try {
      const response = await firstValueFrom(
        this.api.get<ItemsResponse<ActiveMatchSummary>>('/api/v1/matches/active'),
      );
      const items = response.items ?? [];
      this.activeMatches.set(items);
      return items;
    } catch {
      return this.activeMatches();
    }
  }

  async joinByInviteCode(rawCode: string): Promise<boolean> {
    const code = rawCode.trim().toUpperCase();
    if (!code) {
      this.toast.error(this.i18n.t('lobby.enter_code'));
      return false;
    }
    try {
      const match = await firstValueFrom(
        this.api.post<MatchInfo>(`/api/v1/matches/join-code/${encodeURIComponent(code)}`),
      );
      this.activeMatch.set(match);
      this.telegram.haptic('success');
      await Promise.all([this.refreshWallet(), this.refreshActiveMatches()]);
      await this.router.navigate(['/match', match.id]);
      return true;
    } catch (err) {
      this.telegram.haptic('error');
      this.toast.error(extractErrorMessage(err, this.i18n.t('lobby.join_error')));
      return false;
    }
  }

  private async savePreferences(payload: { lang?: AppLang; theme?: AppTheme }): Promise<void> {
    try {
      const updated = await firstValueFrom(
        this.api.patch<PlayerProfile>('/api/v1/profile/preferences', payload),
      );
      this.user.set(updated);
    } catch {
      this.toast.error(this.i18n.t('lang.save_failed'));
    }
  }

  private syncPreferencesFromUser(profile: PlayerProfile): void {
    this.i18n.syncFromProfile(profile.preferred_lang);
    this.themeService.syncFromProfile(profile.preferred_theme);
  }

  private async completeLogin(response: TelegramAuthResponse): Promise<void> {
    this.api.setToken(response.token);
    this.user.set(response.user);
    this.onboardingDismissed.set(Boolean(response.user.onboarding_completed) || this.readOnboardedFlag());
    this.syncPreferencesFromUser(response.user);
    this.ws.connect(response.token);
    await Promise.all([this.refreshWallet(), this.refreshActiveMatches()]);
    this.authState.set('authenticated');
    if (response.user.accepted_terms_at) {
      await this.handleDeepLink(response.start_param);
    } else {
      this.pendingStartParam = response.start_param ?? '';
    }
  }

  private async tryResumeDevSession(token: string): Promise<boolean> {
    try {
      const profile = await firstValueFrom(this.api.get<PlayerProfile>('/api/v1/auth/me'));
      this.user.set(profile);
      this.onboardingDismissed.set(Boolean(profile.onboarding_completed) || this.readOnboardedFlag());
      this.syncPreferencesFromUser(profile);
      this.ws.connect(token);
      await Promise.all([this.refreshWallet(), this.refreshActiveMatches()]);
      this.authState.set('authenticated');
      if (profile.accepted_terms_at) {
        await this.handleDeepLink(this.telegram.startParam);
      } else {
        this.pendingStartParam = this.telegram.startParam;
      }
      return true;
    } catch {
      this.api.clearToken();
      return false;
    }
  }

  private readOnboardedFlag(): boolean {
    if (typeof window === 'undefined') {
      return false;
    }
    try {
      return window.localStorage.getItem('dc_onboarded') === '1';
    } catch {
      return false;
    }
  }

  private writeOnboardedFlag(): void {
    if (typeof window === 'undefined') {
      return;
    }
    try {
      window.localStorage.setItem('dc_onboarded', '1');
    } catch {
      return;
    }
  }

  private async handleDeepLink(rawStartParam?: string): Promise<void> {
    const raw = rawStartParam || this.telegram.startParam;
    const code = this.telegram.parseJoinCode(raw);
    if (code && this.handledJoinCode !== code) {
      this.handledJoinCode = code;
      await this.joinByInviteCode(code);
      return;
    }
    const invite = this.telegram.parseGameInvite(raw);
    if (invite && this.handledJoinCode !== raw) {
      this.handledJoinCode = raw;
      await this.router.navigate(['/games', invite.game], {
        queryParams: invite.stake ? { stake: invite.stake } : undefined,
      });
    }
  }
}

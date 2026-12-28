import { CommonModule } from '@angular/common';
import { Component, OnDestroy, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  AppLang,
  AppTheme,
  BottomSheetComponent,
  CashbackHistory,
  MatchHistoryItem,
  MatchHistoryResponse,
  ThemeService,
  ToastService,
  TranslatePipe,
  TranslateService,
  UserAvatarComponent,
} from '@shared';
import { environment } from '../../../environments/environment';
import { SessionService } from '../../core/session.service';
import { copyTextToClipboard } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';
import { LegalContentComponent, LegalDocKind } from '../../shared/legal-content.component';

const DONUT_RADIUS = 30;
const DONUT_CIRCUMFERENCE = 2 * Math.PI * DONUT_RADIUS;
const STATS_FETCH_LIMIT = 100;

type SheetKind = 'lang' | 'theme' | 'faq' | 'legal' | null;

const FAQ_KEYS = [
  { id: 'q1', q: 'faq.q1', a: 'faq.a1' },
  { id: 'q2', q: 'faq.q2', a: 'faq.a2' },
  { id: 'q3', q: 'faq.q3', a: 'faq.a3' },
  { id: 'q4', q: 'faq.q4', a: 'faq.a4' },
  { id: 'q5', q: 'faq.q5', a: 'faq.a5' },
  { id: 'q6', q: 'faq.q6', a: 'faq.a6' },
  { id: 'q7', q: 'faq.q7', a: 'faq.a7' },
  { id: 'q8', q: 'faq.q8', a: 'faq.a8' },
  { id: 'q9', q: 'faq.q9', a: 'faq.a9' },
] as const;

@Component({
  selector: 'app-profile',
  standalone: true,
  imports: [
    CommonModule,
    FormsModule,
    RouterLink,
    BottomSheetComponent,
    LegalContentComponent,
    UserAvatarComponent,
    TranslatePipe,
  ],
  templateUrl: './profile.component.html',
  styleUrl: './profile.component.scss',
})
export class ProfileComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  readonly session = inject(SessionService);
  readonly themeService = inject(ThemeService);
  readonly i18n = inject(TranslateService);

  private copyResetHandle: ReturnType<typeof setTimeout> | null = null;

  readonly donutCircumference = DONUT_CIRCUMFERENCE;
  readonly showDevLogout = computed(() => environment.isDev && !this.telegram.isInsideTelegram);

  readonly historyItems = signal<MatchHistoryItem[]>([]);
  readonly hasMoreStats = signal<boolean>(false);
  readonly cashbackPct = signal<string>('1');
  readonly copiedUid = signal<boolean>(false);

  readonly activeSheet = signal<SheetKind>(null);
  readonly legalTab = signal<LegalDocKind>('terms');
  readonly faqQuery = signal<string>('');
  readonly expandedFaqId = signal<string | null>('q1');

  readonly uidString = computed(() => this.session.user()?.public_code ?? '');

  readonly winsCount = computed(() => this.historyItems().filter((i) => i.outcome === 'win').length);
  readonly lossesCount = computed(() => this.historyItems().filter((i) => i.outcome === 'loss').length);
  readonly drawsCount = computed(() => this.historyItems().filter((i) => i.outcome === 'draw').length);

  readonly totalMatchesLabel = computed(() => {
    const count = this.historyItems().length;
    return this.hasMoreStats() ? `${count}+` : `${count}`;
  });

  readonly winRatePercent = computed(() => {
    const total = this.historyItems().length;
    if (total === 0) {
      return 0;
    }
    return Math.round((this.winsCount() / total) * 100);
  });

  readonly donutOffset = computed(() => DONUT_CIRCUMFERENCE * (1 - this.winRatePercent() / 100));

  readonly currentLangLabel = computed(() => {
    const lang = this.i18n.lang();
    return this.i18n.options.find((opt) => opt.id === lang)?.label ?? 'O‘zbekcha';
  });

  readonly activeThemeOption = computed(() => {
    const active = this.themeService.theme();
    return this.themeService.options.find((opt) => opt.id === active) ?? this.themeService.options[0];
  });

  readonly filteredFaq = computed(() => {
    this.i18n.lang();
    const query = this.faqQuery().trim().toLowerCase();
    const mapped = FAQ_KEYS.map((item) => ({
      id: item.id,
      q: this.i18n.t(item.q),
      a: this.i18n.t(item.a),
    }));
    if (!query) {
      return mapped;
    }
    return mapped.filter(
      (item) => item.q.toLowerCase().includes(query) || item.a.toLowerCase().includes(query),
    );
  });

  ngOnInit(): void {
    void this.session.refreshProfile();
    void this.loadStats();
  }

  ngOnDestroy(): void {
    if (this.copyResetHandle !== null) {
      clearTimeout(this.copyResetHandle);
      this.copyResetHandle = null;
    }
  }

  openSheet(kind: Exclude<SheetKind, null>): void {
    this.telegram.haptic('light');
    if (kind === 'faq') {
      this.faqQuery.set('');
    }
    this.activeSheet.set(kind);
  }

  closeSheet(): void {
    this.activeSheet.set(null);
  }

  selectLang(lang: AppLang): void {
    this.session.setLanguage(lang);
    this.toast.success(this.i18n.t('lang.saved'));
    this.closeSheet();
  }

  selectTheme(theme: AppTheme): void {
    this.session.setTheme(theme);
    this.toast.success(this.i18n.t('lang.saved'));
  }

  toggleFaq(id: string): void {
    this.telegram.haptic('light');
    this.expandedFaqId.update((current) => (current === id ? null : id));
  }

  logout(): void {
    this.telegram.haptic('light');
    this.session.logout();
  }

  async copyUid(): Promise<void> {
    const ok = await copyTextToClipboard(this.uidString());
    if (!ok) {
      this.telegram.haptic('error');
      this.toast.error(this.i18n.t('common.copy_failed'));
      return;
    }
    this.telegram.haptic('success');
    this.copiedUid.set(true);
    this.toast.success(this.i18n.t('profile.uid_copied'));
    if (this.copyResetHandle !== null) {
      clearTimeout(this.copyResetHandle);
    }
    this.copyResetHandle = setTimeout(() => {
      this.copiedUid.set(false);
    }, 1800);
  }

  private async loadStats(): Promise<void> {
    const [histRes, cbRes] = await Promise.allSettled([
      firstValueFrom(
        this.api.get<MatchHistoryResponse>('/api/v1/matches/history', {
          limit: STATS_FETCH_LIMIT,
          offset: 0,
        }),
      ),
      firstValueFrom(this.api.get<CashbackHistory>('/api/v1/cashback/history', { limit: 1, offset: 0 })),
    ]);

    if (histRes.status === 'fulfilled') {
      const items = histRes.value.items ?? [];
      this.historyItems.set(items);
      this.hasMoreStats.set(items.length === STATS_FETCH_LIMIT);
    }
    if (cbRes.status === 'fulfilled') {
      const raw = (cbRes.value.cashback_pct ?? '1').trim();
      this.cashbackPct.set(raw.includes('.') ? raw.replace(/\.?0+$/, '') : raw);
    }
  }
}

import { CommonModule } from '@angular/common';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  DailyQuest,
  DailyQuestsResponse,
  LeaderboardEntry,
  LeaderboardResponse,
  SkeletonComponent,
  ToastService,
  TonPipe,
  TranslatePipe,
  TranslateService,
  UserAvatarComponent,
} from '@shared';
import { extractErrorMessage } from '../../core/errors';
import { addTon, formatTon, parseSignedNanoTon } from '../../core/money';
import { SessionService } from '../../core/session.service';
import { cleanHandle } from '../../core/social.utils';
import { TelegramService } from '../../core/telegram.service';

type ActiveTab = 'rating' | 'quests';

interface PodiumSlot {
  rank: 1 | 2 | 3;
  entry: LeaderboardEntry | null;
}

@Component({
  selector: 'app-leaderboard',
  standalone: true,
  imports: [CommonModule, UserAvatarComponent, SkeletonComponent, TonPipe, TranslatePipe],
  templateUrl: './leaderboard.component.html',
  styleUrl: './leaderboard.component.scss',
})
export class LeaderboardComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly session = inject(SessionService);
  private readonly telegram = inject(TelegramService);
  private readonly toast = inject(ToastService);
  private readonly i18n = inject(TranslateService);

  readonly activeTab = signal<ActiveTab>('rating');
  readonly entries = signal<LeaderboardEntry[]>([]);
  readonly myRank = signal<LeaderboardEntry | null>(null);
  readonly periodStart = signal<string>('');
  readonly quests = signal<DailyQuest[]>([]);
  readonly questDate = signal<string>('');
  readonly loadingLeaderboard = signal<boolean>(true);
  readonly loadingQuests = signal<boolean>(true);
  readonly claimingId = signal<number | null>(null);
  readonly error = signal<string>('');

  readonly myUserId = computed(() => this.session.user()?.id ?? 0);

  readonly podiumSlots = computed<PodiumSlot[]>(() => {
    const list = this.entries();
    const byRank = (rank: 1 | 2 | 3) => list.find((item) => item.rank === rank) ?? null;
    return [
      { rank: 2, entry: byRank(2) },
      { rank: 1, entry: byRank(1) },
      { rank: 3, entry: byRank(3) },
    ];
  });

  readonly restEntries = computed(() => this.entries().filter((item) => item.rank > 3));

  readonly claimableCount = computed(
    () => this.quests().filter((quest) => quest.completed && !quest.claimed).length,
  );

  readonly totalQuestReward = computed(() => {
    let total = '0';
    for (const quest of this.quests()) {
      total = addTon(total, quest.reward_ton);
    }
    return total;
  });

  ngOnInit(): void {
    void Promise.all([this.loadLeaderboard(), this.loadQuests()]);
  }

  setTab(tab: ActiveTab): void {
    this.telegram.haptic('light');
    this.activeTab.set(tab);
    this.error.set('');
    if (tab === 'rating') {
      void this.loadLeaderboard(true);
    } else {
      void this.loadQuests(true);
    }
  }

  refreshActiveTab(): void {
    if (this.activeTab() === 'rating') {
      void this.loadLeaderboard(false);
      return;
    }
    void this.loadQuests(false);
  }

  displayName(entry: LeaderboardEntry): string {
    const display = entry.display_name?.trim();
    if (display) {
      return display;
    }
    const handle = cleanHandle(entry.username);
    if (handle) {
      return `@${handle}`;
    }
    return `ID ${entry.user_id}`;
  }

  profitClass(value: string | undefined | null): string {
    const nano = parseSignedNanoTon(value);
    if (nano === null || nano === 0n) {
      return 'profit-zero';
    }
    return nano > 0n ? 'profit-positive' : 'profit-negative';
  }

  questTone(code: string): 'win' | 'poker' | 'play' {
    if (code.includes('win')) {
      return 'win';
    }
    if (code.includes('poker')) {
      return 'poker';
    }
    return 'play';
  }

  questPercent(quest: DailyQuest): number {
    if (quest.target <= 0) {
      return 0;
    }
    return Math.min(100, Math.round((quest.progress / quest.target) * 100));
  }

  remainingCount(quest: DailyQuest): number {
    return Math.max(0, quest.target - quest.progress);
  }

  async loadLeaderboard(silent = false): Promise<void> {
    if (!silent) {
      this.loadingLeaderboard.set(true);
    }
    this.error.set('');
    try {
      const resp = await firstValueFrom(
        this.api.get<LeaderboardResponse>('/api/v1/leaderboard', { period: 'weekly' }),
      );
      this.entries.set(resp.entries ?? []);
      this.myRank.set(resp.my_rank ?? null);
      this.periodStart.set(resp.period_start ?? '');
    } catch (err) {
      if (!silent) {
        this.error.set(extractErrorMessage(err, this.i18n.t('leaderboard.load_error')));
      }
    } finally {
      this.loadingLeaderboard.set(false);
    }
  }

  async loadQuests(silent = false): Promise<void> {
    if (!silent) {
      this.loadingQuests.set(true);
    }
    if (this.activeTab() === 'quests') {
      this.error.set('');
    }
    try {
      const resp = await firstValueFrom(this.api.get<DailyQuestsResponse>('/api/v1/quests'));
      this.quests.set(resp.items ?? []);
      this.questDate.set(resp.date ?? '');
    } catch (err) {
      if (!silent && this.activeTab() === 'quests') {
        this.error.set(extractErrorMessage(err, this.i18n.t('leaderboard.quests_error')));
      }
    } finally {
      this.loadingQuests.set(false);
    }
  }

  async claimQuest(quest: DailyQuest): Promise<void> {
    this.claimingId.set(quest.id);
    this.error.set('');
    try {
      const updated = await firstValueFrom(
        this.api.post<DailyQuest>(`/api/v1/quests/${quest.id}/claim`),
      );
      this.quests.update((list) => list.map((item) => (item.id === quest.id ? updated : item)));
      this.telegram.haptic('success');
      this.toast.success(
        this.i18n.t('leaderboard.claim_success', { amount: formatTon(updated.reward_ton) }),
      );
      await this.session.refreshWallet();
    } catch (err) {
      this.telegram.haptic('error');
      const msg = extractErrorMessage(err, this.i18n.t('leaderboard.claim_error'));
      this.error.set(msg);
      this.toast.error(msg);
    } finally {
      this.claimingId.set(null);
    }
  }
}

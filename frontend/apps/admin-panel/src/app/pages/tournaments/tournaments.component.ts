import { DatePipe } from '@angular/common';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { ApiService, GameCode, ItemsResponse, ToastService, TonPipe, Tournament, TournamentStatus } from '@shared';
import { GAME_LABELS, GAME_OPTIONS } from '../../core/admin-auth.service';
import { extractErrorMessage, isValidDecimalInput } from '../../core/format';
import { AdminModalComponent } from '../../shared/admin-modal.component';
import { AdminSkeletonRowComponent } from '../../shared/admin-skeleton-row.component';

type StatusFilter = 'all' | TournamentStatus;

@Component({
  selector: 'app-tournaments',
  standalone: true,
  imports: [DatePipe, FormsModule, TonPipe, AdminModalComponent, AdminSkeletonRowComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Turnirlar</h2>
          <p class="admin-subtitle">Istalgan o‘yin bo‘yicha turnir yaratish va ishtirokchilarni boshqarish</p>
        </div>
        <div class="admin-head-actions">
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadTournaments()"
            class="admin-btn admin-btn-secondary"
          >
            {{ loading() ? 'Yuklanmoqda...' : 'Yangilash' }}
          </button>
        </div>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      <div class="admin-panel">
        <div class="admin-panel-head">
          <div>
            <h3 class="admin-panel-title">Yangi turnir yaratish</h3>
            <p class="admin-panel-desc">Shashka, Bura, Shaxmat yoki Poker uchun musobaqa jadvalini belgilang</p>
          </div>
        </div>

        <form (ngSubmit)="createTournament()" class="admin-panel-body space-y-4">
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-6">
            <label class="admin-field">
              <span class="admin-label">O‘yin turi</span>
              <select
                name="game_code"
                [(ngModel)]="newGameCode"
                class="admin-select"
              >
                @for (opt of gameOptions; track opt.code) {
                  <option [ngValue]="opt.code">{{ opt.label }}</option>
                }
              </select>
            </label>

            <label class="admin-field xl:col-span-2">
              <span class="admin-label">Turnir nomi</span>
              <input
                type="text"
                name="title"
                maxlength="128"
                [(ngModel)]="newTitle"
                placeholder="Masalan: Haftalik Shashka Kubogi"
                class="admin-input"
              />
            </label>

            <label class="admin-field">
              <span class="admin-label">Kirish to‘lovi</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="entry_fee"
                  [(ngModel)]="newEntryFee"
                  placeholder="2.00"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <div class="admin-field">
              <span class="admin-label">Max o‘yinchi</span>
              <div class="flex items-center gap-1.5">
                <input
                  type="number"
                  name="max_players"
                  min="2"
                  max="256"
                  [(ngModel)]="newMaxPlayers"
                  class="admin-input num"
                />
              </div>
              <div class="flex flex-wrap gap-1 pt-0.5">
                @for (preset of playerPresets; track preset) {
                  <button
                    type="button"
                    class="admin-chip min-h-[22px] px-2 text-[11px] num"
                    [class.is-active]="Number(newMaxPlayers) === preset"
                    (click)="newMaxPlayers = preset"
                  >
                    {{ preset }}
                  </button>
                }
              </div>
            </div>

            <label class="admin-field">
              <span class="admin-label">Boshlanish vaqti</span>
              <input
                type="datetime-local"
                name="starts_at"
                [(ngModel)]="newStartsAt"
                class="admin-input num"
              />
            </label>
          </div>

          <div class="flex justify-end border-t border-[var(--border-subtle)] pt-4">
            <button
              type="submit"
              [disabled]="submitting()"
              class="admin-btn admin-btn-primary"
            >
              {{ submitting() ? 'Yaratilmoqda...' : 'Turnir yaratish' }}
            </button>
          </div>
        </form>
      </div>

      <div class="admin-panel overflow-hidden">
        <div class="admin-panel-head">
          <div class="flex flex-wrap items-center gap-2">
            @for (tab of filterTabs; track tab.value) {
              <button
                type="button"
                class="admin-chip"
                [class.is-active]="statusFilter() === tab.value"
                (click)="statusFilter.set(tab.value)"
              >
                {{ tab.label }}
              </button>
            }
          </div>
          <span class="text-xs text-[var(--text-muted)] num">
            Jami: {{ filteredTournaments().length }} ta turnir
          </span>
        </div>

        <div class="admin-table-wrap">
          <table class="admin-table">
            <thead>
              <tr>
                <th>ID</th>
                <th>Turnir nomi</th>
                <th>O‘yin</th>
                <th>Kirish</th>
                <th>Mukofot fondi</th>
                <th>Ishtirokchilar</th>
                <th>Boshlanishi</th>
                <th>Holat</th>
                <th class="is-right">Amal</th>
              </tr>
            </thead>
            <tbody>
              @if (loading() && tournaments().length === 0) {
                @for (row of skeletonRows; track row) {
                  <tr appAdminSkeletonRow [widths]="skeletonWidths"></tr>
                }
              } @else {
                @for (item of filteredTournaments(); track item.id) {
                  <tr>
                    <td class="admin-mono text-xs text-[var(--text-muted)]">#{{ item.id }}</td>
                    <td class="font-semibold text-[var(--text-primary)]">{{ item.title }}</td>
                    <td>
                      <span class="pill">{{ gameLabel(item.game_code) }}</span>
                    </td>
                    <td class="num whitespace-nowrap text-[var(--text-secondary)]">
                      {{ item.entry_fee | ton:'grouped' }} TON
                    </td>
                    <td class="num whitespace-nowrap font-semibold text-[var(--accent-emerald)]">
                      {{ item.prize_pool | ton:'grouped' }} TON
                    </td>
                    <td class="min-w-[116px]">
                      <div class="flex items-center justify-between text-xs num">
                        <span class="font-semibold text-[var(--text-primary)]">{{ item.player_count }}/{{ item.max_players }}</span>
                        <span class="text-[11px] text-[var(--text-muted)]">{{ playerPct(item) }}%</span>
                      </div>
                      <div class="admin-progress mt-1.5">
                        <div
                          class="admin-progress-fill is-ton"
                          [style.width.%]="playerPct(item)"
                        ></div>
                      </div>
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ item.starts_at | date: 'dd.MM.yyyy HH:mm' }}
                    </td>
                    <td>
                      <span class="pill" [class]="statusPillClass(item.status)">
                        {{ statusLabel(item.status) }}
                      </span>
                    </td>
                    <td class="is-right">
                      @if (item.status === 'scheduled' || item.status === 'active') {
                        <button
                          type="button"
                          [disabled]="cancelingId() === item.id"
                          (click)="openCancelModal(item)"
                          class="admin-btn admin-btn-danger admin-btn-sm"
                        >
                          Bekor qilish
                        </button>
                      } @else {
                        <span class="text-xs text-[var(--text-muted)]">—</span>
                      }
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="9" class="admin-empty">
                      Tanlangan filtr bo‘yicha turnirlar topilmadi.
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </div>
      </div>

      <app-admin-modal
        [open]="!!cancelTarget()"
        title="Turnirni bekor qilish"
        [subtitle]="cancelTarget() ? '#' + cancelTarget()!.id + ' · ' + cancelTarget()!.title : ''"
        maxWidth="460px"
        [busy]="cancelingId() !== null"
        (closed)="closeCancelModal()"
      >
        @if (cancelTarget(); as target) {
          <div class="space-y-3 text-sm text-[var(--text-secondary)]">
            @if (modalError()) {
              <div class="admin-alert admin-alert-danger" role="alert">
                <span>{{ modalError() }}</span>
              </div>
            }
            <p>
              Ushbu turnir bekor qilinganda barcha ro‘yxatdan o‘tgan
              <span class="font-semibold text-[var(--text-primary)] num">{{ target.player_count }}</span>
              nafar ishtirokchiga kirish to‘lovi
              (<span class="font-semibold text-[var(--accent-emerald)] num">{{ target.entry_fee | ton:'grouped' }} TON</span>)
              balanslariga avtomatik qaytariladi.
            </p>
            <div class="admin-alert admin-alert-gold text-xs">
              <span>Bu amalni ortga qaytarib bo‘lmaydi.</span>
            </div>
          </div>
        }

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="cancelingId() !== null"
            (click)="closeCancelModal()"
            class="admin-btn admin-btn-secondary"
          >
            Yopish
          </button>
          <button
            type="button"
            [disabled]="cancelingId() !== null"
            (click)="confirmCancelTournament()"
            class="admin-btn admin-btn-danger"
          >
            {{ cancelingId() !== null ? 'Bekor qilinmoqda...' : 'Tasdiqlash va qaytarish' }}
          </button>
        </div>
      </app-admin-modal>
    </section>
  `,
})
export class TournamentsComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  protected readonly Number = Number;

  readonly gameOptions = GAME_OPTIONS;
  readonly playerPresets = [4, 8, 16, 32];
  readonly filterTabs: { value: StatusFilter; label: string }[] = [
    { value: 'all', label: 'Barchasi' },
    { value: 'scheduled', label: 'Rejalashtirilgan' },
    { value: 'active', label: 'Faol' },
    { value: 'finished', label: 'Yakunlangan' },
    { value: 'canceled', label: 'Bekor qilingan' },
  ];

  readonly skeletonRows = [1, 2, 3, 4];
  readonly skeletonWidths = ['40px', '160px', '84px', '84px', '96px', '104px', '118px', '92px', '104px'];

  readonly tournaments = signal<Tournament[]>([]);
  readonly statusFilter = signal<StatusFilter>('all');
  readonly loading = signal<boolean>(false);
  readonly submitting = signal<boolean>(false);
  readonly cancelingId = signal<number | null>(null);
  readonly cancelTarget = signal<Tournament | null>(null);
  readonly error = signal<string>('');
  readonly modalError = signal<string>('');

  newGameCode: GameCode = 'checkers';
  newTitle = '';
  newEntryFee = '2.00';
  newMaxPlayers = 8;
  newStartsAt = defaultFutureLocalInput();

  readonly filteredTournaments = computed(() => {
    const filter = this.statusFilter();
    if (filter === 'all') {
      return this.tournaments();
    }
    return this.tournaments().filter((item) => item.status === filter);
  });

  ngOnInit(): void {
    void this.loadTournaments();
  }

  gameLabel(code: GameCode): string {
    return GAME_LABELS[code] ?? code;
  }

  playerPct(item: Tournament): number {
    if (item.max_players <= 0) {
      return 0;
    }
    return Math.min(100, Math.round((item.player_count * 100) / item.max_players));
  }

  statusLabel(status: TournamentStatus): string {
    switch (status) {
      case 'scheduled':
        return 'Rejalashtirilgan';
      case 'active':
        return 'Faol';
      case 'finished':
        return 'Yakunlangan';
      default:
        return 'Bekor qilingan';
    }
  }

  statusPillClass(status: TournamentStatus): string {
    switch (status) {
      case 'scheduled':
        return 'pill-gold';
      case 'active':
        return 'pill-emerald';
      case 'finished':
        return 'pill-muted';
      default:
        return 'pill-danger';
    }
  }

  async loadTournaments(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(this.api.get<ItemsResponse<Tournament>>('/api/admin/tournaments'));
      this.tournaments.set(res.items ?? []);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Turnirlarni yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  async createTournament(): Promise<void> {
    this.error.set('');
    const title = this.newTitle.trim();
    const entryFee = this.newEntryFee.trim();
    const maxPlayers = Number(this.newMaxPlayers);

    if (!title || title.length > 128) {
      this.error.set('Turnir nomini kiriting (1–128 belgi).');
      return;
    }
    if (!isValidDecimalInput(entryFee, { positive: true })) {
      this.error.set('Kirish to‘lovi musbat son bo‘lishi kerak.');
      return;
    }
    if (!Number.isInteger(maxPlayers) || maxPlayers < 2 || maxPlayers > 256) {
      this.error.set('Ishtirokchilar soni 2 dan 256 gacha butun son bo‘lishi kerak.');
      return;
    }
    if (!this.newStartsAt) {
      this.error.set('Boshlanish vaqtini tanlang.');
      return;
    }
    const parsedDate = new Date(this.newStartsAt);
    if (Number.isNaN(parsedDate.getTime()) || parsedDate.getTime() <= Date.now()) {
      this.error.set('Boshlanish vaqti hozirgi vaqtdan keyin bo‘lishi kerak.');
      return;
    }

    this.submitting.set(true);
    try {
      const created = await firstValueFrom(
        this.api.post<Tournament>('/api/admin/tournaments', {
          game_code: this.newGameCode,
          title,
          entry_fee: entryFee,
          max_players: maxPlayers,
          starts_at: parsedDate.toISOString(),
        }),
      );
      this.tournaments.update((list) => [created, ...list]);
      this.newTitle = '';
      this.newStartsAt = defaultFutureLocalInput();
      this.toast.success(`Turnir #${created.id} yaratildi.`);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Turnir yaratib bo‘lmadi.'));
    } finally {
      this.submitting.set(false);
    }
  }

  openCancelModal(item: Tournament): void {
    this.modalError.set('');
    this.cancelTarget.set(item);
  }

  closeCancelModal(): void {
    if (this.cancelingId() !== null) {
      return;
    }
    this.modalError.set('');
    this.cancelTarget.set(null);
  }

  async confirmCancelTournament(): Promise<void> {
    const target = this.cancelTarget();
    if (!target) {
      return;
    }
    this.modalError.set('');
    this.cancelingId.set(target.id);
    try {
      const updated = await firstValueFrom(this.api.post<Tournament>(`/api/admin/tournaments/${target.id}/cancel`));
      this.tournaments.update((list) => list.map((item) => (item.id === target.id ? updated : item)));
      this.cancelTarget.set(null);
      this.toast.success(`Turnir #${target.id} bekor qilindi va to‘lovlar qaytarildi.`);
    } catch (err) {
      this.modalError.set(extractErrorMessage(err, 'Turnirni bekor qilib bo‘lmadi.'));
    } finally {
      this.cancelingId.set(null);
    }
  }
}

function defaultFutureLocalInput(): string {
  const date = new Date(Date.now() + 2 * 60 * 60 * 1000);
  const offsetMs = date.getTimezoneOffset() * 60 * 1000;
  return new Date(date.getTime() - offsetMs).toISOString().slice(0, 16);
}

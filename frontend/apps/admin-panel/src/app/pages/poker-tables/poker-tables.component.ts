import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  AdminPokerTable,
  ApiService,
  CreatePokerTableRequest,
  ItemsResponse,
  ToastService,
  TonPipe,
  UpdatePokerTableRequest,
} from '@shared';
import {
  compareDecimals,
  extractErrorMessage,
  formatEditableDecimal,
  formatInteger,
  isValidDecimalInput,
  parseScaledDecimal,
} from '../../core/format';
import { AdminModalComponent } from '../../shared/admin-modal.component';
import { AdminSkeletonRowComponent } from '../../shared/admin-skeleton-row.component';

type TableFilter = 'all' | '5' | '9' | 'active' | 'paused';

interface PokerTableForm {
  name: string;
  max_seats: 5 | 9;
  small_blind: string;
  big_blind: string;
  min_buy_in: string;
  max_buy_in: string;
  rake_pct: string;
  rake_cap: string;
  turn_seconds: number;
  time_bank_seconds: number;
  is_active: boolean;
}

const TEN_POW_NINE = 1000000000n;

function emptyPokerForm(): PokerTableForm {
  return {
    name: '',
    max_seats: 5,
    small_blind: '0.10',
    big_blind: '0.20',
    min_buy_in: '4.00',
    max_buy_in: '20.00',
    rake_pct: '5.00',
    rake_cap: '0.50',
    turn_seconds: 20,
    time_bank_seconds: 30,
    is_active: true,
  };
}

function bigIntScaledToString(value: bigint): string {
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const whole = abs / TEN_POW_NINE;
  const frac = (abs % TEN_POW_NINE).toString().padStart(9, '0');
  return `${negative ? '-' : ''}${whole}.${frac}`;
}

@Component({
  selector: 'app-poker-tables',
  standalone: true,
  imports: [FormsModule, TonPipe, AdminModalComponent, AdminSkeletonRowComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Poker Stollari</h2>
          <p class="admin-subtitle">
            Oldindan yaratilgan 5-max va 9-max naqd o‘yin stollari, rake va jonli bandlik nazorati
          </p>
        </div>
        <div class="admin-head-actions">
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadTables()"
            class="admin-btn admin-btn-secondary"
          >
            {{ loading() ? 'Yuklanmoqda...' : 'Yangilash' }}
          </button>
          <button
            type="button"
            (click)="openCreateModal()"
            class="admin-btn admin-btn-primary"
          >
            + Yangi Poker Stoli
          </button>
        </div>
      </div>

      <div class="admin-summary-strip">
        <div class="admin-summary-item">
          <p class="admin-summary-label">Jami stollar</p>
          <p class="admin-summary-value">{{ formatInteger(tables().length) }}</p>
        </div>
        <div class="admin-summary-item">
          <p class="admin-summary-label">Faol stollar</p>
          <p class="admin-summary-value text-[var(--accent-emerald)]">{{ formatInteger(activeCount()) }}</p>
        </div>
        <div class="admin-summary-item">
          <p class="admin-summary-label">O‘tirgan o‘yinchilar</p>
          <p class="admin-summary-value text-[var(--accent-ton)]">{{ formatInteger(totalOccupied()) }}</p>
        </div>
        <div class="admin-summary-item">
          <p class="admin-summary-label">Jami qo‘llar</p>
          <p class="admin-summary-value">{{ formatInteger(totalHands()) }}</p>
        </div>
        <div class="admin-summary-item">
          <p class="admin-summary-label">Yig‘ilgan rake</p>
          <p class="admin-summary-value text-[var(--accent-gold)]">
            {{ totalRake() | ton:'grouped' }}
            <span class="ml-1 text-xs font-semibold text-[var(--text-muted)]">TON</span>
          </p>
        </div>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      <div class="admin-panel overflow-hidden">
        <div class="admin-panel-head">
          <div class="flex flex-wrap items-center gap-2">
            @for (chip of filterOptions; track chip.value) {
              <button
                type="button"
                class="admin-chip"
                [class.is-active]="filter() === chip.value"
                (click)="filter.set(chip.value)"
              >
                {{ chip.label }}
              </button>
            }
          </div>
          <span class="text-xs text-[var(--text-muted)] num">
            Ko‘rsatilmoqda: {{ filteredTables().length }} ta stol
          </span>
        </div>

        <div class="admin-table-wrap">
          <table class="admin-table">
            <thead>
              <tr>
                <th>ID</th>
                <th>Stol nomi</th>
                <th>Blinds (SB / BB)</th>
                <th>Buy-in (Min–Max)</th>
                <th>Rake / Cap</th>
                <th>Vaqt</th>
                <th>Bandlik</th>
                <th>Rake daromadi</th>
                <th>Holat</th>
                <th class="is-right">Amal</th>
              </tr>
            </thead>
            <tbody>
              @if (loading() && tables().length === 0) {
                @for (row of skeletonRows; track row) {
                  <tr appAdminSkeletonRow [widths]="skeletonWidths"></tr>
                }
              } @else {
                @for (table of filteredTables(); track table.id) {
                  <tr>
                    <td class="admin-mono text-xs text-[var(--text-muted)]">#{{ table.id }}</td>
                    <td>
                      <div class="flex items-center gap-2.5">
                        <span class="font-semibold text-[var(--text-primary)]">{{ table.name }}</span>
                        <span
                          class="pill"
                          [class]="table.max_seats === 9 ? 'pill-gold' : 'pill-ton'"
                        >
                          {{ table.max_seats }}-Max
                        </span>
                      </div>
                    </td>
                    <td class="num font-medium whitespace-nowrap">
                      {{ table.small_blind | ton:'grouped' }} / {{ table.big_blind | ton:'grouped' }}
                      <span class="text-[11px] text-[var(--text-muted)]">TON</span>
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ table.min_buy_in | ton:'grouped' }} – {{ table.max_buy_in | ton:'grouped' }} TON
                    </td>
                    <td class="num whitespace-nowrap">
                      <span class="font-medium text-[var(--text-primary)]">{{ table.rake_pct }}%</span>
                      <span class="ml-1 text-[11px] text-[var(--text-muted)]">cap {{ table.rake_cap | ton:'grouped' }}</span>
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ table.turn_seconds }}s / {{ table.time_bank_seconds }}s
                    </td>
                    <td class="min-w-[128px]">
                      <div class="flex items-center justify-between gap-2 text-xs">
                        <span class="font-bold num text-[var(--text-primary)]">
                          {{ table.occupied_seats }}/{{ table.max_seats }}
                        </span>
                        <span class="text-[11px] text-[var(--text-muted)] num">
                          {{ table.active_players }} faol
                        </span>
                      </div>
                      <div class="admin-progress mt-1.5">
                        <div
                          class="admin-progress-fill"
                          [class]="occupancyBarClass(table)"
                          [style.width.%]="occupancyPercent(table)"
                        ></div>
                      </div>
                    </td>
                    <td class="num whitespace-nowrap">
                      <p class="font-semibold text-[var(--accent-emerald)]">{{ table.rake_earned | ton:'grouped' }} TON</p>
                      <p class="text-[11px] text-[var(--text-muted)]">{{ formatInteger(table.hand_count) }} qo‘l</p>
                    </td>
                    <td>
                      <button
                        type="button"
                        class="admin-switch"
                        [class.is-on]="table.is_active"
                        [disabled]="togglingId() === table.id"
                        [attr.aria-pressed]="table.is_active"
                        (click)="toggleActive(table)"
                      >
                        <span class="admin-switch-track">
                          <span class="admin-switch-thumb"></span>
                        </span>
                        <span>{{ table.is_active ? 'Faol' : 'Pauza' }}</span>
                      </button>
                    </td>
                    <td class="is-right">
                      <button
                        type="button"
                        class="admin-btn admin-btn-secondary admin-btn-sm"
                        (click)="openEditModal(table)"
                      >
                        Tahrirlash
                      </button>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="10" class="admin-empty">
                      Tanlangan filtr bo‘yicha poker stollari topilmadi.
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </div>
      </div>

      <app-admin-modal
        [open]="modalOpen()"
        [title]="editingTable() ? 'Stolni tahrirlash #' + editingTable()!.id : 'Yangi Poker Stoli'"
        [subtitle]="editingTable() ? 'Blinds, buy-in, rake va taymer sozlamalarini yangilang' : '5-max yoki 9-max doimiy naqd poker stoli yarating'"
        maxWidth="640px"
        [busy]="saving()"
        (closed)="closeModal()"
      >
        <form (ngSubmit)="saveTable()" class="space-y-4" id="poker-table-form">
          @if (formError()) {
            <div class="admin-alert admin-alert-danger" role="alert">
              <span>{{ formError() }}</span>
            </div>
          }

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <label class="admin-field sm:col-span-2">
              <span class="admin-label">Stol nomi</span>
              <input
                type="text"
                name="name"
                maxlength="64"
                required
                [(ngModel)]="form.name"
                placeholder="Masalan: Toshkent VIP 5-Max"
                class="admin-input"
              />
            </label>

            <div class="admin-field">
              <span class="admin-label">O‘rindiqlar soni</span>
              <div class="grid grid-cols-2 gap-1.5 rounded-[10px] border border-[var(--border-subtle)] bg-[var(--bg-app)] p-1">
                <button
                  type="button"
                  class="min-h-[30px] rounded-[7px] text-xs font-semibold transition-colors"
                  [class]="
                    form.max_seats === 5
                      ? 'bg-[var(--accent-ton)] text-white'
                      : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                  "
                  (click)="form.max_seats = 5"
                >
                  5 o‘rin
                </button>
                <button
                  type="button"
                  class="min-h-[30px] rounded-[7px] text-xs font-semibold transition-colors"
                  [class]="
                    form.max_seats === 9
                      ? 'bg-[var(--accent-ton)] text-white'
                      : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                  "
                  (click)="form.max_seats = 9"
                >
                  9 o‘rin
                </button>
              </div>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <label class="admin-field">
              <span class="admin-label">Small Blind</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="small_blind"
                  [(ngModel)]="form.small_blind"
                  placeholder="0.10"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Big Blind</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="big_blind"
                  [(ngModel)]="form.big_blind"
                  placeholder="0.20"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Min Buy-in</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="min_buy_in"
                  [(ngModel)]="form.min_buy_in"
                  placeholder="4.00"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Max Buy-in</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="max_buy_in"
                  [(ngModel)]="form.max_buy_in"
                  placeholder="20.00"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Rake foizi</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="rake_pct"
                  [(ngModel)]="form.rake_pct"
                  placeholder="5.00"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">%</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Rake Cap</span>
              <div class="admin-input-group">
                <input
                  type="text"
                  name="rake_cap"
                  [(ngModel)]="form.rake_cap"
                  placeholder="0.50"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">TON</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Yurish vaqti (5–120 s)</span>
              <div class="admin-input-group">
                <input
                  type="number"
                  name="turn_seconds"
                  min="5"
                  max="120"
                  [(ngModel)]="form.turn_seconds"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">son</span>
              </div>
            </label>

            <label class="admin-field">
              <span class="admin-label">Time Bank (0–300 s)</span>
              <div class="admin-input-group">
                <input
                  type="number"
                  name="time_bank_seconds"
                  min="0"
                  max="300"
                  [(ngModel)]="form.time_bank_seconds"
                  class="admin-input num"
                />
                <span class="admin-input-suffix">son</span>
              </div>
            </label>
          </div>

          <div class="flex items-center justify-between rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-app)] px-4 py-3">
            <div>
              <p class="text-sm font-medium text-[var(--text-primary)]">Stol holati</p>
              <p class="text-xs text-[var(--text-muted)]">Pauza holatida yangi o‘yinchilar stolga kira olmaydi</p>
            </div>
            <button
              type="button"
              class="admin-switch"
              [class.is-on]="form.is_active"
              (click)="form.is_active = !form.is_active"
            >
              <span class="admin-switch-track">
                <span class="admin-switch-thumb"></span>
              </span>
              <span>{{ form.is_active ? 'Faol' : 'Pauza' }}</span>
            </button>
          </div>
        </form>

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="saving()"
            (click)="closeModal()"
            class="admin-btn admin-btn-secondary"
          >
            Bekor qilish
          </button>
          <button
            type="submit"
            form="poker-table-form"
            [disabled]="saving()"
            class="admin-btn admin-btn-primary"
          >
            {{ saving() ? 'Saqlanmoqda...' : editingTable() ? 'O‘zgarishlarni saqlash' : 'Stol yaratish' }}
          </button>
        </div>
      </app-admin-modal>
    </section>
  `,
})
export class PokerTablesComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);

  readonly filterOptions: { value: TableFilter; label: string }[] = [
    { value: 'all', label: 'Barchasi' },
    { value: '5', label: '5-Max' },
    { value: '9', label: '9-Max' },
    { value: 'active', label: 'Faol' },
    { value: 'paused', label: 'Pauzada' },
  ];

  readonly skeletonRows = [1, 2, 3, 4];
  readonly skeletonWidths = ['36px', '140px', '96px', '118px', '96px', '84px', '104px', '96px', '68px', '88px'];

  readonly tables = signal<AdminPokerTable[]>([]);
  readonly filter = signal<TableFilter>('all');
  readonly loading = signal<boolean>(false);
  readonly error = signal<string>('');
  readonly togglingId = signal<number | null>(null);

  readonly modalOpen = signal<boolean>(false);
  readonly editingTable = signal<AdminPokerTable | null>(null);
  readonly saving = signal<boolean>(false);
  readonly formError = signal<string>('');

  form: PokerTableForm = emptyPokerForm();

  readonly filteredTables = computed(() => {
    const mode = this.filter();
    return this.tables().filter((table) => {
      switch (mode) {
        case '5':
          return table.max_seats === 5;
        case '9':
          return table.max_seats === 9;
        case 'active':
          return table.is_active;
        case 'paused':
          return !table.is_active;
        default:
          return true;
      }
    });
  });

  readonly activeCount = computed(() => this.tables().filter((t) => t.is_active).length);
  readonly totalOccupied = computed(() => this.tables().reduce((sum, t) => sum + t.occupied_seats, 0));
  readonly totalHands = computed(() => this.tables().reduce((sum, t) => sum + t.hand_count, 0));
  readonly totalRake = computed(() => {
    let total = 0n;
    for (const table of this.tables()) {
      total += parseScaledDecimal(table.rake_earned) ?? 0n;
    }
    return bigIntScaledToString(total);
  });

  ngOnInit(): void {
    void this.loadTables();
  }

  formatInteger(value: number): string {
    return formatInteger(value);
  }

  occupancyPercent(table: AdminPokerTable): number {
    if (table.max_seats <= 0) {
      return 0;
    }
    return Math.min(100, Math.round((table.occupied_seats * 100) / table.max_seats));
  }

  occupancyBarClass(table: AdminPokerTable): string {
    if (table.occupied_seats >= table.max_seats) {
      return 'is-gold';
    }
    if (table.occupied_seats > 0) {
      return 'is-emerald';
    }
    return 'is-ton';
  }

  async loadTables(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(this.api.get<ItemsResponse<AdminPokerTable>>('/api/admin/poker-tables'));
      this.tables.set(res.items ?? []);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Poker stollarini yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  openCreateModal(): void {
    this.editingTable.set(null);
    this.form = emptyPokerForm();
    this.formError.set('');
    this.modalOpen.set(true);
  }

  openEditModal(table: AdminPokerTable): void {
    this.editingTable.set(table);
    this.form = {
      name: table.name,
      max_seats: table.max_seats === 9 ? 9 : 5,
      small_blind: formatEditableDecimal(table.small_blind),
      big_blind: formatEditableDecimal(table.big_blind),
      min_buy_in: formatEditableDecimal(table.min_buy_in),
      max_buy_in: formatEditableDecimal(table.max_buy_in),
      rake_pct: table.rake_pct,
      rake_cap: formatEditableDecimal(table.rake_cap),
      turn_seconds: table.turn_seconds,
      time_bank_seconds: table.time_bank_seconds,
      is_active: table.is_active,
    };
    this.formError.set('');
    this.modalOpen.set(true);
  }

  closeModal(): void {
    if (this.saving()) {
      return;
    }
    this.modalOpen.set(false);
    this.editingTable.set(null);
    this.formError.set('');
  }

  async toggleActive(table: AdminPokerTable): Promise<void> {
    this.error.set('');
    this.togglingId.set(table.id);
    try {
      const nextState = !table.is_active;
      const updated = await firstValueFrom(
        this.api.patch<AdminPokerTable>(`/api/admin/poker-tables/${table.id}`, { is_active: nextState }),
      );
      this.tables.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      this.toast.success(
        updated.is_active
          ? `«${updated.name}» stoli faollashtirildi.`
          : `«${updated.name}» stoli pauzaga qo‘yildi.`,
      );
    } catch (err) {
      const msg = extractErrorMessage(err, 'Stol holatini o‘zgartirib bo‘lmadi.');
      this.error.set(msg);
      this.toast.error(msg);
    } finally {
      this.togglingId.set(null);
    }
  }

  async saveTable(): Promise<void> {
    const validationError = this.validateForm();
    if (validationError) {
      this.formError.set(validationError);
      return;
    }

    this.formError.set('');
    this.saving.set(true);
    const target = this.editingTable();
    try {
      if (target) {
        const payload: UpdatePokerTableRequest = {
          name: this.form.name.trim(),
          max_seats: this.form.max_seats,
          small_blind: this.form.small_blind.trim(),
          big_blind: this.form.big_blind.trim(),
          min_buy_in: this.form.min_buy_in.trim(),
          max_buy_in: this.form.max_buy_in.trim(),
          rake_pct: this.form.rake_pct.trim(),
          rake_cap: this.form.rake_cap.trim(),
          turn_seconds: Number(this.form.turn_seconds),
          time_bank_seconds: Number(this.form.time_bank_seconds),
          is_active: this.form.is_active,
        };
        const updated = await firstValueFrom(
          this.api.patch<AdminPokerTable>(`/api/admin/poker-tables/${target.id}`, payload),
        );
        this.tables.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
        this.toast.success(`Stol #${updated.id} yangilandi.`);
      } else {
        const payload: CreatePokerTableRequest = {
          name: this.form.name.trim(),
          max_seats: this.form.max_seats,
          small_blind: this.form.small_blind.trim(),
          big_blind: this.form.big_blind.trim(),
          min_buy_in: this.form.min_buy_in.trim(),
          max_buy_in: this.form.max_buy_in.trim(),
          rake_pct: this.form.rake_pct.trim(),
          rake_cap: this.form.rake_cap.trim(),
          turn_seconds: Number(this.form.turn_seconds),
          time_bank_seconds: Number(this.form.time_bank_seconds),
          is_active: this.form.is_active,
        };
        const created = await firstValueFrom(this.api.post<AdminPokerTable>('/api/admin/poker-tables', payload));
        this.tables.update((list) => [...list, created]);
        this.toast.success(`«${created.name}» poker stoli yaratildi.`);
      }
      this.modalOpen.set(false);
      this.editingTable.set(null);
    } catch (err) {
      this.formError.set(extractErrorMessage(err, 'Poker stolini saqlab bo‘lmadi.'));
    } finally {
      this.saving.set(false);
    }
  }

  private validateForm(): string {
    const name = this.form.name.trim();
    if (!name || name.length > 64) {
      return 'Stol nomini kiriting (1–64 belgi).';
    }
    if (this.form.max_seats !== 5 && this.form.max_seats !== 9) {
      return 'O‘rindiqlar soni faqat 5 yoki 9 bo‘lishi kerak.';
    }
    if (!isValidDecimalInput(this.form.small_blind, { positive: true })) {
      return 'Small Blind musbat son bo‘lishi kerak.';
    }
    if (!isValidDecimalInput(this.form.big_blind, { positive: true })) {
      return 'Big Blind musbat son bo‘lishi kerak.';
    }
    const bbVsSb = compareDecimals(this.form.big_blind, this.form.small_blind);
    if (bbVsSb === null || bbVsSb < 0) {
      return 'Big Blind Small Blind qiymatidan kichik bo‘lmasligi kerak.';
    }
    if (!isValidDecimalInput(this.form.min_buy_in, { positive: true })) {
      return 'Min Buy-in musbat son bo‘lishi kerak.';
    }
    const minBuyInFloor = compareDecimals(this.form.min_buy_in, '0.1');
    if (minBuyInFloor === null || minBuyInFloor < 0) {
      return 'Minimal stavka 0.1 TON.';
    }
    if (!isValidDecimalInput(this.form.max_buy_in, { positive: true })) {
      return 'Max Buy-in musbat son bo‘lishi kerak.';
    }
    const minVsBb = compareDecimals(this.form.min_buy_in, this.form.big_blind);
    if (minVsBb === null || minVsBb < 0) {
      return 'Min Buy-in Big Blind dan kam bo‘lmasligi kerak.';
    }
    const maxVsMin = compareDecimals(this.form.max_buy_in, this.form.min_buy_in);
    if (maxVsMin === null || maxVsMin < 0) {
      return 'Max Buy-in Min Buy-in dan kichik bo‘lmasligi kerak.';
    }
    if (!isValidDecimalInput(this.form.rake_pct, { maxScale: 2, maxInteger: 100n })) {
      return 'Rake foizi 0 dan 100 gacha (ko‘pi bilan 2 kasr xonasi) bo‘lishi kerak.';
    }
    if (!isValidDecimalInput(this.form.rake_cap)) {
      return 'Rake Cap manfiy bo‘lmagan son bo‘lishi kerak.';
    }
    const turnSec = Number(this.form.turn_seconds);
    if (!Number.isInteger(turnSec) || turnSec < 5 || turnSec > 120) {
      return 'Yurish vaqti 5 dan 120 soniyagacha butun son bo‘lishi kerak.';
    }
    const timeBankSec = Number(this.form.time_bank_seconds);
    if (!Number.isInteger(timeBankSec) || timeBankSec < 0 || timeBankSec > 300) {
      return 'Time Bank 0 dan 300 soniyagacha butun son bo‘lishi kerak.';
    }
    return '';
  }
}

import { DatePipe } from '@angular/common';
import { Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  AdjustUserBalanceResponse,
  AdminUserRow,
  ApiService,
  BlockUserResponse,
  SetUserTestFlagResponse,
  ToastService,
  TonPipe,
  UsersPage,
} from '@shared';
import { AdminAuthService, formatRoleLabel } from '../../core/admin-auth.service';
import { extractErrorMessage, formatInteger, isGreaterThanZero } from '../../core/format';
import { AdminModalComponent } from '../../shared/admin-modal.component';
import { AdminSkeletonRowComponent } from '../../shared/admin-skeleton-row.component';

@Component({
  selector: 'app-users',
  standalone: true,
  imports: [DatePipe, FormsModule, TonPipe, AdminModalComponent, AdminSkeletonRowComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Foydalanuvchilar</h2>
          <p class="admin-subtitle">
            Jami: <span class="font-semibold text-[var(--text-primary)] num">{{ formatInteger(total()) }}</span> ta akkaunt
          </p>
        </div>

        <form (ngSubmit)="search()" class="flex flex-wrap items-center gap-2">
          <div class="relative flex items-center">
            <svg
              class="pointer-events-none absolute left-3 text-[var(--text-muted)]"
              viewBox="0 0 20 20"
              width="15"
              height="15"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
            >
              <circle cx="9" cy="9" r="5.5" />
              <path d="m13.2 13.2 3.3 3.3" />
            </svg>
            <input
              type="text"
              name="search"
              [(ngModel)]="query"
              placeholder="Username, ID, TG ID yoki email"
              class="admin-input w-72 pl-9 pr-8"
            />
            @if (query) {
              <button
                type="button"
                class="absolute right-2 flex h-6 w-6 items-center justify-center rounded-md text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
                aria-label="Qidiruvni tozalash"
                (click)="clearSearch()"
              >
                <svg viewBox="0 0 20 20" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
                  <path d="M15 5 5 15M5 5l10 10" />
                </svg>
              </button>
            }
          </div>
          <button type="submit" class="admin-btn admin-btn-primary">
            Qidirish
          </button>
        </form>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      <div class="admin-panel overflow-hidden">
        <div class="admin-table-wrap">
          <table class="admin-table">
            <thead>
              <tr>
                <th>ID</th>
                <th>Foydalanuvchi</th>
                <th>Rol</th>
                <th>Balans (TON)</th>
                <th>Band (TON)</th>
                <th>Wager (TON)</th>
                <th>Sana</th>
                <th>Sinov</th>
                <th>Holat</th>
                <th class="is-right">Amal</th>
              </tr>
            </thead>
            <tbody>
              @if (loading() && users().length === 0) {
                @for (row of skeletonRows; track row) {
                  <tr appAdminSkeletonRow [widths]="skeletonWidths"></tr>
                }
              } @else {
                @for (user of users(); track user.id) {
                  <tr>
                    <td class="admin-mono text-xs text-[var(--text-muted)]">#{{ user.id }}</td>
                    <td>
                      <div class="flex flex-wrap items-center gap-1.5">
                        <p class="font-semibold text-[var(--text-primary)]">{{ user.username || 'Nomsiz' }}</p>
                        @if (user.is_test) {
                          <span class="pill pill-gold">SINOV</span>
                        }
                      </div>
                      <p class="text-[11px] text-[var(--text-muted)]">
                        @if (user.email) {
                          {{ user.email }}
                        } @else if (user.telegram_id) {
                          TG: <span class="admin-mono">{{ user.telegram_id }}</span>
                        } @else {
                          —
                        }
                      </p>
                    </td>
                    <td>
                      <span class="pill" [class]="user.role === 'admin' ? 'pill-ton' : 'pill-muted'">
                        {{ roleLabel(user.role) }}
                      </span>
                    </td>
                    <td class="num font-semibold text-[var(--accent-emerald)] whitespace-nowrap">
                      {{ user.balance | ton:'grouped' }}
                    </td>
                    <td
                      class="num whitespace-nowrap"
                      [class]="hasPositive(user.locked_balance) ? 'text-[var(--text-primary)] font-medium' : 'text-[var(--text-muted)]'"
                    >
                      {{ user.locked_balance | ton:'grouped' }}
                    </td>
                    <td
                      class="num whitespace-nowrap"
                      [class]="hasPositive(user.wager_remaining) ? 'text-[var(--accent-gold)] font-medium' : 'text-[var(--text-muted)]'"
                    >
                      {{ user.wager_remaining | ton:'grouped' }}
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ user.created_at | date: 'dd.MM.yyyy' }}
                    </td>
                    <td>
                      <button
                        type="button"
                        class="admin-switch"
                        [class.is-on]="user.is_test"
                        [disabled]="testBusyId() === user.id || busyId() === user.id"
                        [attr.aria-pressed]="user.is_test"
                        (click)="toggleTestFlag(user)"
                      >
                        <span class="admin-switch-track">
                          <span class="admin-switch-thumb"></span>
                        </span>
                        <span>{{ user.is_test ? 'Sinov' : 'Oddiy' }}</span>
                      </button>
                    </td>
                    <td>
                      <span class="pill" [class]="user.is_blocked ? 'pill-danger' : 'pill-emerald'">
                        {{ user.is_blocked ? 'Bloklangan' : 'Faol' }}
                      </span>
                    </td>
                    <td class="is-right">
                      <div class="inline-flex items-center justify-end gap-2">
                        <button
                          type="button"
                          [disabled]="busyId() === user.id"
                          (click)="openBalanceModal(user)"
                          class="admin-btn admin-btn-secondary admin-btn-sm"
                        >
                          Balans
                        </button>
                        @if (isSelf(user)) {
                          <span class="text-xs text-[var(--text-muted)]">Siz</span>
                        } @else {
                          <button
                            type="button"
                            [disabled]="busyId() === user.id"
                            (click)="openBlockModal(user)"
                            class="admin-btn admin-btn-sm"
                            [class]="user.is_blocked ? 'admin-btn-success-soft' : 'admin-btn-danger'"
                          >
                            {{ user.is_blocked ? 'Blokdan chiqarish' : 'Bloklash' }}
                          </button>
                        }
                      </div>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="10" class="admin-empty">
                      Foydalanuvchilar topilmadi.
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-subtle)] px-5 py-3.5 text-xs text-[var(--text-secondary)]">
          <span class="num">
            Ko‘rsatilmoqda: {{ total() === 0 ? 0 : offset() + 1 }}–{{ Math.min(offset() + limit, total()) }} / {{ formatInteger(total()) }}
          </span>
          <div class="flex items-center gap-2">
            <button
              type="button"
              [disabled]="offset() === 0 || loading()"
              (click)="prevPage()"
              class="admin-btn admin-btn-secondary admin-btn-sm"
            >
              Oldingi
            </button>
            <button
              type="button"
              [disabled]="offset() + limit >= total() || loading()"
              (click)="nextPage()"
              class="admin-btn admin-btn-secondary admin-btn-sm"
            >
              Keyingi
            </button>
          </div>
        </div>
      </div>

      <app-admin-modal
        [open]="!!balanceUser()"
        title="Foydalanuvchi balansini o‘zgartirish"
        [subtitle]="balanceUser() ? '#' + balanceUser()!.id + ' · ' + (balanceUser()!.username || 'Nomsiz') : ''"
        maxWidth="460px"
        [busy]="balanceBusy()"
        (closed)="closeBalanceModal()"
      >
        @if (balanceUser(); as target) {
          <form id="adjustBalanceForm" (ngSubmit)="submitBalanceAdjustment()" class="space-y-4 text-sm">
            @if (balanceError()) {
              <div class="admin-alert admin-alert-danger" role="alert">
                <span>{{ balanceError() }}</span>
              </div>
            }

            <div class="rounded-xl bg-[var(--bg-inset)] px-3.5 py-2.5 text-xs text-[var(--text-secondary)]">
              Joriy balans:
              <span class="ml-1 font-semibold text-[var(--accent-emerald)] num">{{ target.balance | ton:'grouped' }} TON</span>
              <span class="mx-2 text-[var(--text-muted)]">·</span>
              Wager:
              <span class="ml-1 font-semibold text-[var(--accent-gold)] num">{{ target.wager_remaining | ton:'grouped' }} TON</span>
            </div>

            <div>
              <label class="admin-label">Amaliyot turi</label>
              <div class="grid grid-cols-2 gap-2">
                <button
                  type="button"
                  (click)="balanceType = 'credit'"
                  class="admin-btn"
                  [class]="balanceType === 'credit' ? 'admin-btn-primary' : 'admin-btn-secondary'"
                >
                  To‘ldirish (+)
                </button>
                <button
                  type="button"
                  (click)="balanceType = 'debit'"
                  class="admin-btn"
                  [class]="balanceType === 'debit' ? 'admin-btn-danger' : 'admin-btn-secondary'"
                >
                  Yechish (-)
                </button>
              </div>
            </div>

            <div>
              <label class="admin-label" for="balanceAmountInput">Miqdor (TON)</label>
              <input
                id="balanceAmountInput"
                name="balanceAmount"
                type="number"
                step="0.01"
                min="0.000000001"
                required
                [(ngModel)]="balanceAmount"
                placeholder="Masalan: 10.50"
                class="admin-input w-full num"
              />
            </div>

            @if (balanceType === 'credit') {
              <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-inset)] px-3.5 py-2.5 text-xs text-[var(--text-primary)]">
                <input
                  type="checkbox"
                  name="balanceAddWager"
                  [(ngModel)]="balanceAddWager"
                  class="h-4 w-4 accent-[var(--accent-emerald)]"
                />
                <span>Wager talabini qo‘shish (1x aylantirish)</span>
              </label>
            }

            <div>
              <label class="admin-label" for="balanceNoteInput">Izoh</label>
              <input
                id="balanceNoteInput"
                name="balanceNote"
                type="text"
                maxlength="200"
                [(ngModel)]="balanceNote"
                placeholder="Masalan: Bonus yoki qo‘lda tuzatish"
                class="admin-input w-full"
              />
            </div>
          </form>
        }

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="balanceBusy()"
            (click)="closeBalanceModal()"
            class="admin-btn admin-btn-secondary"
          >
            Bekor qilish
          </button>
          <button
            type="submit"
            form="adjustBalanceForm"
            [disabled]="balanceBusy()"
            class="admin-btn"
            [class]="balanceType === 'debit' ? 'admin-btn-danger' : 'admin-btn-primary'"
          >
            {{ balanceBusy() ? 'Saqlanmoqda...' : balanceType === 'debit' ? 'Balansdan yechish' : 'Balansga qo‘shish' }}
          </button>
        </div>
      </app-admin-modal>

      <app-admin-modal
        [open]="!!confirmUser()"
        [title]="confirmUser()?.is_blocked ? 'Blokdan chiqarish' : 'Foydalanuvchini bloklash'"
        [subtitle]="confirmUser() ? '#' + confirmUser()!.id + ' · ' + (confirmUser()!.username || 'Nomsiz') : ''"
        maxWidth="440px"
        [busy]="busyId() !== null"
        (closed)="closeBlockModal()"
      >
        @if (confirmUser(); as target) {
          <div class="space-y-3 text-sm text-[var(--text-secondary)]">
            @if (modalError()) {
              <div class="admin-alert admin-alert-danger" role="alert">
                <span>{{ modalError() }}</span>
              </div>
            }
            @if (target.is_blocked) {
              <p>
                <span class="font-semibold text-[var(--text-primary)]">{{ target.username || ('UID ' + target.id) }}</span>
                akkaunti blokdan chiqariladi va o‘yinlarga hamda hamyonga yana kira oladi.
              </p>
            } @else {
              <p>
                <span class="font-semibold text-[var(--text-primary)]">{{ target.username || ('UID ' + target.id) }}</span>
                akkaunti bloklanadi va tizimga kirish huquqi vaqtincha cheklanadi.
              </p>
              <div class="admin-alert admin-alert-gold text-xs">
                <span>Joriy balans: {{ target.balance | ton:'grouped' }} TON · Band: {{ target.locked_balance | ton:'grouped' }} TON</span>
              </div>
            }
          </div>
        }

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="busyId() !== null"
            (click)="closeBlockModal()"
            class="admin-btn admin-btn-secondary"
          >
            Yopish
          </button>
          <button
            type="button"
            [disabled]="busyId() !== null"
            (click)="confirmToggleBlock()"
            class="admin-btn"
            [class]="confirmUser()?.is_blocked ? 'admin-btn-primary' : 'admin-btn-danger'"
          >
            {{
              busyId() !== null
                ? 'Bajarilmoqda...'
                : confirmUser()?.is_blocked
                  ? 'Blokdan chiqarish'
                  : 'Bloklash'
            }}
          </button>
        </div>
      </app-admin-modal>
    </section>
  `,
})
export class UsersComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AdminAuthService);
  private readonly toast = inject(ToastService);
  protected readonly Math = Math;

  readonly skeletonRows = [1, 2, 3, 4, 5];
  readonly skeletonWidths = ['40px', '148px', '84px', '76px', '72px', '72px', '86px', '82px', '76px', '96px'];

  readonly limit = 20;
  readonly users = signal<AdminUserRow[]>([]);
  readonly total = signal<number>(0);
  readonly offset = signal<number>(0);
  readonly loading = signal<boolean>(false);
  readonly busyId = signal<number | null>(null);
  readonly testBusyId = signal<number | null>(null);
  readonly confirmUser = signal<AdminUserRow | null>(null);
  readonly balanceUser = signal<AdminUserRow | null>(null);
  readonly balanceBusy = signal<boolean>(false);
  readonly balanceError = signal<string>('');
  readonly error = signal<string>('');
  readonly modalError = signal<string>('');

  query = '';
  balanceType: 'credit' | 'debit' = 'credit';
  balanceAmount = '';
  balanceAddWager = false;
  balanceNote = '';

  ngOnInit(): void {
    void this.loadUsers();
  }

  formatInteger(value: number): string {
    return formatInteger(value);
  }

  hasPositive(value: string): boolean {
    return isGreaterThanZero(value);
  }

  roleLabel(role: string): string {
    return formatRoleLabel(role);
  }

  isSelf(user: AdminUserRow): boolean {
    return this.auth.admin()?.id === user.id;
  }

  search(): void {
    this.offset.set(0);
    void this.loadUsers();
  }

  clearSearch(): void {
    this.query = '';
    this.offset.set(0);
    void this.loadUsers();
  }

  prevPage(): void {
    this.offset.update((current) => Math.max(0, current - this.limit));
    void this.loadUsers();
  }

  nextPage(): void {
    if (this.offset() + this.limit < this.total()) {
      this.offset.update((current) => current + this.limit);
      void this.loadUsers();
    }
  }

  async loadUsers(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const page = await firstValueFrom(
        this.api.get<UsersPage>('/api/admin/users', {
          q: this.query.trim(),
          user_type: 'humans',
          limit: this.limit,
          offset: this.offset(),
        }),
      );
      this.users.set(page.items ?? []);
      this.total.set(page.total);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Foydalanuvchilarni yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  openBlockModal(user: AdminUserRow): void {
    this.modalError.set('');
    this.confirmUser.set(user);
  }

  async toggleTestFlag(user: AdminUserRow): Promise<void> {
    if (this.testBusyId() !== null) {
      return;
    }
    this.error.set('');
    this.testBusyId.set(user.id);
    try {
      const updated = await firstValueFrom(
        this.api.patch<SetUserTestFlagResponse>(`/api/admin/users/${user.id}/test-flag`, {
          is_test: !user.is_test,
        }),
      );
      this.users.update((list) =>
        list.map((item) => (item.id === updated.id ? { ...item, is_test: updated.is_test } : item)),
      );
      this.toast.success(
        updated.is_test
          ? `Foydalanuvchi #${updated.id} sinov akkaunti sifatida belgilandi.`
          : `Foydalanuvchi #${updated.id} oddiy akkauntga qaytarildi.`,
      );
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Sinov holatini o‘zgartirib bo‘lmadi.'));
    } finally {
      this.testBusyId.set(null);
    }
  }

  openBalanceModal(user: AdminUserRow): void {
    this.balanceError.set('');
    this.balanceType = 'credit';
    this.balanceAmount = '';
    this.balanceAddWager = false;
    this.balanceNote = '';
    this.balanceUser.set(user);
  }

  closeBalanceModal(): void {
    if (this.balanceBusy()) {
      return;
    }
    this.balanceError.set('');
    this.balanceUser.set(null);
  }

  async submitBalanceAdjustment(): Promise<void> {
    const user = this.balanceUser();
    if (!user) {
      return;
    }
    const rawAmount = String(this.balanceAmount ?? '').trim();
    const numericAmount = Number(rawAmount);
    if (!rawAmount || !Number.isFinite(numericAmount) || numericAmount <= 0) {
      this.balanceError.set('Miqdor 0 dan katta bo‘lishi kerak.');
      return;
    }

    this.balanceError.set('');
    this.balanceBusy.set(true);
    try {
      const updated = await firstValueFrom(
        this.api.post<AdjustUserBalanceResponse>(`/api/admin/users/${user.id}/balance`, {
          amount: rawAmount,
          type: this.balanceType,
          add_wager: this.balanceType === 'credit' && this.balanceAddWager,
          note: this.balanceNote.trim(),
        }),
      );
      this.users.update((list) =>
        list.map((item) =>
          item.id === updated.user_id
            ? {
                ...item,
                balance: updated.balance,
                locked_balance: updated.locked_balance,
                wager_remaining: updated.wager_remaining,
              }
            : item,
        ),
      );
      this.balanceUser.set(null);
      this.toast.success(
        this.balanceType === 'credit'
          ? `Foydalanuvchi #${updated.user_id} balansiga mablag‘ qo‘shildi.`
          : `Foydalanuvchi #${updated.user_id} balansidan mablag‘ yechildi.`,
      );
    } catch (err) {
      this.balanceError.set(extractErrorMessage(err, 'Balansni o‘zgartirib bo‘lmadi.'));
    } finally {
      this.balanceBusy.set(false);
    }
  }

  closeBlockModal(): void {
    if (this.busyId() !== null) {
      return;
    }
    this.modalError.set('');
    this.confirmUser.set(null);
  }

  async confirmToggleBlock(): Promise<void> {
    const user = this.confirmUser();
    if (!user) {
      return;
    }

    this.modalError.set('');
    this.busyId.set(user.id);
    try {
      const updated = await firstValueFrom(
        this.api.patch<BlockUserResponse>(`/api/admin/users/${user.id}/block`, {
          is_blocked: !user.is_blocked,
        }),
      );
      this.users.update((list) =>
        list.map((item) => (item.id === updated.id ? { ...item, is_blocked: updated.is_blocked } : item)),
      );
      this.confirmUser.set(null);
      this.toast.success(
        updated.is_blocked
          ? `Foydalanuvchi #${updated.id} bloklandi.`
          : `Foydalanuvchi #${updated.id} blokdan chiqarildi.`,
      );
    } catch (err) {
      this.modalError.set(extractErrorMessage(err, 'Holatni o‘zgartirib bo‘lmadi.'));
    } finally {
      this.busyId.set(null);
    }
  }
}

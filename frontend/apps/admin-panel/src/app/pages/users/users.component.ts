import { DatePipe } from '@angular/common';
import { Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { AdminUserRow, ApiService, BlockUserResponse, ToastService, TonPipe, UsersPage } from '@shared';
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
                      <p class="font-semibold text-[var(--text-primary)]">{{ user.username || 'Nomsiz' }}</p>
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
                      <span class="pill" [class]="user.is_blocked ? 'pill-danger' : 'pill-emerald'">
                        {{ user.is_blocked ? 'Bloklangan' : 'Faol' }}
                      </span>
                    </td>
                    <td class="is-right">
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
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="9" class="admin-empty">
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
  readonly skeletonWidths = ['40px', '148px', '84px', '76px', '72px', '72px', '86px', '76px', '96px'];

  readonly limit = 20;
  readonly users = signal<AdminUserRow[]>([]);
  readonly total = signal<number>(0);
  readonly offset = signal<number>(0);
  readonly loading = signal<boolean>(false);
  readonly busyId = signal<number | null>(null);
  readonly confirmUser = signal<AdminUserRow | null>(null);
  readonly error = signal<string>('');
  readonly modalError = signal<string>('');

  query = '';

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

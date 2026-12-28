import { DatePipe } from '@angular/common';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  ApproveWithdrawalResponse,
  ItemsResponse,
  RejectWithdrawalRequest,
  ToastService,
  TonPipe,
  WithdrawalRow,
} from '@shared';
import { AdminAuthService } from '../../core/admin-auth.service';
import { copyText, extractErrorMessage, formatShortAddress, formatTon } from '../../core/format';
import { AdminModalComponent } from '../../shared/admin-modal.component';
import { AdminSkeletonRowComponent } from '../../shared/admin-skeleton-row.component';

type WithdrawalTab = 'manual_review' | 'queue' | 'completed' | 'rejected';

const QUEUE_STATUSES = new Set(['pending', 'queued', 'sending']);
const APPROVABLE_STATUSES = new Set(['manual_review', 'queued']);
const ACTIONABLE_STATUSES = new Set(['manual_review', 'pending', 'queued', 'sending']);
const MIN_REJECT_REASON_LEN = 3;
const MAX_REJECT_REASON_LEN = 500;
const PRESET_REJECT_REASONS = [
  "Hamyon manzili noto'g'ri",
  'Xavfsizlik tekshiruvi',
  'Shubhali faollik',
] as const;

@Component({
  selector: 'app-withdrawals',
  standalone: true,
  imports: [DatePipe, FormsModule, TonPipe, AdminModalComponent, AdminSkeletonRowComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Pul yechish (Hot/Cold)</h2>
          <p class="admin-subtitle">
            Hot Hamyondan avtomatik chiqim yuborish, tasdiqlash va qaytarish boshqaruvi
          </p>
        </div>
        <div class="admin-head-actions">
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadWithdrawals()"
            class="admin-btn admin-btn-secondary"
          >
            {{ loading() ? 'Yuklanmoqda...' : 'Yangilash' }}
          </button>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="admin-tabs" role="tablist" aria-label="Pul yechish holatlari">
          @for (tab of tabs; track tab.value) {
            <button
              type="button"
              role="tab"
              [attr.aria-selected]="activeTab() === tab.value"
              class="admin-tab"
              [class.is-active]="activeTab() === tab.value"
              (click)="activeTab.set(tab.value)"
            >
              <span>{{ tab.label }}</span>
              <span
                class="admin-tab-count"
                [class.is-alert]="tab.value === 'manual_review' && tabCount(tab.value) > 0"
              >
                {{ tabCount(tab.value) }}
              </span>
            </button>
          }
        </div>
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
                <th>Miqdor</th>
                <th>TON manzil</th>
                <th>Holat</th>
                <th>Tx Hash</th>
                <th>Sana</th>
                <th class="is-right">Amal</th>
              </tr>
            </thead>
            <tbody>
              @if (loading() && visibleItems().length === 0) {
                @for (row of skeletonRows; track row) {
                  <tr appAdminSkeletonRow [widths]="skeletonWidths"></tr>
                }
              } @else {
                @for (item of visibleItems(); track item.id) {
                  <tr>
                    <td class="admin-mono text-xs text-[var(--text-muted)]">#{{ item.id }}</td>
                    <td>
                      <div class="flex flex-wrap items-center gap-1.5">
                        <p class="font-semibold text-[var(--text-primary)]">{{ item.username || ('Foydalanuvchi #' + item.user_id) }}</p>
                        @if (item.is_test) {
                          <span class="pill pill-gold">SINOV</span>
                        }
                      </div>
                      <p class="admin-mono text-[11px] text-[var(--text-muted)]">UID: {{ item.user_id }}</p>
                    </td>
                    <td class="num font-bold text-[var(--accent-gold)] whitespace-nowrap">
                      {{ item.amount | ton:'grouped' }}
                      <span class="text-[11px] font-semibold text-[var(--text-muted)]">TON</span>
                    </td>
                    <td>
                      <div class="flex items-center gap-2">
                        <span
                          class="admin-mono text-xs text-[var(--text-secondary)]"
                          [title]="item.wallet_address"
                        >
                          {{ shortAddr(item.wallet_address) }}
                        </span>
                        <button
                          type="button"
                          class="admin-copy-btn"
                          [class.is-copied]="copiedKey() === 'addr-' + item.id"
                          (click)="copyValue('addr-' + item.id, item.wallet_address, 'TON manzil nusxalandi.')"
                        >
                          {{ copiedKey() === 'addr-' + item.id ? 'Olindi' : 'Nusxa' }}
                        </button>
                      </div>
                      @if (item.memo) {
                        <p class="mt-0.5 admin-mono text-[11px] text-[var(--text-muted)]">
                          Memo: {{ item.memo }}
                        </p>
                      }
                    </td>
                    <td class="max-w-[240px]">
                      <span class="pill" [class]="statusPillClass(item.status)">
                        {{ statusLabel(item.status) }}
                      </span>
                      @if (statusDetail(item); as detail) {
                        <p class="mt-1 break-words text-[11px] text-[var(--text-muted)]" [title]="detail">
                          {{ detail }}
                        </p>
                      }
                    </td>
                    <td>
                      @if (item.tx_hash) {
                        <div class="flex items-center gap-1.5">
                          <span class="admin-mono text-xs text-[var(--text-secondary)]" [title]="item.tx_hash">
                            {{ shortAddr(item.tx_hash, 6, 6) }}
                          </span>
                          <button
                            type="button"
                            class="admin-copy-btn"
                            [class.is-copied]="copiedKey() === 'tx-' + item.id"
                            (click)="copyValue('tx-' + item.id, item.tx_hash, 'Tx Hash nusxalandi.')"
                          >
                            {{ copiedKey() === 'tx-' + item.id ? 'Olindi' : 'Nusxa' }}
                          </button>
                        </div>
                      } @else {
                        <span class="text-xs text-[var(--text-muted)]">—</span>
                      }
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ item.created_at | date: 'dd.MM.yyyy HH:mm' }}
                    </td>
                    <td class="is-right">
                      @if (isActionable(item.status)) {
                        <div class="inline-flex items-center gap-2">
                          @if (canApprove(item.status)) {
                            <button
                              type="button"
                              [disabled]="busyId() !== null"
                              (click)="openApproveModal(item)"
                              class="admin-btn admin-btn-success-soft admin-btn-sm"
                            >
                              Tasdiqlash
                            </button>
                          }
                          <button
                            type="button"
                            [disabled]="busyId() !== null"
                            (click)="openRejectModal(item)"
                            class="admin-btn admin-btn-danger admin-btn-sm"
                          >
                            Bekor qilish
                          </button>
                        </div>
                      } @else {
                        <span class="text-xs text-[var(--text-muted)]">—</span>
                      }
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="8" class="admin-empty">
                      Bu bo‘limda so‘rovlar topilmadi.
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </div>
      </div>

      <app-admin-modal
        [open]="!!approvingItem()"
        [title]="approvingItem() ? 'Chiqim #' + approvingItem()!.id + ' ni tasdiqlash' : ''"
        subtitle="Hot Hamyondan TON blokcheyniga avtomatik yuborish"
        maxWidth="520px"
        [busy]="busyId() !== null"
        (closed)="closeApproveModal()"
      >
        @if (approvingItem(); as target) {
          <div class="space-y-4">
            @if (modalError()) {
              <div class="admin-alert admin-alert-danger" role="alert">
                <span>{{ modalError() }}</span>
              </div>
            }

            <div class="admin-alert admin-alert-ton text-sm font-semibold">
              <span>{{ target.amount | ton:'grouped' }} TON mablag'ni Hot Hamyondan avtomatik yuborishni tasdiqlaysizmi?</span>
            </div>

            <div class="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-app)] p-4 space-y-2.5 text-sm">
              <div class="flex items-center justify-between gap-3">
                <span class="text-[var(--text-muted)]">Foydalanuvchi</span>
                <span class="font-semibold text-[var(--text-primary)]">{{ target.username || ('UID ' + target.user_id) }}</span>
              </div>
              <div class="flex items-center justify-between gap-3">
                <span class="text-[var(--text-muted)]">Summa</span>
                <span class="font-bold text-[var(--accent-gold)] num">{{ target.amount | ton:'grouped' }} TON</span>
              </div>
              <div class="space-y-1 border-t border-[var(--border-subtle)] pt-2.5">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-xs text-[var(--text-muted)]">Qabul qiluvchi manzil</span>
                  <button
                    type="button"
                    class="admin-copy-btn"
                    [class.is-copied]="copiedKey() === 'modal-addr'"
                    (click)="copyValue('modal-addr', target.wallet_address, 'TON manzil nusxalandi.')"
                  >
                    {{ copiedKey() === 'modal-addr' ? 'Nusxa olindi' : 'Nusxalash' }}
                  </button>
                </div>
                <p class="admin-mono break-all text-xs text-[var(--text-primary)]">{{ target.wallet_address }}</p>
              </div>
              @if (target.memo) {
                <div class="flex items-center justify-between gap-2">
                  <span class="text-xs text-[var(--text-muted)]">Memo</span>
                  <span class="admin-mono text-xs text-[var(--text-primary)]">{{ target.memo }}</span>
                </div>
              }
            </div>

            @if (busyId() === target.id) {
              <div class="admin-alert admin-alert-emerald text-xs" role="status">
                <span class="admin-spinner mt-0.5"></span>
                <span>Server TON tranzaksiyasini Hot Hamyondan avtomatik yubormoqda. Iltimos, oynani yopmang...</span>
              </div>
            }
          </div>
        }

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="busyId() !== null"
            (click)="closeApproveModal()"
            class="admin-btn admin-btn-secondary"
          >
            Yopish
          </button>
          <button
            type="button"
            [disabled]="busyId() !== null"
            (click)="confirmApprove()"
            class="admin-btn admin-btn-primary"
          >
            @if (busyId() !== null) {
              <span class="admin-spinner"></span>
              <span>Yuborilmoqda...</span>
            } @else {
              <span>Tasdiqlash</span>
            }
          </button>
        </div>
      </app-admin-modal>

      <app-admin-modal
        [open]="!!rejectingItem()"
        [title]="rejectingItem() ? 'Chiqim #' + rejectingItem()!.id + ' ni bekor qilish' : ''"
        subtitle="Bekor qilinganda band qilingan mablag‘ foydalanuvchi balansiga atomik qaytariladi"
        maxWidth="520px"
        [busy]="busyId() !== null"
        (closed)="closeRejectModal()"
      >
        @if (rejectingItem(); as target) {
          <form (ngSubmit)="confirmReject()" id="reject-withdrawal-form" class="space-y-4">
            @if (modalError()) {
              <div class="admin-alert admin-alert-danger" role="alert">
                <span>{{ modalError() }}</span>
              </div>
            }

            <div class="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-app)] p-4 flex items-center justify-between gap-3 text-sm">
              <div>
                <p class="font-semibold text-[var(--text-primary)]">{{ target.username || ('UID ' + target.user_id) }}</p>
                <p class="admin-mono text-[11px] text-[var(--text-muted)]">{{ shortAddr(target.wallet_address, 10, 8) }}</p>
              </div>
              <p class="text-base font-bold text-[var(--accent-gold)] num">{{ target.amount | ton:'grouped' }} TON</p>
            </div>

            <div class="space-y-2">
              <span class="admin-label block">Tezkor sabablar</span>
              <div class="flex flex-wrap gap-2">
                @for (preset of presetReasons; track preset) {
                  <button
                    type="button"
                    class="admin-chip"
                    [class.is-active]="rejectReasonInput().trim() === preset"
                    [disabled]="busyId() !== null"
                    (click)="selectPresetReason(preset)"
                  >
                    {{ preset }}
                  </button>
                }
              </div>
            </div>

            <label class="admin-field">
              <div class="flex items-center justify-between">
                <span class="admin-label">Bekor qilish sababi (majburiy)</span>
                <span
                  class="text-[11px] num"
                  [class]="isRejectReasonValid() ? 'text-[var(--text-muted)]' : 'text-[var(--accent-gold)]'"
                >
                  {{ rejectReasonLength() }} / {{ maxRejectReasonLen }}
                </span>
              </div>
              <textarea
                name="reason"
                required
                [attr.maxlength]="maxRejectReasonLen"
                [ngModel]="rejectReasonInput()"
                (ngModelChange)="rejectReasonInput.set($event)"
                placeholder="Bekor qilish sababini kiriting (kamida 3 ta belgi)"
                class="admin-textarea"
              ></textarea>
              @if (rejectReasonLength() < minRejectReasonLen) {
                <span class="admin-hint text-[var(--accent-gold)]">
                  Davom etish uchun kamida 3 ta belgi kiriting.
                </span>
              }
            </label>

            <div class="admin-alert admin-alert-gold text-xs">
              <span>{{ target.amount | ton:'grouped' }} TON foydalanuvchining asosiy balansiga avtomatik qaytariladi.</span>
            </div>
          </form>
        }

        <div modal-actions class="flex items-center gap-2">
          <button
            type="button"
            [disabled]="busyId() !== null"
            (click)="closeRejectModal()"
            class="admin-btn admin-btn-secondary"
          >
            Yopish
          </button>
          <button
            type="submit"
            form="reject-withdrawal-form"
            [disabled]="busyId() !== null || !isRejectReasonValid()"
            class="admin-btn admin-btn-danger"
          >
            @if (busyId() !== null) {
              <span class="admin-spinner"></span>
              <span>Bekor qilinmoqda...</span>
            } @else {
              <span>Bekor qilish va qaytarish</span>
            }
          </button>
        </div>
      </app-admin-modal>
    </section>
  `,
})
export class WithdrawalsComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AdminAuthService);
  private readonly toast = inject(ToastService);

  readonly tabs: { value: WithdrawalTab; label: string }[] = [
    { value: 'manual_review', label: 'Qo‘lda tekshirish' },
    { value: 'queue', label: 'Navbatda' },
    { value: 'completed', label: 'Yuborilgan' },
    { value: 'rejected', label: 'Rad etilgan' },
  ];

  readonly presetReasons = PRESET_REJECT_REASONS;
  readonly minRejectReasonLen = MIN_REJECT_REASON_LEN;
  readonly maxRejectReasonLen = MAX_REJECT_REASON_LEN;
  readonly skeletonRows = [1, 2, 3, 4, 5];
  readonly skeletonWidths = ['44px', '140px', '96px', '150px', '128px', '110px', '118px', '172px'];

  readonly activeTab = signal<WithdrawalTab>('manual_review');
  readonly allItems = signal<WithdrawalRow[]>([]);
  readonly loading = signal<boolean>(false);
  readonly error = signal<string>('');
  readonly modalError = signal<string>('');
  readonly busyId = signal<number | null>(null);
  readonly copiedKey = signal<string | null>(null);

  readonly approvingItem = signal<WithdrawalRow | null>(null);
  readonly rejectingItem = signal<WithdrawalRow | null>(null);
  readonly rejectReasonInput = signal<string>('');

  readonly rejectReasonLength = computed(() => [...this.rejectReasonInput().trim()].length);
  readonly isRejectReasonValid = computed(() => {
    const len = this.rejectReasonLength();
    return len >= MIN_REJECT_REASON_LEN && len <= MAX_REJECT_REASON_LEN;
  });

  readonly visibleItems = computed(() => this.filterByTab(this.activeTab()));

  readonly counts = computed<Record<WithdrawalTab, number>>(() => ({
    manual_review: this.filterByTab('manual_review').length,
    queue: this.filterByTab('queue').length,
    completed: this.filterByTab('completed').length,
    rejected: this.filterByTab('rejected').length,
  }));

  ngOnInit(): void {
    void this.loadWithdrawals();
  }

  tabCount(tab: WithdrawalTab): number {
    return this.counts()[tab];
  }

  shortAddr(value: string, head = 8, tail = 6): string {
    return formatShortAddress(value, head, tail);
  }

  canApprove(status: string): boolean {
    return APPROVABLE_STATUSES.has(status);
  }

  isActionable(status: string): boolean {
    return ACTIONABLE_STATUSES.has(status);
  }

  statusDetail(item: WithdrawalRow): string {
    return item.rejection_reason?.trim() || item.error_message?.trim() || '';
  }

  statusLabel(status: string): string {
    switch (status) {
      case 'manual_review':
        return 'Qo‘lda tekshirish';
      case 'pending':
        return 'Kutilmoqda';
      case 'queued':
        return 'Navbatda';
      case 'sending':
        return 'Yuborilmoqda';
      case 'completed':
        return 'Yuborilgan';
      case 'rejected':
        return 'Rad etilgan';
      default:
        return status;
    }
  }

  statusPillClass(status: string): string {
    switch (status) {
      case 'manual_review':
        return 'pill-gold';
      case 'pending':
      case 'queued':
      case 'sending':
        return 'pill-ton';
      case 'completed':
        return 'pill-emerald';
      case 'rejected':
        return 'pill-danger';
      default:
        return 'pill-muted';
    }
  }

  selectPresetReason(preset: string): void {
    this.rejectReasonInput.set(preset);
    this.modalError.set('');
  }

  async copyValue(key: string, value: string, successText: string): Promise<void> {
    const ok = await copyText(value);
    if (!ok) {
      this.toast.error('Nusxa olib bo‘lmadi.');
      return;
    }
    this.copiedKey.set(key);
    this.toast.success(successText);
    setTimeout(() => {
      if (this.copiedKey() === key) {
        this.copiedKey.set(null);
      }
    }, 1600);
  }

  async loadWithdrawals(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(this.api.get<ItemsResponse<WithdrawalRow>>('/api/admin/withdrawals'));
      const items = res.items ?? [];
      this.allItems.set(items);
      const manualCount = items.filter((item) => item.status === 'manual_review').length;
      this.auth.manualReviewCount.set(manualCount);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Pul yechish so‘rovlarini yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  openApproveModal(item: WithdrawalRow): void {
    this.modalError.set('');
    this.approvingItem.set(item);
  }

  closeApproveModal(): void {
    if (this.busyId() !== null) {
      return;
    }
    this.approvingItem.set(null);
    this.modalError.set('');
  }

  openRejectModal(item: WithdrawalRow): void {
    this.rejectReasonInput.set('');
    this.modalError.set('');
    this.rejectingItem.set(item);
  }

  closeRejectModal(): void {
    if (this.busyId() !== null) {
      return;
    }
    this.rejectingItem.set(null);
    this.rejectReasonInput.set('');
    this.modalError.set('');
  }

  async confirmApprove(): Promise<void> {
    const target = this.approvingItem();
    if (!target || this.busyId() !== null) {
      return;
    }

    this.modalError.set('');
    this.busyId.set(target.id);
    try {
      const res = await firstValueFrom(
        this.api.post<ApproveWithdrawalResponse>(`/api/admin/withdrawals/${target.id}/approve`, {}),
      );
      this.approvingItem.set(null);
      const txHash = res?.tx_hash?.trim();
      const message = txHash
        ? `Chiqim #${target.id} muvaffaqiyatli yuborildi! Tx: ${txHash}`
        : `Chiqim #${target.id} muvaffaqiyatli yuborildi.`;
      this.toast.success(message, 8000);
      await this.loadWithdrawals();
    } catch (err) {
      this.modalError.set(extractErrorMessage(err, 'TON tranzaksiyasini yuborishda xatolik yuz berdi.'));
      await this.loadWithdrawals();
    } finally {
      this.busyId.set(null);
    }
  }

  async confirmReject(): Promise<void> {
    const target = this.rejectingItem();
    if (!target || this.busyId() !== null) {
      return;
    }
    const reason = this.rejectReasonInput().trim();
    const len = [...reason].length;
    if (len < MIN_REJECT_REASON_LEN) {
      this.modalError.set("Rad etish sababi kamida 3 ta belgidan iborat bo'lishi kerak.");
      return;
    }
    if (len > MAX_REJECT_REASON_LEN) {
      this.modalError.set('Rad etish sababi 500 belgidan oshmasligi kerak.');
      return;
    }

    this.modalError.set('');
    this.busyId.set(target.id);
    try {
      const payload: RejectWithdrawalRequest = { reason };
      await firstValueFrom(this.api.post(`/api/admin/withdrawals/${target.id}/reject`, payload));
      this.rejectingItem.set(null);
      this.rejectReasonInput.set('');
      this.toast.success(
        `Chiqim #${target.id} bekor qilindi va ${formatTon(target.amount)} TON balansga qaytarildi.`,
      );
      await this.loadWithdrawals();
    } catch (err) {
      this.modalError.set(extractErrorMessage(err, 'Bekor qilishda xatolik yuz berdi.'));
    } finally {
      this.busyId.set(null);
    }
  }

  private filterByTab(tab: WithdrawalTab): WithdrawalRow[] {
    const items = this.allItems();
    switch (tab) {
      case 'manual_review':
        return items.filter((item) => item.status === 'manual_review');
      case 'queue':
        return items.filter((item) => QUEUE_STATUSES.has(item.status));
      case 'completed':
        return items.filter((item) => item.status === 'completed');
      case 'rejected':
        return items.filter((item) => item.status === 'rejected');
    }
  }
}

import { Component, EventEmitter, Output, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  ResetSystemDataRequest,
  ResetSystemDataResponse,
  ToastService,
} from '@shared';
import { AdminAuthService } from '../core/admin-auth.service';
import { extractErrorMessage } from '../core/format';
import { AdminModalComponent } from './admin-modal.component';

const RESET_CONFIRM_PHRASE = 'RESET_CLUB';

@Component({
  selector: 'app-admin-reset-card',
  standalone: true,
  imports: [FormsModule, AdminModalComponent],
  template: `
    <div class="admin-panel border border-[var(--accent-danger-border)]">
      <div class="admin-panel-head">
        <div>
          <h3 class="admin-panel-title text-[#FCA5A5]">Xavfli hudud: Bazani 0 ga tushirish</h3>
          <p class="admin-panel-desc">
            O‘yinlar tarixi, poker qo‘llari, tranzaksiyalar, bot moliyaviy jurnali, bot pool holati va sinov akkaunt balanslari tozalanadi. Admin akkauntlar, sozlamalar, 100 ta bot va foydalanuvchi akkauntlari saqlanadi.
          </p>
        </div>
        <button
          type="button"
          class="admin-btn admin-btn-danger"
          (click)="openModal()"
        >
          Barcha statistika va test ma'lumotlarni 0 ga tushirish
        </button>
      </div>
    </div>

    <app-admin-modal
      [open]="modalOpen()"
      title="Bazani 0 ga tushirish (Reset)"
      subtitle="Ushbu amal operatsion tarix va test yozuvlarini butunlay o‘chiradi"
      maxWidth="500px"
      [busy]="busy()"
      (closed)="closeModal()"
    >
      <form id="resetClubForm" (ngSubmit)="submitReset()" class="space-y-4 text-sm">
        @if (modalError()) {
          <div class="admin-alert admin-alert-danger" role="alert">
            <span>{{ modalError() }}</span>
          </div>
        }

        <div class="admin-alert admin-alert-danger text-xs">
          <span>
            Tozalanadi: 1v1 va poker tarixi, tranzaksiyalar, bot jurnali, anti-shark tarixi,
            bot pool holati (0 ga) va barcha sinov akkaunt balanslari.
          </span>
        </div>

        <div class="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-inset)] px-3.5 py-2.5 text-xs text-[var(--text-secondary)]">
          Saqlanib qoladi: Admin hisoblar, tizim sozlamalari, 100 ta bot va haqiqiy foydalanuvchi akkauntlari.
        </div>

        <label class="admin-field">
          <span class="admin-label">
            Tasdiqlash uchun <strong class="admin-mono text-[#FCA5A5]">RESET_CLUB</strong> matnini kiriting
          </span>
          <input
            type="text"
            name="confirmPhrase"
            autocomplete="off"
            [(ngModel)]="confirmText"
            placeholder="RESET_CLUB"
            class="admin-input admin-mono"
          />
        </label>

        <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-inset)] px-3.5 py-2.5 text-xs text-[var(--text-primary)]">
          <input
            type="checkbox"
            name="resetRealBalances"
            [(ngModel)]="resetRealBalances"
            class="h-4 w-4 accent-[var(--accent-danger)]"
          />
          <span>Foydalanuvchi balanslarini ham 0 qilish</span>
        </label>
      </form>

      <div modal-actions class="flex items-center gap-2">
        <button
          type="button"
          [disabled]="busy()"
          (click)="closeModal()"
          class="admin-btn admin-btn-secondary"
        >
          Bekor qilish
        </button>
        <button
          type="submit"
          form="resetClubForm"
          [disabled]="busy() || !isConfirmValid()"
          class="admin-btn admin-btn-danger"
        >
          {{ busy() ? 'Tozalanmoqda...' : 'Bazani 0 ga tushirish' }}
        </button>
      </div>
    </app-admin-modal>
  `,
})
export class AdminResetCardComponent {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AdminAuthService);
  private readonly toast = inject(ToastService);

  @Output() resetCompleted = new EventEmitter<void>();

  readonly modalOpen = signal<boolean>(false);
  readonly busy = signal<boolean>(false);
  readonly modalError = signal<string>('');

  confirmText = '';
  resetRealBalances = false;

  isConfirmValid(): boolean {
    return this.confirmText.trim() === RESET_CONFIRM_PHRASE;
  }

  openModal(): void {
    this.confirmText = '';
    this.resetRealBalances = false;
    this.modalError.set('');
    this.modalOpen.set(true);
  }

  closeModal(): void {
    if (this.busy()) {
      return;
    }
    this.modalError.set('');
    this.modalOpen.set(false);
  }

  async submitReset(): Promise<void> {
    if (!this.isConfirmValid() || this.busy()) {
      this.modalError.set("Tasdiqlash matni RESET_CLUB bo'lishi kerak.");
      return;
    }

    this.modalError.set('');
    this.busy.set(true);
    try {
      const payload: ResetSystemDataRequest = {
        confirm: RESET_CONFIRM_PHRASE,
        reset_real_balances: this.resetRealBalances,
      };
      await firstValueFrom(
        this.api.post<ResetSystemDataResponse>('/api/admin/system/reset-data', payload),
      );
      this.modalOpen.set(false);
      this.confirmText = '';
      this.resetRealBalances = false;
      this.auth.manualReviewCount.set(0);
      this.toast.success("Barcha statistika va test ma'lumotlari 0 ga tushirildi.");
      this.resetCompleted.emit();
    } catch (err) {
      this.modalError.set(extractErrorMessage(err, "Bazani 0 ga tushirishda xatolik yuz berdi."));
    } finally {
      this.busy.set(false);
    }
  }
}

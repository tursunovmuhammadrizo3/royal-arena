import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { AdminAuthService } from '../../core/admin-auth.service';
import { extractErrorMessage } from '../../core/format';

@Component({
  selector: 'app-login',
  standalone: true,
  imports: [FormsModule],
  template: `
    <main class="flex min-h-screen items-center justify-center bg-[var(--bg-app)] p-6 text-[var(--text-primary)]">
      <div class="w-full max-w-[420px] space-y-6">
        <div class="flex flex-col items-center text-center">
          <div class="flex h-12 w-12 items-center justify-center rounded-2xl border border-[var(--accent-ton-border)] bg-[var(--accent-ton-bg)] text-[#60A5FA]">
            <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round">
              <path d="M12 20.5 4.8 8.4C4.2 7.4 4.9 6 6.1 6h11.8c1.2 0 1.9 1.4 1.3 2.4L12 20.5Z" />
              <path d="M12 6v14.5" stroke-width="1.8" />
            </svg>
          </div>
          <p class="mt-4 text-[11px] font-semibold uppercase tracking-[0.16em] text-[#60A5FA]">
            Royal Arena
          </p>
          <h1 class="mt-1 text-2xl font-bold tracking-tight text-[var(--text-primary)]">
            Admin kirish
          </h1>
          <p class="mt-1.5 text-sm text-[var(--text-secondary)]">
            Boshqaruv paneliga kirish uchun administrator ma’lumotlarini kiriting
          </p>
        </div>

        <div class="admin-panel-elevated p-6 sm:p-7 space-y-5">
          @if (error()) {
            <div class="admin-alert admin-alert-danger" role="alert">
              <svg class="mt-0.5 shrink-0" viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="10" cy="10" r="7.5" />
                <path d="M10 6.5v4M10 13.5h.01" />
              </svg>
              <span>{{ error() }}</span>
            </div>
          }

          <form (ngSubmit)="submit()" class="space-y-4">
            <label class="admin-field">
              <span class="admin-label">Email manzil</span>
              <input
                type="email"
                name="email"
                autocomplete="username"
                required
                [(ngModel)]="email"
                placeholder="admin@platform.uz"
                class="admin-input"
              />
            </label>

            <label class="admin-field">
              <span class="admin-label">Parol</span>
              <div class="relative flex items-center">
                <input
                  [type]="showPassword() ? 'text' : 'password'"
                  name="password"
                  autocomplete="current-password"
                  required
                  [(ngModel)]="password"
                  placeholder="Parolni kiriting"
                  class="admin-input pr-11"
                />
                <button
                  type="button"
                  class="absolute right-2 flex h-8 w-8 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
                  [attr.aria-label]="showPassword() ? 'Parolni yashirish' : 'Parolni ko‘rsatish'"
                  (click)="showPassword.set(!showPassword())"
                >
                  @if (showPassword()) {
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                      <path d="M17.9 17.9A10.6 10.6 0 0 1 12 20C6 20 2.5 14.5 2.5 12c0-1.2 1-3.2 2.8-5" />
                      <path d="M9.9 4.2A10 10 0 0 1 12 4c6 0 9.5 5.5 9.5 8 0 .9-.5 2.2-1.4 3.5" />
                      <path d="m3 3 18 18" />
                    </svg>
                  } @else {
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                      <path d="M2.5 12S6 5 12 5s9.5 7 9.5 7-3.5 7-9.5 7-9.5-7-9.5-7Z" />
                      <circle cx="12" cy="12" r="3" />
                    </svg>
                  }
                </button>
              </div>
            </label>

            <button
              type="submit"
              [disabled]="submitting()"
              class="admin-btn admin-btn-primary mt-2 min-h-[42px] w-full"
            >
              {{ submitting() ? 'Tekshirilmoqda...' : 'Kirish' }}
            </button>
          </form>
        </div>

        <p class="text-center text-xs text-[var(--text-muted)]">
          Xavfsizlik sababli sessiya muddati tugaganda tizimdan avtomatik chiqiladi.
        </p>
      </div>
    </main>
  `,
})
export class LoginComponent {
  private readonly auth = inject(AdminAuthService);
  private readonly router = inject(Router);

  email = '';
  password = '';
  readonly showPassword = signal<boolean>(false);
  readonly submitting = signal<boolean>(false);
  readonly error = signal<string>('');

  constructor() {
    if (this.auth.isAuthenticated()) {
      void this.router.navigate(['/dashboard']);
    }
  }

  async submit(): Promise<void> {
    this.error.set('');
    if (!this.email.trim() || !this.password) {
      this.error.set('Email va parolni kiriting.');
      return;
    }

    this.submitting.set(true);
    try {
      await this.auth.login(this.email.trim(), this.password);
      await this.router.navigate(['/dashboard']);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Email yoki parol noto‘g‘ri.'));
    } finally {
      this.submitting.set(false);
    }
  }
}

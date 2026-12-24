import { Component, OnInit, inject, signal } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { ApiService, DashboardStats, UserAvatarComponent } from '@shared';
import { AdminAuthService, formatRoleLabel } from '../core/admin-auth.service';

@Component({
  selector: 'app-admin-shell',
  standalone: true,
  imports: [RouterOutlet, RouterLink, RouterLinkActive, UserAvatarComponent],
  template: `
    <div class="flex min-h-screen bg-[var(--bg-app)] text-[var(--text-primary)]">
      @if (mobileMenuOpen()) {
        <div
          class="fixed inset-0 z-40 bg-black/60 lg:hidden"
          (click)="mobileMenuOpen.set(false)"
        ></div>
      }

      <aside
        class="fixed inset-y-0 left-0 z-50 flex w-[240px] shrink-0 flex-col border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] transition-transform duration-200 lg:translate-x-0"
        [class.translate-x-0]="mobileMenuOpen()"
        [class.-translate-x-full]="!mobileMenuOpen()"
      >
        <div class="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
          <a routerLink="/dashboard" class="flex items-center gap-3" (click)="mobileMenuOpen.set(false)">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-[var(--accent-ton-border)] bg-[var(--accent-ton-bg)] text-[#60A5FA]">
              <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round">
                <path d="M12 20.5 4.8 8.4C4.2 7.4 4.9 6 6.1 6h11.8c1.2 0 1.9 1.4 1.3 2.4L12 20.5Z" />
                <path d="M12 6v14.5" stroke-width="1.8" />
              </svg>
            </div>
            <div class="min-w-0">
              <p class="truncate text-sm font-bold tracking-tight text-[var(--text-primary)]">Duel Club</p>
              <p class="truncate text-[11px] font-medium text-[var(--text-muted)]">Admin panel</p>
            </div>
          </a>
        </div>

        <nav class="flex-1 space-y-1 overflow-y-auto px-3 py-4" aria-label="Asosiy boshqaruv menyusi">
          <a
            routerLink="/dashboard"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <rect x="3" y="3" width="7" height="7" rx="1.6" />
              <rect x="14" y="3" width="7" height="7" rx="1.6" />
              <rect x="3" y="14" width="7" height="7" rx="1.6" />
              <rect x="14" y="14" width="7" height="7" rx="1.6" />
            </svg>
            <span class="truncate">Dashboard</span>
          </a>

          <a
            routerLink="/poker-tables"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <rect x="2.5" y="6" width="19" height="12" rx="6" />
              <rect x="6" y="9.2" width="12" height="5.6" rx="2.8" />
            </svg>
            <span class="truncate">Poker Stollari</span>
          </a>

          <a
            routerLink="/settings"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0" />
              <circle cx="16" cy="6" r="2" />
              <circle cx="10" cy="12" r="2" />
              <circle cx="18" cy="18" r="2" />
            </svg>
            <span class="truncate">Sozlamalar va O‘yinlar</span>
          </a>

          <a
            routerLink="/tournaments"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <path d="M8 21h8M12 17v4M7 4h10v4a5 5 0 0 1-10 0V4Z" />
              <path d="M7 6H4v1a3 3 0 0 0 3 3M17 6h3v1a3 3 0 0 1-3 3" />
            </svg>
            <span class="truncate">Turnirlar</span>
          </a>

          <a
            routerLink="/withdrawals"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <rect x="3" y="6" width="18" height="13" rx="2" />
              <path d="M3 10h18M16 14h2" />
            </svg>
            <span class="min-w-0 flex-1 truncate">Pul yechish (Hot/Cold)</span>
            @if (auth.manualReviewCount() > 0) {
              <span class="shrink-0 rounded-full bg-[var(--accent-gold-bg)] px-1.5 py-0.5 text-[10px] font-bold text-[var(--accent-gold)] num">
                {{ auth.manualReviewCount() }}
              </span>
            }
          </a>

          <a
            routerLink="/users"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="9.5" cy="8" r="3.5" />
              <path d="M3.5 19.5a6 6 0 0 1 12 0" />
              <path d="M16.5 6.8a3 3 0 0 1 0 5.4M18 19.5a4.8 4.8 0 0 0-2.4-4.1" />
            </svg>
            <span class="truncate">Foydalanuvchilar</span>
          </a>

          <a
            routerLink="/bots"
            routerLinkActive="nav-active"
            class="nav-link"
            (click)="mobileMenuOpen.set(false)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
              <rect x="4" y="7" width="16" height="12" rx="3" />
              <path d="M12 3v4M9 12h.01M15 12h.01M9.5 15.5h5" />
            </svg>
            <span class="truncate">Bot Tizimi</span>
          </a>
        </nav>

        <div class="border-t border-[var(--border-subtle)] p-3 space-y-3">
          @if (auth.admin(); as admin) {
            <div class="flex items-center gap-2.5 rounded-xl bg-[var(--bg-inset)] px-2.5 py-2">
              <app-user-avatar [userId]="admin.id" [name]="admin.username || admin.email" [elo]="1500" [size]="34" />
              <div class="min-w-0">
                <p class="truncate text-xs font-semibold text-[var(--text-primary)]" [title]="admin.email">
                  {{ admin.email }}
                </p>
                <p class="truncate text-[11px] text-[var(--text-muted)]">{{ roleLabel(admin.role) }}</p>
              </div>
            </div>
          }
          <button
            type="button"
            (click)="auth.logout()"
            class="admin-btn admin-btn-danger w-full"
          >
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
              <path d="m16 17 5-5-5-5M21 12H9" />
            </svg>
            <span>Chiqish</span>
          </button>
        </div>
      </aside>

      <div class="flex min-w-0 flex-1 flex-col lg:pl-[240px]">
        <header class="sticky top-0 z-30 flex h-14 items-center justify-between bg-[var(--header-glass)] px-4 backdrop-blur-md lg:hidden">
          <button
            type="button"
            class="admin-btn admin-btn-secondary admin-btn-sm"
            aria-label="Menyuni ochish"
            (click)="mobileMenuOpen.set(true)"
          >
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
              <path d="M4 7h16M4 12h16M4 17h16" />
            </svg>
            <span>Menyu</span>
          </button>
          <span class="text-sm font-bold text-[var(--text-primary)]">Duel Club</span>
          <span class="w-16"></span>
        </header>

        <main class="min-w-0 flex-1 px-5 py-6 sm:px-7 lg:px-8 lg:py-7">
          <div class="mx-auto max-w-[1320px]">
            <router-outlet />
          </div>
        </main>
      </div>
    </div>
  `,
  styles: `
    .nav-link {
      position: relative;
      display: flex;
      align-items: center;
      gap: 10px;
      min-height: 40px;
      padding: 0 12px;
      border-radius: 10px;
      border: 1px solid transparent;
      color: var(--text-secondary);
      font-size: 13px;
      font-weight: 500;
      text-decoration: none;
      transition: background-color 150ms var(--ease-tactile), color 150ms var(--ease-tactile), border-color 150ms var(--ease-tactile);
    }

    .nav-link:hover {
      background-color: var(--bg-hover);
      color: var(--text-primary);
    }

    .nav-active {
      background-color: var(--accent-emerald-bg);
      border-color: var(--accent-emerald-border);
      color: var(--accent-emerald);
      font-weight: 600;
    }

    .nav-active::before {
      content: '';
      position: absolute;
      left: -1px;
      top: 9px;
      bottom: 9px;
      width: 3px;
      border-radius: 0 3px 3px 0;
      background-color: var(--accent-emerald);
    }
  `,
})
export class AdminShellComponent implements OnInit {
  private readonly api = inject(ApiService);
  readonly auth = inject(AdminAuthService);
  readonly mobileMenuOpen = signal<boolean>(false);

  ngOnInit(): void {
    void this.syncBadgeCount();
  }

  roleLabel(role: string | undefined): string {
    return formatRoleLabel(role);
  }

  private async syncBadgeCount(): Promise<void> {
    try {
      const stats = await firstValueFrom(this.api.get<DashboardStats>('/api/admin/dashboard'));
      this.auth.manualReviewCount.set(stats.pending_manual_withdrawals ?? 0);
    } catch {
      return;
    }
  }
}

import { Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { AdminLoginResponse, AdminProfile, ApiService, GameCode } from '@shared';

const ADMIN_PROFILE_KEY = 'admin_profile_meta';

export const GAME_LABELS: Record<GameCode, string> = {
  checkers: 'Shashka',
  bura: 'Bura',
  chess: 'Shaxmat',
  poker: 'Poker',
};

export const GAME_OPTIONS: { code: GameCode; label: string }[] = [
  { code: 'checkers', label: 'Shashka' },
  { code: 'bura', label: 'Bura' },
  { code: 'chess', label: 'Shaxmat' },
  { code: 'poker', label: 'Poker' },
];

export function formatRoleLabel(role: string | undefined): string {
  switch ((role ?? '').toLowerCase()) {
    case 'admin':
      return 'Administrator';
    case 'player':
      return 'O‘yinchi';
    default:
      return role || '—';
  }
}

@Injectable({ providedIn: 'root' })
export class AdminAuthService {
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);

  readonly admin = signal<AdminProfile | null>(this.readStoredProfile());
  readonly tokenPresent = signal<boolean>(!!this.api.getToken());
  readonly isAuthenticated = computed(() => this.tokenPresent());
  readonly manualReviewCount = signal<number>(0);

  async login(email: string, password: string): Promise<void> {
    const response = await firstValueFrom(
      this.api.post<AdminLoginResponse>('/api/admin/auth/login', { email, password }),
    );
    this.api.setToken(response.token);
    this.admin.set(response.admin);
    this.tokenPresent.set(true);
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(ADMIN_PROFILE_KEY, JSON.stringify(response.admin));
    }
  }

  logout(): void {
    this.api.clearToken();
    this.admin.set(null);
    this.tokenPresent.set(false);
    this.manualReviewCount.set(0);
    if (typeof localStorage !== 'undefined') {
      localStorage.removeItem(ADMIN_PROFILE_KEY);
    }
    void this.router.navigate(['/login']);
  }

  private readStoredProfile(): AdminProfile | null {
    if (typeof localStorage === 'undefined') {
      return null;
    }
    const raw = localStorage.getItem(ADMIN_PROFILE_KEY);
    if (!raw) {
      return null;
    }
    try {
      return JSON.parse(raw) as AdminProfile;
    } catch {
      return null;
    }
  }
}

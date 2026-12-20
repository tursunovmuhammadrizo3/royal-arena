import { Injectable, signal } from '@angular/core';
import type { AppTheme } from '../models/domain.models';

export interface ThemeOption {
  id: AppTheme;
  labelKey: string;
  canvas: string;
  surface: string;
  primary: string;
  accent: string;
}

export const THEME_OPTIONS: readonly ThemeOption[] = [
  {
    id: 'royal_stake',
    labelKey: 'theme.royal_stake',
    canvas: '#0D1520',
    surface: '#162231',
    primary: '#00E701',
    accent: '#7C3AED',
  },
  {
    id: 'stake_ocean',
    labelKey: 'theme.stake_ocean',
    canvas: '#0F212E',
    surface: '#1A2C38',
    primary: '#00E701',
    accent: '#1475E1',
  },
  {
    id: 'roobet_midnight',
    labelKey: 'theme.roobet_midnight',
    canvas: '#141024',
    surface: '#1F1836',
    primary: '#F5B700',
    accent: '#7C3AED',
  },
];

const THEME_STORAGE_KEY = 'pvp_theme';
const ALLOWED_THEMES: readonly AppTheme[] = ['royal_stake', 'stake_ocean', 'roobet_midnight'];

function isAppTheme(value: string | null | undefined): value is AppTheme {
  return !!value && (ALLOWED_THEMES as readonly string[]).includes(value);
}

@Injectable({ providedIn: 'root' })
export class ThemeService {
  readonly theme = signal<AppTheme>(this.readInitialTheme());
  readonly options = THEME_OPTIONS;

  constructor() {
    this.applyToDocument(this.theme());
  }

  setTheme(next: AppTheme, persist?: (theme: AppTheme) => void): void {
    if (!isAppTheme(next)) {
      return;
    }
    this.theme.set(next);
    this.applyToDocument(next);
    this.saveToStorage(next);
    if (persist) {
      persist(next);
    }
  }

  syncFromProfile(raw: string | undefined | null): void {
    if (isAppTheme(raw) && raw !== this.theme()) {
      this.theme.set(raw);
      this.applyToDocument(raw);
      this.saveToStorage(raw);
    }
  }

  private readInitialTheme(): AppTheme {
    try {
      const saved = localStorage.getItem(THEME_STORAGE_KEY);
      if (isAppTheme(saved)) {
        return saved;
      }
    } catch {
      return 'royal_stake';
    }
    return 'royal_stake';
  }

  private saveToStorage(theme: AppTheme): void {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      return;
    }
  }

  private applyToDocument(theme: AppTheme): void {
    if (typeof document === 'undefined') {
      return;
    }
    document.documentElement.setAttribute('data-theme', theme);
    const meta = document.querySelector('meta[name="theme-color"]');
    const option = THEME_OPTIONS.find((item) => item.id === theme);
    if (meta && option) {
      meta.setAttribute('content', option.canvas);
    }
  }
}

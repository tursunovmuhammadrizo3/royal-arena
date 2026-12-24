import { Injectable, signal } from '@angular/core';
import type { AppLang } from '../models/domain.models';
import { EN_DICT } from './en';
import { LANG_OPTIONS, type TranslationDict, type TranslationParams } from './i18n.types';
import { RU_DICT } from './ru';
import { UZ_DICT } from './uz';

const LANG_STORAGE_KEY = 'pvp_lang';
const ALLOWED_LANGS: readonly AppLang[] = ['uz', 'ru', 'en'];

const DICTS: Record<AppLang, TranslationDict> = {
  uz: UZ_DICT,
  ru: RU_DICT,
  en: EN_DICT,
};

function isAppLang(value: string | null | undefined): value is AppLang {
  return !!value && (ALLOWED_LANGS as readonly string[]).includes(value);
}

function pluralRu(count: number, one: string, few: string, many: string): string {
  const n = Math.abs(Math.trunc(count));
  const mod100 = n % 100;
  const mod10 = mod100 % 10;
  if (mod100 >= 11 && mod100 <= 14) {
    return `${count} ${many}`;
  }
  if (mod10 === 1) {
    return `${count} ${one}`;
  }
  if (mod10 >= 2 && mod10 <= 4) {
    return `${count} ${few}`;
  }
  return `${count} ${many}`;
}

@Injectable({ providedIn: 'root' })
export class TranslateService {
  readonly lang = signal<AppLang>(this.readInitialLang());
  readonly options = LANG_OPTIONS;

  constructor() {
    this.applyHtmlLang(this.lang());
  }

  setLang(next: AppLang, persist?: (lang: AppLang) => void): void {
    if (!isAppLang(next)) {
      return;
    }
    this.lang.set(next);
    this.applyHtmlLang(next);
    this.saveToStorage(next);
    if (persist) {
      persist(next);
    }
  }

  syncFromProfile(raw: string | undefined | null): void {
    if (isAppLang(raw) && raw !== this.lang()) {
      this.lang.set(raw);
      this.applyHtmlLang(raw);
      this.saveToStorage(raw);
    }
  }

  t(key: string, params?: TranslationParams): string {
    if (params && params['count'] !== undefined) {
      const count = Number(params['count']);
      if (Number.isFinite(count) && this.lang() === 'ru') {
        if (key === 'lobby.tables_count') {
          return pluralRu(count, 'стол', 'стола', 'столов');
        }
        if (key === 'lobby.players_count') {
          return pluralRu(count, 'игрок', 'игрока', 'игроков');
        }
      }
      if (Number.isFinite(count) && this.lang() === 'en') {
        if (key === 'lobby.tables_count') {
          return count === 1 ? '1 table' : `${count} tables`;
        }
        if (key === 'lobby.players_count') {
          return count === 1 ? '1 player' : `${count} players`;
        }
      }
    }
    const active = DICTS[this.lang()] ?? RU_DICT;
    const raw = active[key] ?? RU_DICT[key] ?? UZ_DICT[key] ?? key;
    if (!params) {
      return raw;
    }
    return raw.replace(/\{\{(\w+)\}\}/g, (_, name: string) => {
      const value = params[name];
      return value === undefined || value === null ? '' : String(value);
    });
  }

  private readInitialLang(): AppLang {
    try {
      const saved = localStorage.getItem(LANG_STORAGE_KEY);
      if (isAppLang(saved)) {
        return saved;
      }
    } catch {
      return 'ru';
    }
    return 'ru';
  }

  private saveToStorage(lang: AppLang): void {
    try {
      localStorage.setItem(LANG_STORAGE_KEY, lang);
    } catch {
      return;
    }
  }

  private applyHtmlLang(lang: AppLang): void {
    if (typeof document !== 'undefined') {
      document.documentElement.setAttribute('lang', lang);
    }
  }
}

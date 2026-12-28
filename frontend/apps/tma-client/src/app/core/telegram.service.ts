import { Injectable, signal } from '@angular/core';

export type HapticKind = 'light' | 'medium' | 'success' | 'error';

export interface TelegramWebAppUser {
  id: number;
  username?: string;
  first_name?: string;
  last_name?: string;
  photo_url?: string;
}

interface TelegramHapticFeedback {
  impactOccurred?(style: 'light' | 'medium' | 'heavy' | 'rigid' | 'soft'): void;
  notificationOccurred?(type: 'error' | 'success' | 'warning'): void;
}

export interface TelegramStoryWidgetLink {
  url: string;
  name?: string;
}

export interface TelegramShareStoryParams {
  text?: string;
  widget_link?: TelegramStoryWidgetLink;
}

export type TelegramInlineChatType = 'users' | 'bots' | 'groups' | 'channels';

export interface TelegramWebApp {
  initData: string;
  initDataUnsafe?: {
    user?: TelegramWebAppUser;
    start_param?: string;
  };
  HapticFeedback?: TelegramHapticFeedback;
  ready(): void;
  expand(): void;
  setHeaderColor?(color: string): void;
  setBackgroundColor?(color: string): void;
  enableClosingConfirmation?(): void;
  disableClosingConfirmation?(): void;
  openTelegramLink?(url: string): void;
  openLink?(url: string): void;
  shareToStory?(mediaUrl: string, params?: TelegramShareStoryParams): void;
  switchInlineQuery?(query: string, chooseChatTypes?: TelegramInlineChatType[]): void;
}

declare global {
  interface Window {
    Telegram?: {
      WebApp?: TelegramWebApp;
    };
  }
}

const APP_BG_COLOR = '#0B1721';
const HAPTICS_STORAGE_KEY = 'tma_haptics_enabled';

export function getTelegramWebApp(): TelegramWebApp | null {
  if (typeof window === 'undefined') {
    return null;
  }
  return window.Telegram?.WebApp ?? null;
}

@Injectable({ providedIn: 'root' })
export class TelegramService {
  readonly hapticsEnabled = signal<boolean>(this.readHapticsPreference());

  get webApp(): TelegramWebApp | null {
    return getTelegramWebApp();
  }

  get initData(): string {
    return this.webApp?.initData?.trim() ?? '';
  }

  get isInsideTelegram(): boolean {
    return this.initData.length > 0;
  }

  get user(): TelegramWebAppUser | null {
    return this.webApp?.initDataUnsafe?.user ?? null;
  }

  get startParam(): string {
    const nativeParam = this.webApp?.initDataUnsafe?.start_param?.trim() ?? '';
    if (nativeParam) {
      return nativeParam;
    }
    if (typeof window === 'undefined') {
      return '';
    }
    const params = new URLSearchParams(window.location.search);
    return (params.get('tgWebAppStartParam') ?? params.get('startapp') ?? '').trim();
  }

  init(): void {
    const app = this.webApp;
    if (!app) {
      return;
    }
    this.safeCall(() => app.ready());
    this.safeCall(() => app.expand());
    this.safeCall(() => app.setHeaderColor?.(APP_BG_COLOR));
    this.safeCall(() => app.setBackgroundColor?.(APP_BG_COLOR));
  }

  setHapticsEnabled(enabled: boolean): void {
    this.hapticsEnabled.set(enabled);
    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(HAPTICS_STORAGE_KEY, enabled ? '1' : '0');
      } catch {
        return;
      }
    }
  }

  haptic(kind: HapticKind): void {
    if (!this.hapticsEnabled()) {
      return;
    }
    const feedback = this.webApp?.HapticFeedback;
    if (!feedback) {
      return;
    }
    if (kind === 'light' || kind === 'medium') {
      this.safeCall(() => feedback.impactOccurred?.(kind));
      return;
    }
    this.safeCall(() => feedback.notificationOccurred?.(kind));
  }

  enableClosingConfirmation(enabled: boolean): void {
    const app = this.webApp;
    if (!app) {
      return;
    }
    if (enabled) {
      this.safeCall(() => app.enableClosingConfirmation?.());
      return;
    }
    this.safeCall(() => app.disableClosingConfirmation?.());
  }

  shareLink(url: string, text = ''): void {
    const shareUrl = `https://t.me/share/url?url=${encodeURIComponent(url)}&text=${encodeURIComponent(text)}`;
    this.openTelegramLink(shareUrl);
  }

  shareToStory(
    mediaUrl: string,
    botLink: string,
    text = 'Победил в Duel Club! Присоединяйся 👇',
    widgetName = 'Играть в Duel Club',
  ): void {
    const resolvedMediaUrl = this.resolveAbsoluteUrl(mediaUrl);
    const app = this.webApp;
    if (resolvedMediaUrl && typeof app?.shareToStory === 'function') {
      try {
        app.shareToStory(resolvedMediaUrl, {
          text,
          widget_link: { url: botLink, name: widgetName },
        });
        return;
      } catch {
        this.shareLink(botLink, 'Победил в Duel Club! Сыграем?');
        return;
      }
    }
    this.shareLink(botLink, 'Победил в Duel Club! Сыграем?');
  }

  inviteFriendInline(queryText: string, fallbackUrl: string, fallbackText: string): void {
    const app = this.webApp;
    if (typeof app?.switchInlineQuery === 'function') {
      try {
        app.switchInlineQuery(queryText, ['users', 'groups', 'channels']);
        return;
      } catch {
        this.shareLink(fallbackUrl, fallbackText);
        return;
      }
    }
    this.shareLink(fallbackUrl, fallbackText);
  }

  openTelegramLink(url: string): void {
    const app = this.webApp;
    if (app?.openTelegramLink) {
      try {
        app.openTelegramLink(url);
        return;
      } catch {
        return;
      }
    }
    if (typeof window !== 'undefined') {
      window.open(url, '_blank', 'noopener,noreferrer');
    }
  }

  private resolveAbsoluteUrl(rawUrl: string): string {
    const trimmed = rawUrl.trim();
    if (!trimmed) {
      return '';
    }
    if (/^https?:\/\//i.test(trimmed)) {
      return trimmed;
    }
    if (typeof window !== 'undefined' && trimmed.startsWith('/')) {
      return `${window.location.origin}${trimmed}`;
    }
    return trimmed;
  }

  parseJoinCode(rawParam?: string): string | null {
    const value = (rawParam ?? this.startParam).trim();
    if (!value.toLowerCase().startsWith('join_')) {
      return null;
    }
    const code = value.slice(5).trim().toUpperCase();
    if (!code || !/^[A-Z0-9]{4,24}$/.test(code)) {
      return null;
    }
    return code;
  }

  parseGameInvite(
    rawParam?: string,
  ): { game: 'chess' | 'checkers' | 'bura' | 'poker'; stake?: string; ref?: string } | null {
    const value = (rawParam ?? this.startParam).trim();
    const match = /^invite_(chess|checkers|bura|poker)(?:_s([0-9]+(?:p[0-9]+)?))?(?:_r([A-Za-z0-9]+))?$/i.exec(
      value,
    );
    if (!match) {
      return null;
    }
    const game = match[1].toLowerCase() as 'chess' | 'checkers' | 'bura' | 'poker';
    const rawStake = match[2] ? match[2].replace('p', '.') : undefined;
    const ref = match[3] || undefined;
    return { game, stake: rawStake, ref };
  }

  private readHapticsPreference(): boolean {
    if (typeof window === 'undefined') {
      return true;
    }
    try {
      return window.localStorage.getItem(HAPTICS_STORAGE_KEY) !== '0';
    } catch {
      return true;
    }
  }

  private safeCall(fn: () => void): void {
    try {
      fn();
    } catch {
      return;
    }
  }
}

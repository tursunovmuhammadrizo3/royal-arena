import { Component, computed, input, signal } from '@angular/core';

interface AvatarPalette {
  bg1: string;
  bg2: string;
  body: string;
  accent: string;
  glow: string;
}

const AVATAR_PALETTES: readonly AvatarPalette[] = [
  { bg1: '#2E1065', bg2: '#6D28D9', body: '#F8FAFC', accent: '#F5B700', glow: '#A78BFA' },
  { bg1: '#0C4A6E', bg2: '#1475E1', body: '#E0F2FE', accent: '#00E701', glow: '#38BDF8' },
  { bg1: '#064E3B', bg2: '#059669', body: '#ECFDF5', accent: '#F5B700', glow: '#34D399' },
  { bg1: '#7C2D12', bg2: '#EA580C', body: '#FFF7ED', accent: '#FDE047', glow: '#FB923C' },
  { bg1: '#831843', bg2: '#DB2777', body: '#FDF2F8', accent: '#38BDF8', glow: '#F472B6' },
  { bg1: '#1E1B4B', bg2: '#4F46E5', body: '#EEF2FF', accent: '#F5B700', glow: '#818CF8' },
  { bg1: '#713F12', bg2: '#CA8A04', body: '#FEFCE8', accent: '#FFFFFF', glow: '#FACC15' },
  { bg1: '#134E4A', bg2: '#0D9488', body: '#F0FDFA', accent: '#FB7185', glow: '#2DD4BF' },
  { bg1: '#7F1D1D', bg2: '#DC2626', body: '#FEF2F2', accent: '#F5B700', glow: '#F87171' },
  { bg1: '#1E293B', bg2: '#3B82F6', body: '#F8FAFC', accent: '#00E701', glow: '#60A5FA' },
];

let avatarSeq = 0;

function hashSeed(raw: string): number {
  let hash = 2166136261;
  for (let i = 0; i < raw.length; i++) {
    hash ^= raw.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return Math.abs(hash);
}

@Component({
  selector: 'app-user-avatar',
  standalone: true,
  template: `
    <div
      class="ua-root"
      [class]="'ua-root ua-tier-' + tier()"
      [style.width.px]="size()"
      [style.height.px]="size()"
    >
      <div class="ua-inner">
        @if (avatarUrl() && !imageFailed()) {
          <img
            class="ua-img"
            [src]="avatarUrl()"
            [alt]="label()"
            (error)="imageFailed.set(true)"
          />
        } @else {
          <svg class="ua-svg" viewBox="0 0 64 64" aria-hidden="true">
            <defs>
              <linearGradient [id]="bgGradId" x1="0%" y1="0%" x2="100%" y2="100%">
                <stop offset="0%" [attr.stop-color]="palette().bg1" />
                <stop offset="100%" [attr.stop-color]="palette().bg2" />
              </linearGradient>
              <radialGradient [id]="spotGradId" cx="32%" cy="22%" r="68%">
                <stop offset="0%" [attr.stop-color]="palette().glow" stop-opacity="0.65" />
                <stop offset="100%" [attr.stop-color]="palette().bg1" stop-opacity="0" />
              </radialGradient>
            </defs>

            <rect x="0" y="0" width="64" height="64" [attr.fill]="'url(#' + bgGradId + ')'" />
            <circle cx="24" cy="18" r="30" [attr.fill]="'url(#' + spotGradId + ')'" />

            @switch (variant()) {
              @case (0) {
                <path d="M12 64c2-16 10-22 20-22s18 6 20 22Z" [attr.fill]="palette().accent" opacity="0.92" />
                <circle cx="32" cy="30" r="14" [attr.fill]="palette().body" />
                <path d="M19 22 23 11l9 7 9-7 4 11Z" [attr.fill]="palette().accent" />
                <circle cx="27" cy="30" r="2.2" fill="#0F172A" />
                <circle cx="37" cy="30" r="2.2" fill="#0F172A" />
                <path d="M27 36c2.5 2.5 7.5 2.5 10 0" stroke="#0F172A" stroke-width="2.2" stroke-linecap="round" fill="none" />
              }
              @case (1) {
                <path d="M10 64c2-17 12-23 22-23s20 6 22 23Z" [attr.fill]="palette().bg1" opacity="0.9" />
                <path d="M17 20l6 10-4-14 13 6 13-6-4 14 6-10 1 18c0 9-7 15-16 15s-16-6-16-15Z" [attr.fill]="palette().body" />
                <rect x="20" y="29" width="24" height="6.5" rx="3.2" fill="#0F172A" />
                <circle cx="26.5" cy="32.2" r="2" [attr.fill]="palette().accent" />
                <circle cx="37.5" cy="32.2" r="2" [attr.fill]="palette().accent" />
              }
              @case (2) {
                <path d="M12 64c2-15 11-22 20-22s18 7 20 22Z" [attr.fill]="palette().accent" opacity="0.88" />
                <path d="M32 10 47 21v13c0 10-6.5 17-15 20-8.5-3-15-10-15-20V21Z" [attr.fill]="palette().body" />
                <path d="M32 15 42 23v10c0 7-4.5 12-10 14-5.5-2-10-7-10-14V23Z" [attr.fill]="palette().bg1" opacity="0.88" />
                <path d="M22 29h20v4H22Z" [attr.fill]="palette().accent" />
                <circle cx="32" cy="21" r="2.2" [attr.fill]="palette().glow" />
              }
              @case (3) {
                <path d="M11 64c3-17 12-23 21-23s18 6 21 23Z" [attr.fill]="palette().body" opacity="0.95" />
                <path d="M16 16l10 8-2-11 8 6 8-6-2 11 10-8v16c0 10-7 17-16 17S16 42 16 32Z" [attr.fill]="palette().accent" />
                <circle cx="32" cy="31" r="11" [attr.fill]="palette().body" />
                <path d="M25 29h5M34 29h5" stroke="#0F172A" stroke-width="2.4" stroke-linecap="round" />
                <path d="M29 35l3 3 3-3Z" [attr.fill]="palette().bg2" />
              }
              @case (4) {
                <path d="M12 64c3-16 12-22 20-22s17 6 20 22Z" [attr.fill]="palette().bg1" opacity="0.9" />
                <polygon points="32,12 48,30 32,48 16,30" [attr.fill]="palette().accent" />
                <polygon points="32,18 42,30 32,42 22,30" [attr.fill]="palette().body" />
                <polygon points="32,23 37,30 32,37 27,30" [attr.fill]="palette().bg2" />
                <circle cx="32" cy="30" r="2.3" fill="#FFFFFF" />
              }
              @default {
                <path d="M10 64c3-17 12-22 22-22s19 5 22 22Z" [attr.fill]="palette().accent" opacity="0.9" />
                <path d="M18 17l7 6h14l7-6 2 16c0 10-7 17-16 17S16 43 16 33Z" [attr.fill]="palette().body" />
                <ellipse cx="26" cy="31" rx="3.4" ry="2.6" fill="#0F172A" />
                <ellipse cx="38" cy="31" rx="3.4" ry="2.6" fill="#0F172A" />
                <circle cx="26.8" cy="30.2" r="1" [attr.fill]="palette().accent" />
                <circle cx="38.8" cy="30.2" r="1" [attr.fill]="palette().accent" />
                <path d="M29 38c1.5 1.8 4.5 1.8 6 0" stroke="#0F172A" stroke-width="2" stroke-linecap="round" fill="none" />
                <path d="M32 10 35 16l-3 3-3-3Z" [attr.fill]="palette().accent" />
              }
            }

            <path d="M6 16C14 4 38 1 54 11" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="3" fill="none" stroke-linecap="round" />
          </svg>
        }
      </div>
    </div>
  `,
  styles: `
    :host {
      display: inline-flex;
      flex-shrink: 0;
    }

    .ua-root {
      position: relative;
      border-radius: 50%;
      padding: 2px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      box-sizing: border-box;
    }

    .ua-tier-bronze {
      background: linear-gradient(135deg, #F59E0B, #92400E);
      box-shadow: 0 0 10px rgba(217, 119, 6, 0.28);
    }

    .ua-tier-silver {
      background: linear-gradient(135deg, #F8FAFC, #64748B);
      box-shadow: 0 0 12px rgba(203, 213, 225, 0.34);
    }

    .ua-tier-gold {
      background: linear-gradient(135deg, #FEF08A, #F5B700, #B45309);
      box-shadow: 0 0 14px rgba(245, 183, 0, 0.45);
    }

    .ua-tier-none {
      background: rgba(255, 255, 255, 0.14);
    }

    .ua-inner {
      width: 100%;
      height: 100%;
      border-radius: 50%;
      overflow: hidden;
      background-color: var(--bg-elevated);
      display: flex;
      align-items: center;
      justify-content: center;
    }

    .ua-svg,
    .ua-img {
      width: 100%;
      height: 100%;
      display: block;
      object-fit: cover;
    }
  `,
})
export class UserAvatarComponent {
  readonly userId = input<number | string | undefined>(undefined);
  readonly name = input<string>('');
  readonly avatarUrl = input<string>('');
  readonly elo = input<number | undefined>(undefined);
  readonly rank = input<number | undefined>(undefined);
  readonly size = input<number>(36);
  readonly showRing = input<boolean>(true);

  readonly imageFailed = signal<boolean>(false);
  private readonly uid = ++avatarSeq;
  readonly bgGradId = `ua-bg-${this.uid}`;
  readonly spotGradId = `ua-spot-${this.uid}`;

  readonly label = computed(() => this.name().trim() || 'Player');

  private readonly seedHash = computed(() => {
    const id = this.userId();
    const key = `${id !== undefined && id !== '' ? id : ''}:${this.name().trim().toLowerCase()}`;
    return hashSeed(key || 'royal-player');
  });

  readonly palette = computed(() => AVATAR_PALETTES[this.seedHash() % AVATAR_PALETTES.length]);
  readonly variant = computed(() => this.seedHash() % 6);

  readonly tier = computed<'gold' | 'silver' | 'bronze' | 'none'>(() => {
    if (!this.showRing()) {
      return 'none';
    }
    const r = this.rank();
    if (r === 1) {
      return 'gold';
    }
    if (r === 2) {
      return 'silver';
    }
    if (r === 3) {
      return 'bronze';
    }
    const e = this.elo();
    if (e === undefined) {
      return 'none';
    }
    if (e >= 1450) {
      return 'gold';
    }
    if (e >= 1300) {
      return 'silver';
    }
    return 'bronze';
  });
}

import { Component, input } from '@angular/core';
import type { GameCode } from '../../models/domain.models';

@Component({
  selector: 'app-game-cover',
  standalone: true,
  template: `
    <div class="cover-root" [class]="'cover-root cover-' + game()">
      @switch (game()) {
        @case ('poker') {
          <svg class="cover-svg" viewBox="0 0 220 260" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
            <defs>
              <linearGradient id="pkVBg" x1="0" y1="0" x2="220" y2="260" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#062920" />
                <stop offset="48%" stop-color="#0B5F45" />
                <stop offset="100%" stop-color="#05231B" />
              </linearGradient>
              <radialGradient id="pkVSpot" cx="55%" cy="32%" r="62%">
                <stop offset="0%" stop-color="#00E701" stop-opacity="0.38" />
                <stop offset="55%" stop-color="#10B981" stop-opacity="0.14" />
                <stop offset="100%" stop-color="#000000" stop-opacity="0" />
              </radialGradient>
              <linearGradient id="pkVGold" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FEF08A" />
                <stop offset="55%" stop-color="#F5B700" />
                <stop offset="100%" stop-color="#B45309" />
              </linearGradient>
              <linearGradient id="pkVCardBack" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#3730A3" />
                <stop offset="100%" stop-color="#1E1B4B" />
              </linearGradient>
            </defs>
            <rect width="220" height="260" fill="url(#pkVBg)" />
            <ellipse cx="118" cy="96" rx="135" ry="110" fill="url(#pkVSpot)" />
            <ellipse cx="110" cy="186" rx="124" ry="52" fill="#042219" opacity="0.6" />
            <ellipse cx="110" cy="186" rx="102" ry="38" fill="none" stroke="#F5B700" stroke-opacity="0.35" stroke-width="2" />

            <g transform="translate(36 58) rotate(-18)">
              <rect x="4" y="8" width="66" height="92" rx="10" fill="#000000" opacity="0.38" />
              <rect x="0" y="0" width="66" height="92" rx="10" fill="url(#pkVCardBack)" stroke="url(#pkVGold)" stroke-width="2.5" />
              <rect x="8" y="8" width="50" height="76" rx="6" fill="none" stroke="#F5B700" stroke-opacity="0.48" stroke-width="1.2" />
              <polygon points="33,26 48,46 33,66 18,46" fill="url(#pkVGold)" opacity="0.88" />
            </g>

            <g transform="translate(82 34) rotate(-4)">
              <rect x="5" y="9" width="74" height="104" rx="10" fill="#000000" opacity="0.38" />
              <rect x="0" y="0" width="74" height="104" rx="10" fill="#FFFDF8" stroke="#E2E8F0" stroke-width="1.4" />
              <text x="10" y="24" fill="#DC2626" font-size="20" font-weight="900" font-family="Inter, sans-serif">A</text>
              <path d="M37 74L22 57c-6-6.8-1.5-18 7.5-18 3.6 0 6.3 2 7.5 4.5 1.2-2.5 3.9-4.5 7.5-4.5 9 0 13.5 11.2 7.5 18L37 74Z" fill="#DC2626" />
            </g>

            <g transform="translate(114 48) rotate(14)">
              <rect x="6" y="10" width="74" height="104" rx="10" fill="#000000" opacity="0.42" />
              <rect x="0" y="0" width="74" height="104" rx="10" fill="#FFFDF8" stroke="url(#pkVGold)" stroke-width="2" />
              <text x="10" y="24" fill="#0F172A" font-size="20" font-weight="900" font-family="Inter, sans-serif">A</text>
              <path d="M37 32C27 44 20 52 20 62a10.5 10.5 0 0 0 15.2 9.2L31.5 81h11l-3.7-9.8A10.5 10.5 0 0 0 54 62c0-10-7-18-17-30Z" fill="#0F172A" />
            </g>

            <g transform="translate(26 142)">
              <ellipse cx="26" cy="36" rx="24" ry="10" fill="#000000" opacity="0.52" />
              <rect x="2" y="20" width="48" height="14" fill="#991B1B" />
              <ellipse cx="26" cy="34" rx="24" ry="9" fill="#991B1B" />
              <ellipse cx="26" cy="20" rx="24" ry="9" fill="#EF4444" stroke="#FFFDF8" stroke-width="2.6" stroke-dasharray="7 5" />
              <ellipse cx="26" cy="20" rx="13" ry="5" fill="none" stroke="url(#pkVGold)" stroke-width="1.6" />
              <rect x="2" y="7" width="48" height="11" fill="#B91C1C" />
              <ellipse cx="26" cy="18" rx="24" ry="9" fill="#B91C1C" />
              <ellipse cx="26" cy="7" rx="24" ry="9" fill="#F87171" stroke="#FFFDF8" stroke-width="2.6" stroke-dasharray="7 5" />
              <ellipse cx="26" cy="7" rx="13" ry="5" fill="none" stroke="#FFFFFF" stroke-opacity="0.6" stroke-width="1.2" />
            </g>

            <g transform="translate(132 132)">
              <ellipse cx="28" cy="42" rx="25" ry="10" fill="#000000" opacity="0.52" />
              <rect x="3" y="26" width="50" height="13" fill="#92400E" />
              <ellipse cx="28" cy="39" rx="25" ry="9" fill="#92400E" />
              <ellipse cx="28" cy="26" rx="25" ry="9" fill="url(#pkVGold)" stroke="#FFFBEB" stroke-width="2.4" stroke-dasharray="7 4.5" />
              <rect x="3" y="12" width="50" height="12" fill="#B45309" />
              <ellipse cx="28" cy="24" rx="25" ry="9" fill="#B45309" />
              <ellipse cx="28" cy="12" rx="25" ry="9" fill="url(#pkVGold)" stroke="#FFFBEB" stroke-width="2.4" stroke-dasharray="7 4.5" />
              <ellipse cx="28" cy="12" rx="14" ry="5" fill="none" stroke="#78350F" stroke-width="1.5" />
            </g>

            <circle cx="188" cy="30" r="3.5" fill="#FEF08A" opacity="0.9" />
            <circle cx="34" cy="38" r="2.6" fill="#4ADE80" opacity="0.8" />
            <path d="M0 0L160 0L68 260L0 260Z" fill="#FFFFFF" opacity="0.055" />
          </svg>
        }
        @case ('bura') {
          <svg class="cover-svg" viewBox="0 0 220 260" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
            <defs>
              <linearGradient id="brVBg" x1="0" y1="0" x2="220" y2="260" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#4C0519" />
                <stop offset="48%" stop-color="#9F1239" />
                <stop offset="100%" stop-color="#2D0614" />
              </linearGradient>
              <radialGradient id="brVSpot" cx="50%" cy="34%" r="64%">
                <stop offset="0%" stop-color="#F5B700" stop-opacity="0.45" />
                <stop offset="55%" stop-color="#F43F5E" stop-opacity="0.22" />
                <stop offset="100%" stop-color="#000000" stop-opacity="0" />
              </radialGradient>
              <linearGradient id="brVGold" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FFF7CD" />
                <stop offset="55%" stop-color="#F5B700" />
                <stop offset="100%" stop-color="#B45309" />
              </linearGradient>
            </defs>
            <rect width="220" height="260" fill="url(#brVBg)" />
            <ellipse cx="110" cy="96" rx="135" ry="112" fill="url(#brVSpot)" />
            <circle cx="110" cy="112" r="88" fill="none" stroke="#F5B700" stroke-opacity="0.2" stroke-width="1.5" stroke-dasharray="6 6" />

            <g transform="translate(26 64) rotate(-22)">
              <rect x="4" y="8" width="66" height="96" rx="9" fill="#000000" opacity="0.38" />
              <rect x="0" y="0" width="66" height="96" rx="9" fill="#FFFDF8" stroke="#CBD5E1" stroke-width="1.4" />
              <text x="9" y="22" fill="#DC2626" font-size="18" font-weight="900" font-family="Inter, sans-serif">A</text>
              <polygon points="33,34 49,54 33,74 17,54" fill="#DC2626" />
            </g>

            <g transform="translate(74 36) rotate(-2)">
              <rect x="5" y="10" width="72" height="104" rx="10" fill="#000000" opacity="0.4" />
              <rect x="0" y="0" width="72" height="104" rx="10" fill="#FFFDF8" stroke="url(#brVGold)" stroke-width="2.6" />
              <text x="9" y="23" fill="#DC2626" font-size="18" font-weight="900" font-family="Inter, sans-serif">10</text>
              <path d="M36 74L21 57c-5.8-6.6-1.4-17.5 7.3-17.5 3.5 0 6.2 1.9 7.7 4.4 1.5-2.5 4.2-4.4 7.7-4.4 8.7 0 13.1 10.9 7.3 17.5L36 74Z" fill="#DC2626" />
            </g>

            <g transform="translate(124 58) rotate(19)">
              <rect x="5" y="9" width="66" height="96" rx="9" fill="#000000" opacity="0.42" />
              <rect x="0" y="0" width="66" height="96" rx="9" fill="#FFFDF8" stroke="#E2E8F0" stroke-width="1.4" />
              <text x="9" y="22" fill="#0F172A" font-size="18" font-weight="900" font-family="Inter, sans-serif">K</text>
              <path d="M33 34a9 9 0 0 0-7.5 13.6 8.4 8.4 0 0 0-9.6 8.4 8.4 8.4 0 0 0 14.2 5.9l-2.9 7.6h11.6l-2.9-7.6a8.4 8.4 0 0 0 14.2-5.9 8.4 8.4 0 0 0-9.6-8.4A9 9 0 0 0 33 34Z" fill="#0F172A" />
            </g>

            <g transform="translate(110 154)">
              <circle cx="0" cy="4" r="28" fill="#000000" opacity="0.42" />
              <circle cx="0" cy="0" r="27" fill="url(#brVGold)" stroke="#FFFBEB" stroke-width="2.6" />
              <circle cx="0" cy="0" r="21" fill="none" stroke="#92400E" stroke-opacity="0.45" stroke-width="1.4" />
              <text x="0" y="8" text-anchor="middle" fill="#2A1200" font-size="22" font-weight="900" font-family="Inter, sans-serif">31</text>
            </g>

            <circle cx="186" cy="30" r="3.2" fill="#FEF08A" opacity="0.92" />
            <circle cx="32" cy="34" r="2.2" fill="#FDA4AF" opacity="0.85" />
            <path d="M0 0L156 0L60 260L0 260Z" fill="#FFFFFF" opacity="0.055" />
          </svg>
        }
        @case ('checkers') {
          <svg class="cover-svg" viewBox="0 0 220 260" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
            <defs>
              <linearGradient id="ckVBg" x1="0" y1="0" x2="220" y2="260" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#082046" />
                <stop offset="48%" stop-color="#1456B0" />
                <stop offset="100%" stop-color="#0A1933" />
              </linearGradient>
              <radialGradient id="ckVSpot" cx="50%" cy="38%" r="64%">
                <stop offset="0%" stop-color="#38BDF8" stop-opacity="0.52" />
                <stop offset="56%" stop-color="#2563EB" stop-opacity="0.16" />
                <stop offset="100%" stop-color="#000000" stop-opacity="0" />
              </radialGradient>
              <linearGradient id="ckVIvory" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FFFFFF" />
                <stop offset="100%" stop-color="#CBD5E1" />
              </linearGradient>
              <linearGradient id="ckVCrimson" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FB7185" />
                <stop offset="55%" stop-color="#E11D48" />
                <stop offset="100%" stop-color="#881337" />
              </linearGradient>
              <linearGradient id="ckVGold" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FEF08A" />
                <stop offset="100%" stop-color="#D97706" />
              </linearGradient>
            </defs>
            <rect width="220" height="260" fill="url(#ckVBg)" />
            <ellipse cx="112" cy="100" rx="132" ry="112" fill="url(#ckVSpot)" />

            <g transform="translate(18 118) skewX(-20)">
              <rect x="0" y="0" width="46" height="32" fill="#E2E8F0" opacity="0.22" />
              <rect x="46" y="0" width="46" height="32" fill="#0F172A" opacity="0.55" />
              <rect x="92" y="0" width="46" height="32" fill="#E2E8F0" opacity="0.22" />
              <rect x="138" y="0" width="46" height="32" fill="#0F172A" opacity="0.55" />
              <rect x="0" y="32" width="46" height="32" fill="#0F172A" opacity="0.55" />
              <rect x="46" y="32" width="46" height="32" fill="#E2E8F0" opacity="0.22" />
              <rect x="92" y="32" width="46" height="32" fill="#0F172A" opacity="0.55" />
              <rect x="138" y="32" width="46" height="32" fill="#E2E8F0" opacity="0.22" />
            </g>

            <g transform="translate(36 88)">
              <ellipse cx="42" cy="56" rx="40" ry="17" fill="#000000" opacity="0.46" />
              <rect x="2" y="28" width="80" height="22" fill="#64748B" />
              <ellipse cx="42" cy="50" rx="40" ry="16" fill="#64748B" />
              <ellipse cx="42" cy="28" rx="40" ry="16" fill="url(#ckVIvory)" stroke="#FFFFFF" stroke-width="1.8" />
              <ellipse cx="42" cy="28" rx="26" ry="10.2" fill="none" stroke="#94A3B8" stroke-width="2.2" />
              <ellipse cx="42" cy="28" rx="14" ry="5.5" fill="none" stroke="#CBD5E1" stroke-width="1.4" />
            </g>

            <g transform="translate(96 42)">
              <ellipse cx="44" cy="84" rx="41" ry="18" fill="#000000" opacity="0.48" />
              <rect x="3" y="54" width="82" height="23" fill="#881337" />
              <ellipse cx="44" cy="77" rx="41" ry="17" fill="#881337" />
              <ellipse cx="44" cy="54" rx="41" ry="17" fill="url(#ckVCrimson)" />
              <rect x="3" y="29" width="82" height="22" fill="#9F1239" />
              <ellipse cx="44" cy="51" rx="41" ry="17" fill="#9F1239" />
              <ellipse cx="44" cy="29" rx="41" ry="17" fill="url(#ckVCrimson)" stroke="#FECDD3" stroke-width="1.8" />
              <ellipse cx="44" cy="29" rx="27" ry="10.5" fill="none" stroke="#FFE4E6" stroke-opacity="0.48" stroke-width="1.8" />
              <path d="M27 32l6-14 11 9 11-9 6 14H27Z" fill="url(#ckVGold)" stroke="#78350F" stroke-width="1.2" stroke-linejoin="round" />
            </g>

            <circle cx="52" cy="36" r="3" fill="#7DD3FC" opacity="0.88" />
            <circle cx="188" cy="48" r="2.6" fill="#E0F2FE" opacity="0.8" />
            <path d="M0 0L154 0L58 260L0 260Z" fill="#FFFFFF" opacity="0.06" />
          </svg>
        }
        @default {
          <svg class="cover-svg" viewBox="0 0 220 260" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
            <defs>
              <linearGradient id="chVBg" x1="0" y1="0" x2="220" y2="260" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#2D1A08" />
                <stop offset="48%" stop-color="#784814" />
                <stop offset="100%" stop-color="#1C1006" />
              </linearGradient>
              <radialGradient id="chVSpot" cx="56%" cy="32%" r="64%">
                <stop offset="0%" stop-color="#FDE047" stop-opacity="0.48" />
                <stop offset="56%" stop-color="#D97706" stop-opacity="0.18" />
                <stop offset="100%" stop-color="#000000" stop-opacity="0" />
              </radialGradient>
              <linearGradient id="chVGold" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FFFBEB" />
                <stop offset="45%" stop-color="#F5B700" />
                <stop offset="100%" stop-color="#92400E" />
              </linearGradient>
              <linearGradient id="chVIvory" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stop-color="#FFFFFF" />
                <stop offset="100%" stop-color="#D6C2A3" />
              </linearGradient>
            </defs>
            <rect width="220" height="260" fill="url(#chVBg)" />
            <ellipse cx="116" cy="96" rx="136" ry="112" fill="url(#chVSpot)" />

            <g transform="translate(18 130) skewX(-22)">
              <rect x="0" y="0" width="46" height="30" fill="#F3E6CE" opacity="0.24" />
              <rect x="46" y="0" width="46" height="30" fill="#261306" opacity="0.58" />
              <rect x="92" y="0" width="46" height="30" fill="#F3E6CE" opacity="0.24" />
              <rect x="138" y="0" width="46" height="30" fill="#261306" opacity="0.58" />
              <rect x="0" y="30" width="46" height="30" fill="#261306" opacity="0.58" />
              <rect x="46" y="30" width="46" height="30" fill="#F3E6CE" opacity="0.24" />
              <rect x="92" y="30" width="46" height="30" fill="#261306" opacity="0.58" />
              <rect x="138" y="30" width="46" height="30" fill="#F3E6CE" opacity="0.24" />
            </g>

            <g transform="translate(30 56)">
              <ellipse cx="32" cy="108" rx="22" ry="7" fill="#000000" opacity="0.38" />
              <rect x="12" y="96" width="40" height="11" rx="4" fill="url(#chVIvory)" stroke="#573416" stroke-width="1.2" />
              <path d="M18 96l6-48h16l6 48H18Z" fill="url(#chVIvory)" stroke="#573416" stroke-width="1.2" />
              <ellipse cx="32" cy="46" rx="16" ry="5.5" fill="#FFFFFF" stroke="#573416" stroke-width="1.1" />
              <path d="M29 14h6v18h-6V14ZM23 20h18v6H23v-6Z" fill="url(#chVIvory)" stroke="#573416" stroke-width="1" />
              <circle cx="32" cy="39" r="11" fill="url(#chVIvory)" stroke="#573416" stroke-width="1.1" />
            </g>

            <g transform="translate(76 28)">
              <ellipse cx="56" cy="144" rx="42" ry="12" fill="#000000" opacity="0.48" />
              <path d="M20 140h72l-6-16H26l-6 16Z" fill="url(#chVGold)" stroke="#4E2A08" stroke-width="2" stroke-linejoin="round" />
              <path d="M30 124c2-18 11-29 24-36l-7-10-16 7c-5.2 2-9.8-1.4-10.2-6.5-.5-4.9 1.5-10.2 5.6-14.3L42 46c2-2 4.3-3.7 6.5-4.9L51 30.5 63 39c2.3 0 4.6.5 6.9 1.1 17.3 4.2 28.7 20.5 27.7 40.7-.5 16.6-6.3 30.6-12.7 43.2H30Z" fill="url(#chVGold)" stroke="#4E2A08" stroke-width="2.2" stroke-linejoin="round" />
              <circle cx="55.5" cy="59.5" r="4.2" fill="#4E2A08" />
              <path d="M60 42c11 6.5 19.5 19.5 19.5 39" stroke="#FFFBEB" stroke-opacity="0.52" stroke-width="3.6" fill="none" stroke-linecap="round" />
            </g>

            <circle cx="188" cy="36" r="3.4" fill="#FEF08A" opacity="0.94" />
            <circle cx="38" cy="34" r="2.4" fill="#FDE047" opacity="0.78" />
            <path d="M0 0L160 0L66 260L0 260Z" fill="#FFFFFF" opacity="0.06" />
          </svg>
        }
      }
      <div class="cover-gloss"></div>
      <div class="cover-scrim"></div>
    </div>
  `,
  styles: `
    :host {
      display: block;
      position: absolute;
      inset: 0;
      width: 100%;
      height: 100%;
    }

    .cover-root {
      position: relative;
      width: 100%;
      height: 100%;
      overflow: hidden;
    }

    .cover-svg {
      display: block;
      width: 100%;
      height: 100%;
    }

    .cover-gloss {
      position: absolute;
      inset: 0;
      background: linear-gradient(155deg, rgba(255, 255, 255, 0.16) 0%, transparent 40%, rgba(0, 0, 0, 0.12) 100%);
      pointer-events: none;
    }

    .cover-scrim {
      position: absolute;
      inset: 0;
      background: linear-gradient(180deg, rgba(5, 10, 18, 0.14) 0%, rgba(5, 10, 18, 0.16) 44%, rgba(5, 10, 18, 0.88) 100%);
      pointer-events: none;
    }
  `,
})
export class GameCoverComponent {
  readonly game = input.required<GameCode>();
}

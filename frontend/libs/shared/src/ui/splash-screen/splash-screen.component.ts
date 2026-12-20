import { Component, input } from '@angular/core';
import { TranslatePipe } from '../../i18n/translate.pipe';

@Component({
  selector: 'app-splash-screen',
  standalone: true,
  imports: [TranslatePipe],
  template: `
    <div class="splash-overlay" [class.splash-hidden]="!visible()" aria-hidden="true">
      <div class="splash-glow"></div>

      <div class="splash-center">
        <div class="emblem-stage">
          <div class="emblem-halo"></div>
          <div class="emblem-shell">
            <svg viewBox="0 0 96 96" width="84" height="84" fill="none">
              <defs>
                <linearGradient id="spShieldGrad" x1="0" y1="0" x2="96" y2="96" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#2D1B69" />
                  <stop offset="52%" stop-color="#162231" />
                  <stop offset="100%" stop-color="#0A1320" />
                </linearGradient>
                <linearGradient id="spGoldGrad" x1="12" y1="8" x2="84" y2="88" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#FFF0A8" />
                  <stop offset="48%" stop-color="#F5B700" />
                  <stop offset="100%" stop-color="#B87D00" />
                </linearGradient>
                <linearGradient id="spGemGrad" x1="48" y1="26" x2="48" y2="70" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#60F760" />
                  <stop offset="100%" stop-color="#009E01" />
                </linearGradient>
              </defs>

              <path
                d="M48 6L84 22V50C84 71 67 84 48 90C29 84 12 71 12 50V22L48 6Z"
                fill="url(#spShieldGrad)"
                stroke="url(#spGoldGrad)"
                stroke-width="3.5"
              />
              <path
                d="M48 13L77 26V49C77 66 63 77 48 82C33 77 19 66 19 49V26L48 13Z"
                stroke="#F5B700"
                stroke-opacity="0.28"
                stroke-width="1.4"
              />
              <path
                d="M31 37L38 25L48 34L58 25L65 37H31Z"
                fill="url(#spGoldGrad)"
              />
              <path
                d="M48 41L64 56L48 72L32 56L48 41Z"
                fill="url(#spGemGrad)"
                stroke="#E8FFE8"
                stroke-opacity="0.45"
                stroke-width="1.2"
              />
              <path
                d="M48 41L55 56L48 72L41 56L48 41Z"
                fill="#FFFFFF"
                fill-opacity="0.18"
              />
            </svg>
            <div class="emblem-sweep"></div>
          </div>
        </div>

        <h1 class="splash-brand">{{ 'brand.name' | t }}</h1>
        <p class="splash-tagline">{{ 'brand.tagline' | t }}</p>

        <div class="splash-bar-track">
          <div class="splash-bar-fill"></div>
        </div>
      </div>
    </div>
  `,
  styles: `
    .splash-overlay {
      position: fixed;
      inset: 0;
      z-index: 120;
      display: flex;
      align-items: center;
      justify-content: center;
      background:
        radial-gradient(ellipse 85% 55% at 50% 40%, rgba(110, 66, 229, 0.32) 0%, rgba(13, 21, 32, 0.98) 65%),
        var(--bg-app);
      transition: opacity 360ms ease, visibility 360ms ease;
    }

    .splash-hidden {
      opacity: 0;
      visibility: hidden;
      pointer-events: none;
    }

    .splash-glow {
      position: absolute;
      width: 300px;
      height: 300px;
      border-radius: 50%;
      background: radial-gradient(circle, rgba(245, 183, 0, 0.22) 0%, rgba(124, 58, 237, 0.14) 45%, transparent 72%);
      filter: blur(18px);
      animation: haloPulse 1.1s ease-out forwards;
    }

    .splash-center {
      position: relative;
      z-index: 2;
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 10px;
      padding: 24px;
    }

    .emblem-stage {
      position: relative;
      width: 112px;
      height: 112px;
      display: flex;
      align-items: center;
      justify-content: center;
      animation: emblemPop 720ms cubic-bezier(0.18, 0.9, 0.3, 1.18) both;
    }

    .emblem-halo {
      position: absolute;
      inset: 6px;
      border-radius: 50%;
      background: radial-gradient(circle, rgba(245, 183, 0, 0.36) 0%, transparent 70%);
      filter: blur(10px);
    }

    .emblem-shell {
      position: relative;
      width: 96px;
      height: 96px;
      border-radius: 28px;
      overflow: hidden;
      display: flex;
      align-items: center;
      justify-content: center;
      filter: drop-shadow(0 14px 28px rgba(0, 0, 0, 0.55));
    }

    .emblem-sweep {
      position: absolute;
      inset: -40%;
      background: linear-gradient(
        115deg,
        transparent 36%,
        rgba(255, 240, 168, 0.48) 50%,
        transparent 64%
      );
      transform: translateX(-120%);
      animation: goldSweep 900ms 180ms ease-in-out forwards;
    }

    .splash-brand {
      margin: 4px 0 0;
      font-size: 24px;
      font-weight: 800;
      letter-spacing: -0.025em;
      color: #FFFFFF;
      text-shadow: 0 4px 20px rgba(124, 58, 237, 0.5);
      animation: wordRise 520ms 140ms ease-out both;
    }

    .splash-tagline {
      margin: 0;
      font-size: 12px;
      font-weight: 600;
      letter-spacing: 0.03em;
      color: var(--text-secondary);
      animation: wordRise 520ms 220ms ease-out both;
    }

    .splash-bar-track {
      margin-top: 10px;
      width: 156px;
      height: 5px;
      border-radius: var(--radius-pill);
      background: rgba(255, 255, 255, 0.1);
      overflow: hidden;
      box-shadow: inset 0 1px 2px rgba(0, 0, 0, 0.4);
    }

    .splash-bar-fill {
      height: 100%;
      width: 0;
      border-radius: var(--radius-pill);
      background: linear-gradient(90deg, var(--accent-violet), var(--accent-gold), var(--accent-emerald));
      animation: barFill 950ms cubic-bezier(0.25, 0.85, 0.3, 1) forwards;
    }

    @keyframes emblemPop {
      0% {
        opacity: 0;
        transform: scale(0.55) translateY(14px);
      }
      70% {
        opacity: 1;
        transform: scale(1.06) translateY(-2px);
      }
      100% {
        opacity: 1;
        transform: scale(1) translateY(0);
      }
    }

    @keyframes goldSweep {
      0% {
        transform: translateX(-110%);
      }
      100% {
        transform: translateX(110%);
      }
    }

    @keyframes haloPulse {
      0% {
        transform: scale(0.6);
        opacity: 0.2;
      }
      60% {
        transform: scale(1.1);
        opacity: 0.9;
      }
      100% {
        transform: scale(1);
        opacity: 0.65;
      }
    }

    @keyframes wordRise {
      0% {
        opacity: 0;
        transform: translateY(8px);
      }
      100% {
        opacity: 1;
        transform: translateY(0);
      }
    }

    @keyframes barFill {
      0% {
        width: 8%;
      }
      65% {
        width: 78%;
      }
      100% {
        width: 100%;
      }
    }
  `,
})
export class SplashScreenComponent {
  readonly visible = input<boolean>(true);
}

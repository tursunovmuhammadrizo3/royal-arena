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
            <img src="/icon.png" alt="Duel Club" class="splash-wolf" />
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
        radial-gradient(ellipse 80% 50% at 50% 38%, rgba(30, 150, 252, 0.24) 0%, rgba(11, 23, 33, 0.98) 65%),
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
      width: 320px;
      height: 320px;
      border-radius: 50%;
      background: radial-gradient(circle, rgba(30, 150, 252, 0.26) 0%, rgba(0, 200, 83, 0.14) 48%, transparent 72%);
      filter: blur(22px);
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
      width: 128px;
      height: 128px;
      display: flex;
      align-items: center;
      justify-content: center;
      animation: emblemPop 720ms cubic-bezier(0.18, 0.9, 0.3, 1.18) both;
    }

    .emblem-halo {
      position: absolute;
      inset: -4px;
      border-radius: 34px;
      background: linear-gradient(135deg, rgba(30, 150, 252, 0.55), rgba(0, 200, 83, 0.45));
      filter: blur(16px);
      opacity: 0.7;
    }

    .emblem-shell {
      position: relative;
      width: 116px;
      height: 116px;
      border-radius: 28px;
      overflow: hidden;
      display: flex;
      align-items: center;
      justify-content: center;
      background: #0B1721;
      border: 2px solid rgba(30, 150, 252, 0.42);
      box-shadow: 0 14px 32px rgba(0, 0, 0, 0.58), 0 0 24px rgba(30, 150, 252, 0.2);
    }

    .splash-wolf {
      width: 100%;
      height: 100%;
      object-fit: cover;
      display: block;
    }

    .emblem-sweep {
      position: absolute;
      inset: -40%;
      background: linear-gradient(
        115deg,
        transparent 38%,
        rgba(255, 255, 255, 0.32) 50%,
        transparent 62%
      );
      transform: translateX(-120%);
      animation: wolfSweep 920ms 180ms ease-in-out forwards;
    }

    .splash-brand {
      margin: 6px 0 0;
      font-size: 26px;
      font-weight: 800;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: #FFFFFF;
      text-shadow: 0 4px 22px rgba(30, 150, 252, 0.42);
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
      width: 168px;
      height: 4px;
      border-radius: var(--radius-pill);
      background: rgba(255, 255, 255, 0.1);
      overflow: hidden;
      box-shadow: inset 0 1px 2px rgba(0, 0, 0, 0.4);
    }

    .splash-bar-fill {
      height: 100%;
      width: 0;
      border-radius: var(--radius-pill);
      background: linear-gradient(90deg, #1E96FC, #00C853);
      animation: barFill 950ms cubic-bezier(0.25, 0.85, 0.3, 1) forwards;
    }

    @keyframes emblemPop {
      0% {
        opacity: 0;
        transform: scale(0.55) translateY(14px);
      }
      70% {
        opacity: 1;
        transform: scale(1.05) translateY(-2px);
      }
      100% {
        opacity: 1;
        transform: scale(1) translateY(0);
      }
    }

    @keyframes wolfSweep {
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

import { Component, computed, input } from '@angular/core';
import { UserAvatarComponent } from '../user-avatar/user-avatar.component';

export type AvatarTimerSize = 'sm' | 'md' | 'lg';

const RING_RADIUS = 28;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

@Component({
  selector: 'app-avatar-timer',
  standalone: true,
  imports: [UserAvatarComponent],
  template: `
    <div
      class="at-root"
      [class]="'at-root at-' + size()"
      [class.at-dimmed]="dimmed()"
    >
      <svg class="at-ring" viewBox="0 0 64 64" aria-hidden="true">
        <circle
          class="at-track"
          cx="32"
          cy="32"
          [attr.r]="radius"
          fill="none"
          stroke-width="3.6"
        />
        @if (active()) {
          <circle
            class="at-progress"
            cx="32"
            cy="32"
            [attr.r]="radius"
            fill="none"
            stroke-width="3.6"
            stroke-linecap="round"
            [attr.stroke]="ringColor()"
            [attr.stroke-dasharray]="circumference"
            [attr.stroke-dashoffset]="dashOffset()"
          />
        }
      </svg>

      <app-user-avatar
        [userId]="userId()"
        [name]="name()"
        [avatarUrl]="avatarUrl()"
        [elo]="elo()"
        [size]="innerAvatarSize()"
        [showRing]="false"
      />

      @if (isBot()) {
        <span class="at-bot-badge" aria-label="Bot">
          <svg viewBox="0 0 16 16" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <rect x="3" y="5" width="10" height="8" rx="2" />
            <path d="M8 2.5V5M6 9h.01M10 9h.01" />
          </svg>
        </span>
      }

      @if (active() && showSeconds() && secondsLeft() !== null) {
        <span
          class="at-seconds num"
          [style.color]="ringColor()"
        >
          {{ displaySeconds() }}
        </span>
      }
    </div>
  `,
  styles: `
    :host {
      display: inline-flex;
      flex-shrink: 0;
    }

    .at-root {
      position: relative;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      border-radius: var(--radius-pill);
      transition: opacity 180ms var(--ease-tactile);
    }

    .at-sm {
      width: 40px;
      height: 40px;
    }

    .at-md {
      width: 50px;
      height: 50px;
    }

    .at-lg {
      width: 62px;
      height: 62px;
    }

    .at-dimmed {
      opacity: 0.48;
    }

    .at-ring {
      position: absolute;
      inset: 0;
      width: 100%;
      height: 100%;
      transform: rotate(-90deg);
    }

    .at-track {
      stroke: rgba(255, 255, 255, 0.12);
    }

    .at-progress {
      transition: stroke-dashoffset 250ms linear, stroke 200ms ease;
      filter: drop-shadow(0 0 4px rgba(0, 231, 1, 0.4));
    }

    .at-bot-badge {
      position: absolute;
      left: -2px;
      bottom: -2px;
      width: 16px;
      height: 16px;
      border-radius: var(--radius-pill);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      background-color: var(--bg-elevated);
      box-shadow: 0 2px 6px rgba(0, 0, 0, 0.45);
      color: #60A5FA;
    }

    .at-seconds {
      position: absolute;
      right: -4px;
      bottom: -3px;
      min-width: 19px;
      padding: 1px 4px;
      border-radius: var(--radius-pill);
      background-color: var(--bg-inset);
      box-shadow: 0 2px 6px rgba(0, 0, 0, 0.55);
      font-size: 9px;
      font-weight: 800;
      line-height: 1.25;
      text-align: center;
    }
  `,
})
export class AvatarTimerComponent {
  readonly userId = input<number | string | undefined>(undefined);
  readonly name = input<string>('O‘yinchi');
  readonly avatarUrl = input<string>('');
  readonly elo = input<number | undefined>(undefined);
  readonly isBot = input<boolean>(false);
  readonly active = input<boolean>(false);
  readonly dimmed = input<boolean>(false);
  readonly progress = input<number | null>(null);
  readonly secondsLeft = input<number | null>(null);
  readonly totalSeconds = input<number>(20);
  readonly showSeconds = input<boolean>(false);
  readonly size = input<AvatarTimerSize>('md');

  readonly radius = RING_RADIUS;
  readonly circumference = RING_CIRCUMFERENCE;

  readonly innerAvatarSize = computed(() => {
    switch (this.size()) {
      case 'sm':
        return 32;
      case 'lg':
        return 50;
      default:
        return 40;
    }
  });

  readonly clampedRatio = computed(() => {
    const explicit = this.progress();
    if (explicit !== null) {
      return Math.max(0, Math.min(1, explicit));
    }
    const left = this.secondsLeft();
    const total = this.totalSeconds();
    if (left === null || total <= 0) {
      return this.active() ? 1 : 0;
    }
    return Math.max(0, Math.min(1, left / total));
  });

  readonly dashOffset = computed(() => RING_CIRCUMFERENCE * (1 - this.clampedRatio()));

  readonly ringColor = computed(() => {
    const ratio = this.clampedRatio();
    if (ratio > 0.5) {
      return 'var(--accent-emerald)';
    }
    if (ratio > 0.25) {
      return 'var(--accent-gold)';
    }
    return 'var(--accent-danger)';
  });

  readonly displaySeconds = computed(() => Math.max(0, Math.ceil(this.secondsLeft() ?? 0)));
}

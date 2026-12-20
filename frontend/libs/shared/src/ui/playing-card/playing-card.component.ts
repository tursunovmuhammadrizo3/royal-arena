import { Component, computed, input, output } from '@angular/core';

export type PlayingCardSize = 'xs' | 'sm' | 'md' | 'lg';
export type PlayingCardSuit = 'S' | 'H' | 'D' | 'C';

interface ParsedCard {
  rank: string;
  suit: PlayingCardSuit;
  isRed: boolean;
}

let cardPatternSeq = 0;

function parseCardCode(raw: string): ParsedCard | null {
  const normalized = raw.trim().toUpperCase();
  if (normalized.length < 2) {
    return null;
  }
  const suitChar = normalized.slice(-1);
  if (suitChar !== 'S' && suitChar !== 'H' && suitChar !== 'D' && suitChar !== 'C') {
    return null;
  }
  const rawRank = normalized.slice(0, -1);
  const rank = rawRank === 'T' ? '10' : rawRank;
  if (!rank) {
    return null;
  }
  return {
    rank,
    suit: suitChar,
    isRed: suitChar === 'H' || suitChar === 'D',
  };
}

@Component({
  selector: 'app-playing-card',
  standalone: true,
  template: `
    @if (faceDown()) {
      <div
        class="pcard pcard-back"
        [class]="'pcard pcard-back pcard-' + size()"
        [class.pcard-dimmed]="dimmed()"
        [class.pcard-selected]="selected()"
        [style.--card-tilt]="tilt() + 'deg'"
        aria-label="Yopiq karta"
      >
        <svg class="pcard-back-svg" viewBox="0 0 60 84" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <pattern [id]="patternId" width="10" height="10" patternUnits="userSpaceOnUse">
              <path d="M5 0 L10 5 L5 10 L0 5 Z" fill="none" stroke="var(--card-back-gold)" stroke-opacity="0.34" stroke-width="0.7" />
              <circle cx="5" cy="5" r="0.9" fill="var(--card-back-gold)" fill-opacity="0.45" />
            </pattern>
          </defs>
          <rect x="0" y="0" width="60" height="84" rx="5" fill="var(--card-back-primary)" />
          <rect x="4" y="4" width="52" height="76" rx="3" fill="none" stroke="var(--card-back-gold)" stroke-opacity="0.76" stroke-width="1" />
          <rect x="6.5" y="6.5" width="47" height="71" rx="2" [attr.fill]="'url(#' + patternId + ')'" stroke="var(--card-back-gold)" stroke-opacity="0.35" stroke-width="0.6" />
          <g transform="translate(30 42)">
            <circle r="10" fill="var(--card-back-primary)" stroke="var(--card-back-gold)" stroke-opacity="0.9" stroke-width="1" />
            <path d="M0 -6 L4.8 0 L0 6 L-4.8 0 Z" fill="none" stroke="var(--card-back-gold)" stroke-width="0.95" />
            <circle r="1.8" fill="var(--card-back-gold)" />
          </g>
        </svg>
      </div>
    } @else if (parsed(); as card) {
      <button
        type="button"
        class="pcard pcard-face"
        [class]="'pcard pcard-face pcard-' + size()"
        [class.pcard-red]="card.isRed"
        [class.pcard-black]="!card.isRed"
        [class.pcard-selected]="selected()"
        [class.pcard-highlighted]="highlighted()"
        [class.pcard-dimmed]="dimmed()"
        [class.pcard-interactive]="interactive()"
        [style.--card-tilt]="tilt() + 'deg'"
        [disabled]="!interactive()"
        [attr.aria-label]="card.rank + ' ' + suitLabel(card.suit)"
        (click)="onSelect()"
      >
        <span class="pcard-corner">
          <span class="pcard-rank num">{{ card.rank }}</span>
          <svg class="pcard-suit-sm" viewBox="0 0 24 24" aria-hidden="true">
            @switch (card.suit) {
              @case ('S') {
                <path fill="currentColor" d="M12 2.2C8.4 6.7 3.8 10.4 3.8 14.3a4.6 4.6 0 0 0 7.1 3.9c-.4 1.6-1.2 2.9-2.4 3.6h7c-1.2-.7-2-2-2.4-3.6a4.6 4.6 0 0 0 7.1-3.9c0-3.9-4.6-7.6-8.2-12.1Z" />
              }
              @case ('H') {
                <path fill="currentColor" d="M12 21.1 10.5 19.8C5.3 15.1 2.2 12.2 2.2 8.6a5.1 5.1 0 0 1 5.2-5.1c1.9 0 3.5.9 4.6 2.4 1.1-1.5 2.7-2.4 4.6-2.4a5.1 5.1 0 0 1 5.2 5.1c0 3.6-3.1 6.5-8.3 11.2L12 21.1Z" />
              }
              @case ('D') {
                <path fill="currentColor" d="M12 2 20.5 12 12 22 3.5 12 12 2Z" />
              }
              @case ('C') {
                <path fill="currentColor" d="M12 2.4a4.4 4.4 0 0 0-3.6 6.9 4.3 4.3 0 0 0-5 4.2 4.3 4.3 0 0 0 7.5 2.9c-.4 2-1.2 3.6-2.4 4.6h7c-1.2-1-2-2.6-2.4-4.6a4.3 4.3 0 0 0 7.5-2.9 4.3 4.3 0 0 0-5-4.2A4.4 4.4 0 0 0 12 2.4Z" />
              }
            }
          </svg>
        </span>

        <svg class="pcard-watermark" viewBox="0 0 24 24" aria-hidden="true">
          @switch (card.suit) {
            @case ('S') {
              <path fill="currentColor" d="M12 2.2C8.4 6.7 3.8 10.4 3.8 14.3a4.6 4.6 0 0 0 7.1 3.9c-.4 1.6-1.2 2.9-2.4 3.6h7c-1.2-.7-2-2-2.4-3.6a4.6 4.6 0 0 0 7.1-3.9c0-3.9-4.6-7.6-8.2-12.1Z" />
            }
            @case ('H') {
              <path fill="currentColor" d="M12 21.1 10.5 19.8C5.3 15.1 2.2 12.2 2.2 8.6a5.1 5.1 0 0 1 5.2-5.1c1.9 0 3.5.9 4.6 2.4 1.1-1.5 2.7-2.4 4.6-2.4a5.1 5.1 0 0 1 5.2 5.1c0 3.6-3.1 6.5-8.3 11.2L12 21.1Z" />
            }
            @case ('D') {
              <path fill="currentColor" d="M12 2 20.5 12 12 22 3.5 12 12 2Z" />
            }
            @case ('C') {
              <path fill="currentColor" d="M12 2.4a4.4 4.4 0 0 0-3.6 6.9 4.3 4.3 0 0 0-5 4.2 4.3 4.3 0 0 0 7.5 2.9c-.4 2-1.2 3.6-2.4 4.6h7c-1.2-1-2-2.6-2.4-4.6a4.3 4.3 0 0 0 7.5-2.9 4.3 4.3 0 0 0-5-4.2A4.4 4.4 0 0 0 12 2.4Z" />
            }
          }
        </svg>

        @if (size() === 'md' || size() === 'lg') {
          <span class="pcard-corner pcard-corner-bottom" aria-hidden="true">
            <span class="pcard-rank-sm num">{{ card.rank }}</span>
          </span>
        }
      </button>
    } @else {
      <div [class]="'pcard pcard-slot pcard-' + size()" aria-hidden="true"></div>
    }
  `,
  styles: `
    :host {
      display: inline-flex;
      flex-shrink: 0;
    }

    .pcard {
      position: relative;
      display: inline-flex;
      border-radius: 7px;
      transform: rotate(var(--card-tilt, 0deg));
      transform-origin: center bottom;
      transition: transform 180ms cubic-bezier(0.2, 0.8, 0.2, 1), box-shadow 180ms cubic-bezier(0.2, 0.8, 0.2, 1), opacity 180ms cubic-bezier(0.2, 0.8, 0.2, 1), border-color 180ms cubic-bezier(0.2, 0.8, 0.2, 1);
      user-select: none;
    }

    .pcard-xs {
      width: 24px;
      height: 34px;
      border-radius: 4px;
    }

    .pcard-sm {
      width: 42px;
      height: 58px;
      border-radius: 6px;
    }

    .pcard-md {
      width: 56px;
      height: 78px;
      border-radius: 8px;
    }

    .pcard-lg {
      width: 72px;
      height: 100px;
      border-radius: 10px;
    }

    .pcard-face {
      appearance: none;
      margin: 0;
      padding: 0;
      background:
        radial-gradient(ellipse at 30% 20%, #FFFFFF 0%, var(--card-paper) 72%, #F1EEE7 100%);
      border: 1px solid rgba(17, 24, 39, 0.14);
      box-shadow: var(--shadow-card), inset 0 0 0 1px rgba(255, 255, 255, 0.85);
      overflow: hidden;
    }

    .pcard-face:disabled {
      cursor: default;
      opacity: 1;
    }

    .pcard-interactive {
      cursor: pointer;
    }

    .pcard-interactive:hover:not(.pcard-selected):not(.pcard-dimmed) {
      transform: translateY(-4px) rotate(var(--card-tilt, 0deg));
    }

    .pcard-selected {
      transform: translateY(-12px) rotate(var(--card-tilt, 0deg));
      border-color: var(--accent-emerald);
      box-shadow: 0 0 0 2px var(--accent-emerald), 0 10px 20px rgba(0, 0, 0, 0.55);
      z-index: 5;
    }

    .pcard-highlighted {
      border-color: var(--accent-emerald);
      box-shadow: 0 0 0 2px var(--accent-emerald), 0 8px 18px rgba(0, 0, 0, 0.5);
    }

    .pcard-dimmed {
      opacity: 0.45;
      filter: grayscale(0.25);
    }

    .pcard-red {
      color: var(--card-red);
    }

    .pcard-black {
      color: var(--card-black);
    }

    .pcard-corner {
      position: absolute;
      top: 3px;
      left: 4px;
      display: flex;
      flex-direction: column;
      align-items: center;
      line-height: 1;
      z-index: 2;
    }

    .pcard-xs .pcard-corner {
      top: 2px;
      left: 2px;
    }

    .pcard-md .pcard-corner,
    .pcard-lg .pcard-corner {
      top: 4px;
      left: 5px;
    }

    .pcard-rank {
      font-weight: 800;
      letter-spacing: -0.04em;
    }

    .pcard-xs .pcard-rank {
      font-size: 9px;
    }

    .pcard-sm .pcard-rank {
      font-size: 13px;
    }

    .pcard-md .pcard-rank {
      font-size: 16px;
    }

    .pcard-lg .pcard-rank {
      font-size: 20px;
    }

    .pcard-suit-sm {
      display: block;
      margin-top: 1px;
    }

    .pcard-xs .pcard-suit-sm {
      width: 8px;
      height: 8px;
    }

    .pcard-sm .pcard-suit-sm {
      width: 11px;
      height: 11px;
    }

    .pcard-md .pcard-suit-sm {
      width: 13px;
      height: 13px;
    }

    .pcard-lg .pcard-suit-sm {
      width: 16px;
      height: 16px;
    }

    .pcard-watermark {
      position: absolute;
      right: 3px;
      bottom: 3px;
      opacity: 0.92;
      pointer-events: none;
    }

    .pcard-xs .pcard-watermark {
      display: none;
    }

    .pcard-sm .pcard-watermark {
      width: 18px;
      height: 18px;
      right: 3px;
      bottom: 3px;
      opacity: 0.24;
    }

    .pcard-md .pcard-watermark {
      width: 30px;
      height: 30px;
      left: 50%;
      top: 58%;
      right: auto;
      bottom: auto;
      transform: translate(-50%, -50%);
      opacity: 0.2;
    }

    .pcard-lg .pcard-watermark {
      width: 38px;
      height: 38px;
      left: 50%;
      top: 55%;
      right: auto;
      bottom: auto;
      transform: translate(-50%, -50%);
      opacity: 0.2;
    }

    .pcard-corner-bottom {
      top: auto;
      left: auto;
      right: 5px;
      bottom: 4px;
      transform: rotate(180deg);
    }

    .pcard-rank-sm {
      font-size: 11px;
      font-weight: 800;
      letter-spacing: -0.04em;
      opacity: 0.72;
    }

    .pcard-lg .pcard-rank-sm {
      font-size: 13px;
    }

    .pcard-back {
      background-color: var(--card-back-primary);
      border: 1.5px solid rgba(212, 175, 55, 0.58);
      box-shadow: var(--shadow-card);
      overflow: hidden;
    }

    .pcard-back-svg {
      display: block;
      width: 100%;
      height: 100%;
    }

    .pcard-slot {
      background-color: rgba(8, 35, 27, 0.42);
      border: 1px dashed rgba(255, 255, 255, 0.2);
      box-shadow: none;
    }
  `,
})
export class PlayingCardComponent {
  readonly code = input<string>('');
  readonly faceDown = input<boolean>(false);
  readonly size = input<PlayingCardSize>('md');
  readonly selected = input<boolean>(false);
  readonly highlighted = input<boolean>(false);
  readonly dimmed = input<boolean>(false);
  readonly interactive = input<boolean>(false);
  readonly tilt = input<number>(0);
  readonly cardClick = output<string>();

  readonly patternId = `pcard-lattice-${++cardPatternSeq}`;
  readonly parsed = computed(() => parseCardCode(this.code()));

  suitLabel(suit: PlayingCardSuit): string {
    switch (suit) {
      case 'S':
        return 'qarg‘a';
      case 'H':
        return 'toppon';
      case 'D':
        return 'g‘ishtin';
      case 'C':
        return 'chillik';
    }
  }

  onSelect(): void {
    if (this.interactive() && this.code()) {
      this.cardClick.emit(this.code());
    }
  }
}

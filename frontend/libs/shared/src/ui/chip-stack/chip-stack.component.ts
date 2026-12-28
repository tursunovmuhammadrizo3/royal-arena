import { Component, computed, input } from '@angular/core';
import { formatNanoTon, parseSignedNanoTon } from '../../lib/ton.utils';

interface ChipTheme {
  top: string;
  side: string;
  stripe: string;
  inner: string;
  count: number;
}

const NANO_FACTOR = 1_000_000_000n;

function formatBigBlindValue(amountNano: bigint, bbNano: bigint): string {
  if (bbNano <= 0n) {
    return formatNanoTon(amountNano, 2);
  }
  const negative = amountNano < 0n;
  const abs = negative ? -amountNano : amountNano;
  const scaledTenths = (abs * 10n + bbNano / 2n) / bbNano;
  const whole = scaledTenths / 10n;
  const tenths = scaledTenths % 10n;
  if (tenths === 0n) {
    return `${negative ? '-' : ''}${whole}`;
  }
  return `${negative ? '-' : ''}${whole}.${tenths}`;
}

function resolveChipTheme(nano: bigint): ChipTheme {
  if (nano >= 50n * NANO_FACTOR) {
    return { top: '#241C16', side: '#0F0B08', stripe: '#F5B700', inner: '#FFE680', count: 4 };
  }
  if (nano >= 10n * NANO_FACTOR) {
    return { top: '#DC2626', side: '#7F1D1D', stripe: '#FFFFFF', inner: '#FCA5A5', count: 3 };
  }
  if (nano >= 2n * NANO_FACTOR) {
    return { top: '#00C401', side: '#006B01', stripe: '#FFFFFF', inner: '#86EFAC', count: 3 };
  }
  if (nano >= 500_000_000n) {
    return { top: '#1475E1', side: '#0B4385', stripe: '#FFFFFF', inner: '#93C5FD', count: 2 };
  }
  return { top: '#6E42E5', side: '#3B256B', stripe: '#F5B700', inner: '#DDD6FE', count: 1 };
}

@Component({
  selector: 'app-chip-stack',
  standalone: true,
  template: `
    <div
      class="chip-stack"
      [class.chip-stack-col]="orientation() === 'column'"
      [class.chip-stack-md]="size() === 'md'"
      [class.chip-stack-compact]="compact()"
    >
      <svg
        class="chip-graphic"
        [attr.width]="graphicSize()"
        [attr.height]="graphicHeight()"
        viewBox="0 0 28 28"
        aria-hidden="true"
      >
        @for (offset of chipOffsets(); track offset) {
          <g [attr.transform]="'translate(0 ' + offset + ')'">
            <ellipse cx="14" cy="18.5" rx="10.5" ry="5.1" [attr.fill]="theme().side" />
            <rect x="3.5" y="15.2" width="21" height="3.3" [attr.fill]="theme().side" />
            <rect x="5.4" y="16" width="2.2" height="2.4" rx="0.5" [attr.fill]="theme().stripe" />
            <rect x="12.9" y="16.4" width="2.2" height="2.4" rx="0.5" [attr.fill]="theme().stripe" />
            <rect x="20.4" y="16" width="2.2" height="2.4" rx="0.5" [attr.fill]="theme().stripe" />
            <ellipse cx="14" cy="15.2" rx="10.5" ry="5.1" [attr.fill]="theme().top" [attr.stroke]="theme().stripe" stroke-opacity="0.8" stroke-width="0.9" />
            <ellipse cx="14" cy="15.2" rx="6.8" ry="3.1" fill="none" [attr.stroke]="theme().inner" stroke-opacity="0.88" stroke-width="0.85" stroke-dasharray="2.4 1.8" />
            <ellipse cx="14" cy="14.6" rx="4.2" ry="1.8" fill="rgba(255,255,255,0.18)" />
          </g>
        }
      </svg>

      <div class="chip-pill">
        @if (label()) {
          <span class="chip-label">{{ label() }}</span>
        }
        <span class="chip-amount num">{{ displayText() }}</span>
        <span class="chip-unit">{{ unit() }}</span>
      </div>
    </div>
  `,
  styles: `
    :host {
      display: inline-flex;
      max-width: 100%;
    }

    .chip-stack {
      display: inline-flex;
      align-items: center;
      gap: 4px;
    }

    .chip-stack-col {
      flex-direction: column;
      gap: 2px;
    }

    .chip-graphic {
      display: block;
      flex-shrink: 0;
      filter: drop-shadow(0 3px 4px rgba(0, 0, 0, 0.55));
    }

    .chip-pill {
      display: inline-flex;
      align-items: baseline;
      gap: 3px;
      padding: 2px 8px;
      border-radius: var(--radius-pill);
      background-color: rgba(9, 16, 25, 0.86);
      box-shadow: 0 3px 10px rgba(0, 0, 0, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.12);
      backdrop-filter: blur(6px);
      -webkit-backdrop-filter: blur(6px);
      line-height: 1.25;
      white-space: nowrap;
    }

    .chip-stack-md .chip-pill {
      padding: 3px 10px;
      gap: 4px;
    }

    .chip-stack-compact .chip-pill {
      padding: 2px 6px;
    }

    .chip-label {
      font-size: 9px;
      font-weight: 700;
      color: var(--text-secondary);
      text-transform: uppercase;
      letter-spacing: 0.04em;
    }

    .chip-amount {
      font-size: 11px;
      font-weight: 800;
      color: var(--text-primary);
    }

    .chip-stack-md .chip-amount {
      font-size: 13px;
    }

    .chip-unit {
      font-size: 9px;
      font-weight: 700;
      color: var(--accent-gold);
    }

    .chip-stack-md .chip-unit {
      font-size: 10px;
    }
  `,
})
export class ChipStackComponent {
  readonly amount = input<string>('0');
  readonly unit = input<'TON' | 'BB' | 'ФИШ.'>('TON');
  readonly bigBlind = input<string>('');
  readonly label = input<string>('');
  readonly size = input<'sm' | 'md'>('sm');
  readonly compact = input<boolean>(false);
  readonly orientation = input<'row' | 'column'>('row');

  private readonly amountNano = computed(() => parseSignedNanoTon(this.amount()) ?? 0n);
  private readonly bbNano = computed(() => parseSignedNanoTon(this.bigBlind()) ?? 0n);

  readonly theme = computed(() => resolveChipTheme(this.amountNano()));

  readonly chipOffsets = computed(() => {
    const count = this.theme().count;
    const offsets: number[] = [];
    for (let i = 0; i < count; i++) {
      offsets.push(-i * 3.5);
    }
    return offsets;
  });

  readonly graphicSize = computed(() => (this.size() === 'md' ? 28 : 22));
  readonly graphicHeight = computed(() => (this.size() === 'md' ? 26 : 20));

  readonly displayText = computed(() => {
    const amt = this.amountNano();
    if (this.unit() === 'ФИШ.') {
      return formatNanoTon(amt, 0);
    }
    if (this.unit() === 'BB' && this.bbNano() > 0n) {
      return formatBigBlindValue(amt, this.bbNano());
    }
    return formatNanoTon(amt, 2);
  });
}

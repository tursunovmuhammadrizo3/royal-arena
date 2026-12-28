import { Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@shared';
import { formatTon } from '../../core/money';
import { PreActionType, RaisePresetOption, SLIDER_STEPS } from './poker-table.utils';

@Component({
  selector: 'app-poker-dock',
  standalone: true,
  imports: [FormsModule, TranslatePipe],
  template: `
    <footer class="action-dock">
      @if (!isHeroSeated()) {
        <div class="dock-guest">
          <div class="dock-guest-info">
            <span class="dock-label">{{ 'poker.choose_seat' | t }}</span>
            <span class="dock-sub num">
              @if (isFreeTable()) {
                0 TON · {{ formatChipsValue(minBuyInRaw()) }} – {{ formatChipsValue(maxBuyInRaw()) }} фишек
              } @else {
                {{ 'lobby.buy_in' | t }}: {{ formatTonValue(minBuyInRaw()) }} – {{ formatTonValue(maxBuyInRaw()) }} TON
              }
            </span>
          </div>
          <button
            type="button"
            class="btn btn-primary dock-btn"
            [disabled]="firstEmptySeatIndex() < 0"
            (click)="sitClick.emit(firstEmptySeatIndex())"
          >
            {{ firstEmptySeatIndex() >= 0 ? ('poker.sit_btn' | t) : ('poker.table_full' | t) }}
          </button>
        </div>
      } @else if (heroSittingOut()) {
        <div class="dock-guest">
          <div class="dock-guest-info">
            <span class="dock-label">{{ 'poker.paused' | t }}</span>
            <span class="dock-sub">{{ 'poker.paused_desc' | t }}</span>
          </div>
          <button type="button" class="btn btn-primary dock-btn" (click)="sitInClick.emit()">
            {{ 'poker.resume_play' | t }}
          </button>
        </div>
      } @else if (isHeroTurn()) {
        @if (showRaiseSlider()) {
          <div class="raise-controls">
            <div class="preset-row">
              @for (preset of raisePresets(); track preset.key) {
                <button
                  type="button"
                  class="preset-pill num"
                  [class.preset-active]="!preset.disabled && raiseTargetNano() === preset.targetNano"
                  [disabled]="preset.disabled"
                  (click)="presetClick.emit(preset)"
                >
                  {{ preset.label }}
                </button>
              }
            </div>
            <div class="slider-row">
              <input
                type="range"
                class="poker-range"
                [min]="0"
                [max]="sliderSteps"
                [step]="1"
                [ngModel]="raiseSliderValue()"
                (ngModelChange)="raiseSliderChange.emit($event)"
                aria-label="Raise miqdori"
              />
              <span class="slider-readout num">{{ raiseAmountText() }}</span>
            </div>
          </div>
        } @else {
          <div class="dock-hint num">
            @if (canCheck()) {
              <span>{{ 'poker.check_or_fold' | t }}</span>
            } @else {
              <span>{{ 'poker.to_call' | t: { amount: toCallText() } }}</span>
            }
          </div>
        }

        <div class="dock-btn-grid">
          <button type="button" class="btn btn-danger dock-btn dock-action-btn" (click)="foldClick.emit()">
            <span class="dock-btn-title">Fold</span>
          </button>
          <button type="button" class="btn btn-ton dock-btn dock-action-btn num" (click)="checkOrCallClick.emit()">
            @if (canCheck()) {
              <span class="dock-btn-title">Check</span>
            } @else if (isCallAllIn()) {
              <span class="dock-btn-title">All-In</span>
              <span class="dock-btn-amt num">{{ toCallText() }}</span>
            } @else {
              <span class="dock-btn-title">Call</span>
              <span class="dock-btn-amt num">{{ toCallText() }}</span>
            }
          </button>
          <button
            type="button"
            class="btn btn-primary dock-btn dock-action-btn num"
            [disabled]="!canRaise()"
            (click)="raiseClick.emit()"
          >
            @if (isRaiseAllIn()) {
              <span class="dock-btn-title">All-In</span>
              <span class="dock-btn-amt num">{{ raiseAmountText() }}</span>
            } @else if (canRaise()) {
              <span class="dock-btn-title">Raise</span>
              <span class="dock-btn-amt num">{{ raiseAmountText() }}</span>
            } @else {
              <span class="dock-btn-title">Raise</span>
            }
          </button>
        </div>
      } @else {
        <div class="dock-hint">
          <span>
            @if (handActive()) {
              {{ 'poker.wait_turn' | t }}
            } @else {
              {{ 'poker.wait_next_hand' | t }}
            }
          </span>
        </div>
        <div class="dock-btn-grid">
          <button
            type="button"
            class="pre-btn"
            [class.pre-active]="preAction() === 'check_fold'"
            (click)="preActionClick.emit('check_fold')"
          >
            Check / Fold
          </button>
          <button
            type="button"
            class="pre-btn"
            [class.pre-active]="preAction() === 'check_only'"
            (click)="preActionClick.emit('check_only')"
          >
            Check
          </button>
          <button
            type="button"
            class="pre-btn"
            [class.pre-active]="preAction() === 'call_any'"
            (click)="preActionClick.emit('call_any')"
          >
            {{ 'poker.call_any' | t }}
          </button>
        </div>
      }
    </footer>
  `,
  styles: `
    .action-dock {
      min-height: 130px;
      padding: 8px 10px max(10px, env(safe-area-inset-bottom));
      border-top: none;
      background: var(--header-glass);
      box-shadow: 0 -8px 26px rgba(0, 0, 0, 0.44);
      backdrop-filter: blur(12px);
      -webkit-backdrop-filter: blur(12px);
      display: flex;
      flex-direction: column;
      justify-content: flex-end;
      gap: 8px;
      flex-shrink: 0;
    }

    .dock-guest,
    .preset-row,
    .slider-row {
      display: flex;
      align-items: center;
      gap: 6px;
    }

    .dock-guest {
      justify-content: space-between;
      gap: 10px;
      margin: auto 0;
    }

    .dock-guest-info,
    .raise-controls {
      display: flex;
      flex-direction: column;
      gap: 2px;
      min-width: 0;
    }

    .raise-controls {
      gap: 6px;
    }

    .dock-label {
      font-size: 14px;
      font-weight: 700;
    }

    .dock-sub,
    .dock-hint {
      font-size: 11px;
      color: var(--text-secondary);
    }

    .dock-hint {
      text-align: center;
      font-weight: 600;
    }

    .preset-pill,
    .pre-btn {
      border: 1px solid var(--border-subtle);
      background: var(--bg-elevated);
      color: var(--text-secondary);
      font-weight: 700;
      cursor: pointer;
    }

    .preset-pill {
      flex: 1;
      min-height: 28px;
      padding: 0 6px;
      border-radius: var(--radius-pill);
      font-size: 11px;
    }

    .preset-pill:disabled {
      opacity: 0.35;
      cursor: not-allowed;
    }

    .preset-active {
      border-color: var(--accent-emerald);
      background: var(--accent-emerald-bg);
      color: var(--accent-emerald);
    }

    .poker-range {
      flex: 1;
      accent-color: var(--accent-emerald);
    }

    .slider-readout {
      min-width: 72px;
      text-align: right;
      font-size: 12px;
      font-weight: 700;
      color: var(--accent-emerald);
    }

    .dock-btn-grid {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 6px;
    }

    .dock-btn,
    .pre-btn {
      min-height: 48px;
      padding: 0 8px;
      font-size: 12px;
    }

    .dock-action-btn {
      flex-direction: column;
      gap: 2px;
      line-height: 1.05;
    }

    .dock-btn-title {
      font-size: 13px;
      font-weight: 700;
    }

    .dock-btn-amt {
      font-size: 10px;
      font-weight: 700;
      opacity: 0.9;
      white-space: nowrap;
    }

    .pre-btn {
      border-radius: var(--radius-md);
    }

    .pre-active {
      border-color: var(--accent-ton);
      background: rgba(42, 171, 238, 0.16);
      color: var(--accent-ton);
    }
  `,
})
export class PokerDockComponent {
  readonly sliderSteps = SLIDER_STEPS;

  readonly isFreeTable = input<boolean>(false);
  readonly isHeroSeated = input<boolean>(false);
  readonly heroSittingOut = input<boolean>(false);
  readonly isHeroTurn = input<boolean>(false);
  readonly handActive = input<boolean>(false);
  readonly firstEmptySeatIndex = input<number>(-1);
  readonly minBuyInRaw = input<string>('0');
  readonly maxBuyInRaw = input<string>('0');

  readonly showRaiseSlider = input<boolean>(false);
  readonly raisePresets = input<RaisePresetOption[]>([]);
  readonly raiseTargetNano = input<bigint>(0n);
  readonly raiseSliderValue = input<number>(0);
  readonly raiseAmountText = input<string>('0.00 TON');
  readonly toCallText = input<string>('0.00 TON');
  readonly canCheck = input<boolean>(false);
  readonly canRaise = input<boolean>(false);
  readonly isCallAllIn = input<boolean>(false);
  readonly isRaiseAllIn = input<boolean>(false);
  readonly preAction = input<PreActionType>(null);

  readonly sitClick = output<number>();
  readonly sitInClick = output<void>();
  readonly presetClick = output<RaisePresetOption>();
  readonly raiseSliderChange = output<number>();
  readonly foldClick = output<void>();
  readonly checkOrCallClick = output<void>();
  readonly raiseClick = output<void>();
  readonly preActionClick = output<Exclude<PreActionType, null>>();

  formatTonValue(raw: string | undefined | null): string {
    return formatTon(raw);
  }

  formatChipsValue(raw: string | undefined | null): string {
    return formatTon(raw, 0);
  }
}

import { CommonModule } from '@angular/common';
import { Component, computed, effect, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HeadsUpPokerState, PlayingCardComponent } from '@shared';
import { formatStreetUz } from '../poker-table/poker-table.utils';

@Component({
  selector: 'app-poker-table',
  standalone: true,
  imports: [CommonModule, FormsModule, PlayingCardComponent],
  template: `
    <div class="space-y-4">
      <div class="flex items-center justify-between rounded-2xl border border-slate-800 bg-slate-900 px-3 py-2 text-xs">
        <span class="text-slate-300">Qo‘l #{{ state().hand_number }}</span>
        <span class="rounded-md bg-sky-500/15 px-2 py-0.5 font-semibold uppercase text-sky-300">
          {{ streetLabel() }}
        </span>
        <span class="text-slate-400">Blaynd: {{ state().small_blind }}/{{ state().big_blind }}</span>
      </div>

      <div class="rounded-3xl border border-emerald-800/60 bg-gradient-to-b from-emerald-950/70 to-emerald-900/40 p-4 space-y-5 shadow-xl">
        <div class="flex flex-col items-center gap-2">
          <div class="flex items-center gap-3 text-xs">
            <span class="rounded-full bg-slate-950/80 px-3 py-1 font-semibold text-slate-200">
              Raqib: {{ state().opponent_chips }} chip
            </span>
            @if (state().opponent_street_bet > 0) {
              <span class="rounded-full bg-amber-500/20 px-2.5 py-0.5 font-semibold text-amber-300">
                Stavka: {{ state().opponent_street_bet }}
              </span>
            }
          </div>

          <div class="flex justify-center gap-2">
            @if (opponentHoleCards().length === 2) {
              @for (code of opponentHoleCards(); track code) {
                <app-playing-card [code]="code" size="sm" />
              }
            } @else {
              <app-playing-card [faceDown]="true" size="sm" />
              <app-playing-card [faceDown]="true" size="sm" />
            }
          </div>
        </div>

        <div class="space-y-2.5 rounded-2xl border border-emerald-700/40 bg-emerald-950/50 py-4 px-3 text-center">
          <p class="text-xs font-bold uppercase tracking-wider text-amber-300">
            Bank: {{ state().pot }} chip
          </p>
          <div class="flex justify-center gap-1.5">
            @for (idx of [0, 1, 2, 3, 4]; track idx) {
              <app-playing-card [code]="communityCards()[idx] ?? ''" size="sm" />
            }
          </div>
        </div>

        @if (state().last_showdown; as sd) {
          <div class="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-center text-[11px] text-amber-200">
            @if (sd.is_split_pot) {
              Oxirgi ochilish: Bo‘lingan bank ({{ sd.pot }} chip)
            } @else {
              Oxirgi ochilish: G‘olib ID {{ sd.winner_id }} ({{ sd.pot }} chip)
            }
          </div>
        }

        <div class="flex flex-col items-center gap-2">
          <div class="flex justify-center gap-2.5">
            @for (code of myHoleCards(); track code) {
              <app-playing-card [code]="code" size="lg" />
            }
          </div>
          <div class="flex items-center gap-3 text-xs">
            <span class="rounded-full bg-slate-950/80 px-3 py-1 font-semibold text-emerald-400">
              Siz: {{ state().your_chips }} chip
            </span>
            @if (state().your_street_bet > 0) {
              <span class="rounded-full bg-sky-500/20 px-2.5 py-0.5 font-semibold text-sky-300">
                Stavka: {{ state().your_street_bet }}
              </span>
            }
          </div>
        </div>
      </div>

      @if (isMyTurn()) {
        <div class="space-y-2.5 rounded-2xl border border-slate-800 bg-slate-900 p-3">
          @if (canRaise()) {
            <div class="space-y-1.5">
              <div class="flex justify-between text-xs">
                <span class="text-slate-400">Raise miqdori</span>
                <span class="font-bold text-emerald-400">{{ raiseAmount() }} chip</span>
              </div>
              <input
                type="range"
                [min]="minRaiseTarget()"
                [max]="maxRaiseTarget()"
                [step]="1"
                [ngModel]="raiseAmount()"
                (ngModelChange)="raiseAmount.set($event)"
                class="w-full accent-emerald-500"
              />
            </div>
          }

          <div class="grid grid-cols-2 gap-2">
            <button
              type="button"
              (click)="emitAction('fold')"
              class="rounded-xl border border-rose-500/40 bg-rose-500/15 py-2.5 text-sm font-semibold text-rose-300"
            >
              Fold
            </button>
            @if (state().to_call > 0) {
              <button
                type="button"
                (click)="emitAction('call')"
                class="rounded-xl bg-sky-500 py-2.5 text-sm font-semibold text-slate-950"
              >
                Call {{ state().to_call }}
              </button>
            } @else {
              <button
                type="button"
                (click)="emitAction('check')"
                class="rounded-xl bg-sky-500 py-2.5 text-sm font-semibold text-slate-950"
              >
                Check
              </button>
            }
            @if (canRaise()) {
              <button
                type="button"
                (click)="emitRaise()"
                class="rounded-xl bg-emerald-500 py-2.5 text-sm font-semibold text-slate-950"
              >
                Raise {{ raiseAmount() }}
              </button>
            }
            <button
              type="button"
              [class.col-span-2]="!canRaise()"
              (click)="emitAction('all_in')"
              class="rounded-xl bg-amber-400 py-2.5 text-sm font-semibold text-slate-950"
            >
              All-in ({{ state().your_chips }})
            </button>
          </div>
        </div>
      } @else {
        <div class="rounded-xl border border-slate-800 bg-slate-900 py-3 text-center text-xs text-slate-400">
          Raqib harakatini kuting...
        </div>
      }
    </div>
  `,
})
export class PokerTableComponent {
  readonly state = input.required<HeadsUpPokerState>();
  readonly myUserId = input.required<number>();
  readonly moveSubmitted = output<{ action: 'fold' | 'check' | 'call' | 'raise' | 'all_in'; amount?: number }>();

  readonly raiseAmount = signal<number>(0);

  readonly isMyTurn = computed(() => this.state().current_turn === this.myUserId() && !this.state().finished);
  readonly minRaiseTarget = computed(() => this.state().current_bet + this.state().min_raise);
  readonly maxRaiseTarget = computed(() => this.state().your_chips + this.state().your_street_bet);
  readonly canRaise = computed(
    () => this.state().your_chips > 0 && this.maxRaiseTarget() > this.state().current_bet && this.maxRaiseTarget() >= this.minRaiseTarget(),
  );

  readonly streetLabel = computed(() => formatStreetUz(this.state().street));
  readonly communityCards = computed<string[]>(() => this.state().community ?? []);
  readonly myHoleCards = computed<string[]>(() => this.state().hole_cards ?? []);
  readonly opponentHoleCards = computed<string[]>(() => this.state().opponent_hole_cards ?? []);

  constructor() {
    effect(() => {
      const min = this.minRaiseTarget();
      const max = this.maxRaiseTarget();
      const current = this.raiseAmount();
      if (current < min || current > max) {
        this.raiseAmount.set(Math.max(min, Math.min(max, min)));
      }
    });
  }

  emitAction(action: 'fold' | 'check' | 'call' | 'all_in'): void {
    this.moveSubmitted.emit({ action });
  }

  emitRaise(): void {
    this.moveSubmitted.emit({ action: 'raise', amount: Number(this.raiseAmount()) });
  }
}

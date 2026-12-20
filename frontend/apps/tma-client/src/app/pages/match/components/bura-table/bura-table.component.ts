import { Component, OnDestroy, computed, effect, inject, input, output, signal } from '@angular/core';
import { BuraState, PlayingCardComponent } from '@shared';
import { TelegramService } from '../../../../core/telegram.service';
import { buraCardPoints, isRedSuit, parseCardDisplay, suitLabelUz } from '../../card-utils';
import { SuitIconComponent } from '../suit-icon/suit-icon.component';

interface FanCard {
  idx: number;
  code: string;
  tilt: number;
  drop: number;
}

function fanMetrics(index: number, total: number, maxTilt: number, maxDrop: number): { tilt: number; drop: number } {
  if (total <= 1) {
    return { tilt: 0, drop: 0 };
  }
  const mid = (total - 1) / 2;
  const ratio = (index - mid) / mid;
  return {
    tilt: Number((ratio * maxTilt).toFixed(1)),
    drop: Math.round(Math.abs(ratio) * maxDrop),
  };
}

@Component({
  selector: 'app-bura-table',
  standalone: true,
  imports: [PlayingCardComponent, SuitIconComponent],
  templateUrl: './bura-table.component.html',
  styleUrl: './bura-table.component.scss',
})
export class BuraTableComponent implements OnDestroy {
  private readonly telegram = inject(TelegramService);

  readonly state = input.required<BuraState>();
  readonly myUserId = input.required<number>();
  readonly isSpectator = input<boolean>(false);
  readonly moveSubmitted = output<{
    action: 'attack' | 'defend' | 'declare_win' | 'declare_bura';
    cards?: string[];
    take?: boolean;
  }>();

  readonly selectedCards = signal<string[]>([]);
  readonly hint = signal<string>('');
  readonly confirmingDeclare31 = signal<boolean>(false);

  private confirmTimer: ReturnType<typeof setTimeout> | null = null;
  private lastStateKey = '';

  readonly isMyTurn = computed(
    () => !this.isSpectator() && this.state().current_turn === this.myUserId() && !this.state().finished,
  );
  readonly trumpSuitName = computed(() => suitLabelUz(this.state().trump_suit));
  readonly isTrumpRed = computed(() => isRedSuit(this.state().trump_suit));

  readonly phaseLabel = computed(() => {
    switch (this.state().phase) {
      case 'attack':
        return 'Hujum bosqichi';
      case 'defend':
        return 'Himoya bosqichi';
      default:
        return 'Yakunlangan';
    }
  });

  readonly opponentFan = computed<FanCard[]>(() => {
    const count = Math.max(0, this.state().opponent_card_count ?? 0);
    return Array.from({ length: count }, (_, idx) => ({
      idx,
      code: '',
      ...fanMetrics(idx, count, 10, 4),
    }));
  });

  readonly attackFan = computed<FanCard[]>(() => {
    const cards = this.state().attack_cards ?? [];
    return cards.map((code, idx) => ({
      idx,
      code,
      ...fanMetrics(idx, cards.length, 7, 3),
    }));
  });

  readonly handFan = computed<FanCard[]>(() => {
    const cards = this.state().hand ?? [];
    return cards.map((code, idx) => ({
      idx,
      code,
      ...fanMetrics(idx, cards.length, 8, 6),
    }));
  });

  readonly deckLayers = computed<number[]>(() => {
    const remaining = Math.max(0, this.state().deck_count - 1);
    const visual = Math.min(3, remaining);
    return Array.from({ length: visual }, (_, idx) => idx);
  });

  readonly handPointSum = computed(() =>
    (this.state().hand ?? []).reduce((acc, code) => acc + buraCardPoints(code), 0),
  );

  constructor() {
    effect(() => {
      const s = this.state();
      const key = `${s.phase}|${s.current_turn}|${(s.hand ?? []).join(',')}|${(s.attack_cards ?? []).join(',')}|${s.tricks_played}`;
      if (key !== this.lastStateKey) {
        this.lastStateKey = key;
        this.selectedCards.set([]);
        this.hint.set('');
        this.clearConfirmTimer();
      }
    });
  }

  ngOnDestroy(): void {
    this.clearConfirmTimer();
  }

  isSelected(code: string): boolean {
    return this.selectedCards().includes(code);
  }

  toggleCard(code: string): void {
    if (!this.isMyTurn()) {
      return;
    }
    this.hint.set('');
    this.clearConfirmTimer();
    this.telegram.haptic('light');
    this.selectedCards.update((prev) =>
      prev.includes(code) ? prev.filter((item) => item !== code) : [...prev, code],
    );
  }

  playAttack(): void {
    const cards = this.selectedCards();
    if (cards.length < 1 || cards.length > 3) {
      this.telegram.haptic('error');
      this.hint.set('1–3 ta karta tanlang.');
      return;
    }
    const suits = new Set(cards.map((code) => parseCardDisplay(code).suit));
    if (suits.size > 1) {
      this.telegram.haptic('error');
      this.hint.set('Bir nechta hujum kartalari bir xil mastda bo‘lishi kerak.');
      return;
    }
    this.telegram.haptic('medium');
    this.moveSubmitted.emit({ action: 'attack', cards });
    this.selectedCards.set([]);
  }

  playDefend(take: boolean): void {
    const cards = this.selectedCards();
    if (cards.length !== this.state().attack_cards.length) {
      this.telegram.haptic('error');
      this.hint.set(`Aniq ${this.state().attack_cards.length} ta karta tanlang.`);
      return;
    }
    this.telegram.haptic('medium');
    this.moveSubmitted.emit({ action: 'defend', cards, take });
    this.selectedCards.set([]);
  }

  onDeclare31Click(): void {
    if (this.state().own_points >= 31 || this.state().can_declare_bura) {
      this.declareWin();
      return;
    }
    if (this.confirmingDeclare31()) {
      this.clearConfirmTimer();
      this.declareWin();
      return;
    }
    this.telegram.haptic('light');
    this.confirmingDeclare31.set(true);
    this.hint.set('31 ochkodan kam — xato e’lon yutqazishga olib keladi. Tasdiqlash uchun yana bosing.');
    this.confirmTimer = setTimeout(() => {
      this.confirmingDeclare31.set(false);
    }, 4000);
  }

  declareWin(): void {
    this.clearConfirmTimer();
    this.telegram.haptic('medium');
    this.moveSubmitted.emit({ action: 'declare_win' });
    this.selectedCards.set([]);
  }

  private clearConfirmTimer(): void {
    this.confirmingDeclare31.set(false);
    if (this.confirmTimer !== null) {
      clearTimeout(this.confirmTimer);
      this.confirmTimer = null;
    }
  }
}

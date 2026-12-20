import { Component, OnDestroy, OnInit, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';
import {
  AvatarTimerComponent,
  BottomSheetComponent,
  BuraState,
  CheckersState,
  ChessState,
  GameCode,
  TranslatePipe,
} from '@shared';
import { GAME_LABELS, SessionService } from '../../core/session.service';
import { TelegramService } from '../../core/telegram.service';
import { BuraTableComponent } from '../match/components/bura-table/bura-table.component';
import { CheckersBoardComponent } from '../match/components/checkers-board/checkers-board.component';
import { ChessBoardComponent } from '../match/components/chess-board/chess-board.component';
import { BuraMoveInput, PRACTICE_BOT_ID, PRACTICE_HUMAN_ID, PracticeBuraEngine } from './practice-bura.engine';
import { PracticeCheckersEngine } from './practice-checkers.engine';
import { PracticeChessEngine } from './practice-chess.engine';

interface PracticeResult {
  outcome: 'win' | 'loss' | 'draw';
  title: string;
  subtitle: string;
}

const SUPPORTED_GAMES: readonly GameCode[] = ['bura', 'checkers', 'chess'];

@Component({
  selector: 'app-practice',
  standalone: true,
  imports: [
    RouterLink,
    AvatarTimerComponent,
    BottomSheetComponent,
    BuraTableComponent,
    CheckersBoardComponent,
    ChessBoardComponent,
    TranslatePipe,
  ],
  templateUrl: './practice.component.html',
  styleUrl: './practice.component.scss',
})
export class PracticeComponent implements OnInit, OnDestroy {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly telegram = inject(TelegramService);
  readonly session = inject(SessionService);

  readonly humanId = PRACTICE_HUMAN_ID;
  readonly supportedGames = SUPPORTED_GAMES;

  private readonly buraEngine = new PracticeBuraEngine();
  private readonly checkersEngine = new PracticeCheckersEngine();
  private readonly chessEngine = new PracticeChessEngine();

  private routeSub: Subscription | null = null;
  private botTimer: ReturnType<typeof setTimeout> | null = null;
  private errorTimer: ReturnType<typeof setTimeout> | null = null;

  readonly gameCode = signal<GameCode>('bura');
  readonly buraState = signal<BuraState>(this.buraEngine.getState());
  readonly checkersState = signal<CheckersState>(this.checkersEngine.getState());
  readonly chessState = signal<ChessState>(this.chessEngine.getState());
  readonly moveError = signal<string>('');
  readonly finishedResult = signal<PracticeResult | null>(null);
  readonly resultOpen = signal<boolean>(false);

  readonly activeTurn = computed(() => {
    switch (this.gameCode()) {
      case 'bura':
        return this.buraState().current_turn;
      case 'checkers':
        return this.checkersState().current_turn;
      case 'chess':
        return this.chessState().current_turn;
      default:
        return 0;
    }
  });

  readonly isHumanTurn = computed(() => !this.finishedResult() && this.activeTurn() === PRACTICE_HUMAN_ID);
  readonly isBotTurn = computed(() => !this.finishedResult() && this.activeTurn() === PRACTICE_BOT_ID);

  readonly turnStatusLabel = computed(() => {
    if (this.finishedResult()) {
      return 'O‘yin yakunlandi';
    }
    return this.isHumanTurn() ? 'Sizning navbatingiz' : 'Bot o‘ylamoqda';
  });

  ngOnInit(): void {
    this.routeSub = this.route.paramMap.subscribe((params) => {
      const raw = (params.get('game') ?? 'bura').toLowerCase();
      const next: GameCode =
        raw === 'checkers' || raw === 'chess' || raw === 'poker' ? raw : 'bura';
      this.gameCode.set(next);
      this.resetGame();
    });
  }

  ngOnDestroy(): void {
    this.routeSub?.unsubscribe();
    this.clearTimers();
  }

  labelFor(code: GameCode): string {
    return GAME_LABELS[code] ?? code;
  }

  switchGame(code: GameCode): void {
    this.telegram.haptic('light');
    if (code === this.gameCode()) {
      this.resetGame();
      return;
    }
    void this.router.navigate(['/practice', code]);
  }

  resetGame(): void {
    this.clearTimers();
    this.moveError.set('');
    this.finishedResult.set(null);
    this.resultOpen.set(false);
    this.buraEngine.reset();
    this.checkersEngine.reset();
    this.chessEngine.reset();
    this.syncState();
  }

  onBuraMove(move: BuraMoveInput): void {
    const err = this.buraEngine.applyMove(PRACTICE_HUMAN_ID, move);
    if (err) {
      this.showError(err);
      return;
    }
    this.syncState();
    this.scheduleBotIfNeeded();
  }

  onCheckersMove(move: { from: [number, number]; to: [number, number] }): void {
    const err = this.checkersEngine.applyMove(PRACTICE_HUMAN_ID, move.from, move.to);
    if (err) {
      this.showError(err);
      return;
    }
    this.syncState();
    this.scheduleBotIfNeeded();
  }

  onChessMove(move: { from: string; to: string; promotion: string }): void {
    const err = this.chessEngine.applyMove(PRACTICE_HUMAN_ID, move.from, move.to, move.promotion);
    if (err) {
      this.showError(err);
      return;
    }
    this.syncState();
    this.scheduleBotIfNeeded();
  }

  private syncState(): void {
    const code = this.gameCode();
    if (code === 'bura') {
      const s = this.buraEngine.getState();
      this.buraState.set(s);
      if (s.finished) {
        this.finishWith(s.winner_id, !!s.is_draw, 'Bura mashq o‘yini yakunlandi.');
      }
      return;
    }
    if (code === 'checkers') {
      const s = this.checkersEngine.getState();
      this.checkersState.set(s);
      if (s.finished) {
        this.finishWith(s.winner_id, false, 'Shashka mashq o‘yini yakunlandi.');
      }
      return;
    }
    if (code === 'chess') {
      const s = this.chessEngine.getState();
      this.chessState.set(s);
      if (s.finished) {
        const subtitle =
          s.outcome === 'checkmate'
            ? 'Shax va mot!'
            : s.outcome === 'stalemate'
              ? 'Pat — yurish qolmadi.'
              : 'Shaxmat mashq o‘yini yakunlandi.';
        this.finishWith(s.winner_id, !!s.is_draw, subtitle);
      }
    }
  }

  private scheduleBotIfNeeded(delayMs = 520): void {
    if (this.finishedResult() || this.activeTurn() !== PRACTICE_BOT_ID) {
      return;
    }
    if (this.botTimer !== null) {
      clearTimeout(this.botTimer);
    }
    this.botTimer = setTimeout(() => {
      this.botTimer = null;
      const code = this.gameCode();
      if (code === 'bura') {
        this.buraEngine.makeBotMove();
        this.syncState();
        this.scheduleBotIfNeeded(480);
        return;
      }
      if (code === 'checkers') {
        const continueChain = this.checkersEngine.makeBotStep();
        this.syncState();
        if (continueChain) {
          this.scheduleBotIfNeeded(420);
        }
        return;
      }
      if (code === 'chess') {
        this.chessEngine.makeBotMove();
        this.syncState();
      }
    }, delayMs);
  }

  private finishWith(winnerId: number | undefined, isDraw: boolean, subtitle: string): void {
    if (this.finishedResult()) {
      return;
    }
    let outcome: 'win' | 'loss' | 'draw' = 'loss';
    let title = 'Mag‘lubiyat';
    if (isDraw) {
      outcome = 'draw';
      title = 'Durrang';
      this.telegram.haptic('medium');
    } else if (winnerId === PRACTICE_HUMAN_ID) {
      outcome = 'win';
      title = 'G‘alaba!';
      this.telegram.haptic('success');
    } else {
      this.telegram.haptic('error');
    }
    this.finishedResult.set({ outcome, title, subtitle });
    this.resultOpen.set(true);
  }

  private showError(message: string): void {
    this.telegram.haptic('error');
    this.moveError.set(message);
    if (this.errorTimer !== null) {
      clearTimeout(this.errorTimer);
    }
    this.errorTimer = setTimeout(() => {
      this.moveError.set('');
    }, 3000);
  }

  private clearTimers(): void {
    if (this.botTimer !== null) {
      clearTimeout(this.botTimer);
      this.botTimer = null;
    }
    if (this.errorTimer !== null) {
      clearTimeout(this.errorTimer);
      this.errorTimer = null;
    }
  }
}

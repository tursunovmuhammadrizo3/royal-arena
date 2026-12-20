import { Component, OnDestroy, computed, effect, inject, input, output, signal } from '@angular/core';
import { BottomSheetComponent, ChessState } from '@shared';
import { TelegramService } from '../../../../core/telegram.service';
import { ChessPieceComponent } from './chess-piece.component';

const URGENT_THRESHOLD_MS = 20_000;

function formatChessClock(rawMs: number): string {
  const clamped = Math.max(0, rawMs);
  if (clamped < 10_000) {
    const secs = Math.floor(clamped / 1000);
    const tenths = Math.floor((clamped % 1000) / 100);
    return `00:0${secs}.${tenths}`;
  }
  const totalSec = Math.ceil(clamped / 1000);
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

const FILES = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];
const START_COUNTS: Record<string, number> = {
  q: 1,
  r: 2,
  b: 2,
  n: 2,
  p: 8,
};
const PIECE_VALUES: Record<string, number> = {
  q: 9,
  r: 5,
  b: 3,
  n: 3,
  p: 1,
};
const PIECE_ORDER = ['q', 'r', 'b', 'n', 'p'];

function parseFenBoard(fen: string): string[][] {
  const empty = Array.from({ length: 8 }, () => Array<string>(8).fill(''));
  if (!fen) {
    return empty;
  }
  const placement = fen.split(' ')[0];
  const rows = placement.split('/');
  if (rows.length !== 8) {
    return empty;
  }
  for (let r = 0; r < 8; r++) {
    let c = 0;
    for (const ch of rows[r]) {
      const digit = Number(ch);
      if (digit >= 1 && digit <= 8) {
        c += digit;
      } else if (c < 8) {
        empty[r][c] = ch;
        c++;
      }
    }
  }
  return empty;
}

function parseFenTurn(fen: string): 'white' | 'black' {
  const turnToken = fen.split(' ')[1];
  return turnToken === 'b' ? 'black' : 'white';
}

function computeChangedSquares(prev: string[][] | null, next: string[][]): Set<string> {
  const changed = new Set<string>();
  if (!prev || prev.length !== 8 || next.length !== 8) {
    return changed;
  }
  for (let r = 0; r < 8; r++) {
    for (let c = 0; c < 8; c++) {
      if ((prev[r]?.[c] ?? '') !== (next[r]?.[c] ?? '')) {
        changed.add(`${FILES[c]}${8 - r}`);
      }
    }
  }
  return changed.size <= 4 ? changed : new Set<string>();
}

function computeCapturedInfo(board: string[][]): {
  whiteCaptured: string[];
  blackCaptured: string[];
  whiteAdvantage: number;
  blackAdvantage: number;
} {
  const aliveWhite: Record<string, number> = { q: 0, r: 0, b: 0, n: 0, p: 0 };
  const aliveBlack: Record<string, number> = { q: 0, r: 0, b: 0, n: 0, p: 0 };

  for (const row of board) {
    for (const piece of row) {
      if (!piece) {
        continue;
      }
      const lower = piece.toLowerCase();
      if (!(lower in START_COUNTS)) {
        continue;
      }
      if (piece === piece.toUpperCase()) {
        aliveWhite[lower]++;
      } else {
        aliveBlack[lower]++;
      }
    }
  }

  const whiteCaptured: string[] = [];
  const blackCaptured: string[] = [];
  let whiteMaterial = 0;
  let blackMaterial = 0;

  for (const kind of PIECE_ORDER) {
    whiteMaterial += aliveWhite[kind] * PIECE_VALUES[kind];
    blackMaterial += aliveBlack[kind] * PIECE_VALUES[kind];

    const missingBlack = Math.max(0, START_COUNTS[kind] - aliveBlack[kind]);
    for (let i = 0; i < missingBlack; i++) {
      whiteCaptured.push(kind);
    }

    const missingWhite = Math.max(0, START_COUNTS[kind] - aliveWhite[kind]);
    for (let i = 0; i < missingWhite; i++) {
      blackCaptured.push(kind.toUpperCase());
    }
  }

  const diff = whiteMaterial - blackMaterial;
  return {
    whiteCaptured,
    blackCaptured,
    whiteAdvantage: diff > 0 ? diff : 0,
    blackAdvantage: diff < 0 ? -diff : 0,
  };
}

@Component({
  selector: 'app-chess-board',
  standalone: true,
  imports: [ChessPieceComponent, BottomSheetComponent],
  templateUrl: './chess-board.component.html',
  styleUrl: './chess-board.component.scss',
})
export class ChessBoardComponent implements OnDestroy {
  private readonly telegram = inject(TelegramService);

  readonly state = input.required<ChessState>();
  readonly myUserId = input.required<number>();
  readonly isSpectator = input<boolean>(false);
  readonly moveSubmitted = output<{ from: string; to: string; promotion: string }>();

  readonly selectedSquare = signal<string | null>(null);
  readonly pendingPromotion = signal<{ from: string; to: string } | null>(null);
  readonly lastMoveSquares = signal<Set<string>>(new Set<string>());
  readonly liveNowMs = signal<number>(Date.now());

  private previousBoard: string[][] | null = null;
  private lastMoveCount = -1;
  private clockTimer: ReturnType<typeof setInterval> | null = null;
  private snapshotReceivedAtMs = Date.now();
  private snapshotBaseWhiteMs = 0;
  private snapshotBaseBlackMs = 0;
  private snapshotTurnColor: 'white' | 'black' = 'white';
  private snapshotHasClocks = false;
  private snapshotFinished = false;

  readonly promotionOptions = [
    { code: 'q', label: 'Farzin' },
    { code: 'r', label: 'Rux' },
    { code: 'b', label: 'Fil' },
    { code: 'n', label: 'Ot' },
  ];

  readonly isMyTurn = computed(
    () =>
      !this.isSpectator() &&
      this.state().your_color !== 'spectator' &&
      this.state().current_turn === this.myUserId() &&
      !this.state().finished,
  );
  readonly hasClocks = computed(() => {
    const s = this.state();
    return Boolean((s.time_control_sec ?? 0) > 0 || (s.white_time_ms ?? 0) > 0 || (s.black_time_ms ?? 0) > 0);
  });
  readonly whiteClockMs = computed(() => {
    this.liveNowMs();
    if (!this.snapshotHasClocks) {
      return 0;
    }
    if (this.snapshotFinished || this.snapshotTurnColor !== 'white') {
      return Math.max(0, this.snapshotBaseWhiteMs);
    }
    const elapsed = Math.max(0, this.liveNowMs() - this.snapshotReceivedAtMs);
    return Math.max(0, this.snapshotBaseWhiteMs - elapsed);
  });
  readonly blackClockMs = computed(() => {
    this.liveNowMs();
    if (!this.snapshotHasClocks) {
      return 0;
    }
    if (this.snapshotFinished || this.snapshotTurnColor !== 'black') {
      return Math.max(0, this.snapshotBaseBlackMs);
    }
    const elapsed = Math.max(0, this.liveNowMs() - this.snapshotReceivedAtMs);
    return Math.max(0, this.snapshotBaseBlackMs - elapsed);
  });
  readonly topIsWhite = computed(() => this.state().your_color === 'black');
  readonly topClockText = computed(() =>
    formatChessClock(this.topIsWhite() ? this.whiteClockMs() : this.blackClockMs()),
  );
  readonly bottomClockText = computed(() =>
    formatChessClock(this.topIsWhite() ? this.blackClockMs() : this.whiteClockMs()),
  );
  readonly topClockActive = computed(
    () => !this.state().finished && (this.topIsWhite() ? this.turnColor() === 'white' : this.turnColor() === 'black'),
  );
  readonly bottomClockActive = computed(
    () => !this.state().finished && (this.topIsWhite() ? this.turnColor() === 'black' : this.turnColor() === 'white'),
  );
  readonly topClockUrgent = computed(
    () => (this.topIsWhite() ? this.whiteClockMs() : this.blackClockMs()) < URGENT_THRESHOLD_MS,
  );
  readonly bottomClockUrgent = computed(
    () => (this.topIsWhite() ? this.blackClockMs() : this.whiteClockMs()) < URGENT_THRESHOLD_MS,
  );
  readonly rowOrder = computed(() =>
    this.state().your_color === 'black' ? [7, 6, 5, 4, 3, 2, 1, 0] : [0, 1, 2, 3, 4, 5, 6, 7],
  );
  readonly colOrder = computed(() =>
    this.state().your_color === 'black' ? [7, 6, 5, 4, 3, 2, 1, 0] : [0, 1, 2, 3, 4, 5, 6, 7],
  );

  readonly roleLabel = computed(() => {
    const color = this.state().your_color;
    if (color === 'white') {
      return 'Siz: Oq';
    }
    if (color === 'black') {
      return 'Siz: Qora';
    }
    return 'Tomoshabin';
  });

  readonly board = computed<string[][]>(() => parseFenBoard(this.state().fen));
  readonly turnColor = computed<'white' | 'black'>(() => parseFenTurn(this.state().fen));

  readonly checkedKingSquare = computed<string | null>(() => {
    if (!this.state().in_check) {
      return null;
    }
    const targetKing = this.turnColor() === 'white' ? 'K' : 'k';
    const b = this.board();
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 8; c++) {
        if (b[r]?.[c] === targetKing) {
          return this.squareName(r, c);
        }
      }
    }
    return null;
  });

  readonly legalTargets = computed<Set<string>>(() => {
    const from = this.selectedSquare();
    const targets = new Set<string>();
    if (!from || !this.isMyTurn()) {
      return targets;
    }
    for (const uci of this.state().legal_moves ?? []) {
      if (uci.startsWith(from) && uci.length >= 4) {
        targets.add(uci.slice(2, 4));
      }
    }
    return targets;
  });

  readonly materialInfo = computed(() => computeCapturedInfo(this.board()));

  readonly topCapturedPieces = computed(() =>
    this.state().your_color === 'black'
      ? this.materialInfo().whiteCaptured
      : this.materialInfo().blackCaptured,
  );

  readonly bottomCapturedPieces = computed(() =>
    this.state().your_color === 'black'
      ? this.materialInfo().blackCaptured
      : this.materialInfo().whiteCaptured,
  );

  readonly topAdvantage = computed(() =>
    this.state().your_color === 'black'
      ? this.materialInfo().whiteAdvantage
      : this.materialInfo().blackAdvantage,
  );

  readonly bottomAdvantage = computed(() =>
    this.state().your_color === 'black'
      ? this.materialInfo().blackAdvantage
      : this.materialInfo().whiteAdvantage,
  );

  constructor() {
    effect(() => {
      const s = this.state();
      const board = parseFenBoard(s.fen);
      const tc = s.time_control_sec ?? 0;
      const fallbackMs = tc > 0 ? tc * 1000 : 0;
      this.snapshotHasClocks = tc > 0 || (s.white_time_ms ?? 0) > 0 || (s.black_time_ms ?? 0) > 0;
      this.snapshotFinished = s.finished;
      this.snapshotTurnColor = parseFenTurn(s.fen);
      const now = Date.now();
      this.snapshotReceivedAtMs = now;
      const serverElapsed =
        s.turn_started_at_unix_ms && s.turn_started_at_unix_ms > 0 && s.move_count > 0
          ? Math.max(0, Math.min(3_600_000, now - s.turn_started_at_unix_ms))
          : 0;
      const rawWhite = s.white_time_ms ?? fallbackMs;
      const rawBlack = s.black_time_ms ?? fallbackMs;
      this.snapshotBaseWhiteMs =
        !s.finished && this.snapshotTurnColor === 'white' ? Math.max(0, rawWhite - serverElapsed) : Math.max(0, rawWhite);
      this.snapshotBaseBlackMs =
        !s.finished && this.snapshotTurnColor === 'black' ? Math.max(0, rawBlack - serverElapsed) : Math.max(0, rawBlack);
      this.liveNowMs.set(now);

      if (s.move_count !== this.lastMoveCount || !this.previousBoard) {
        if (this.previousBoard && s.move_count > 0) {
          this.lastMoveSquares.set(computeChangedSquares(this.previousBoard, board));
        } else if (s.move_count === 0) {
          this.lastMoveSquares.set(new Set<string>());
        }
        this.previousBoard = board.map((row) => [...row]);
        this.lastMoveCount = s.move_count;
      }
      if (!this.isMyTurn()) {
        this.selectedSquare.set(null);
      }
    });

    this.clockTimer = setInterval(() => {
      if (this.snapshotHasClocks && !this.snapshotFinished) {
        this.liveNowMs.set(Date.now());
      }
    }, 100);
  }

  ngOnDestroy(): void {
    if (this.clockTimer !== null) {
      clearInterval(this.clockTimer);
      this.clockTimer = null;
    }
  }

  fileLabel(col: number): string {
    return FILES[col] ?? '';
  }

  squareName(row: number, col: number): string {
    return `${FILES[col]}${8 - row}`;
  }

  isDarkSquare(row: number, col: number): boolean {
    return (row + col) % 2 === 1;
  }

  pieceAt(row: number, col: number): string {
    return this.board()[row]?.[col] ?? '';
  }

  isWhitePiece(piece: string): boolean {
    return piece !== '' && piece === piece.toUpperCase();
  }

  isSelected(row: number, col: number): boolean {
    return this.selectedSquare() === this.squareName(row, col);
  }

  isLastMoveSquare(row: number, col: number): boolean {
    return this.lastMoveSquares().has(this.squareName(row, col));
  }

  isKingInCheck(row: number, col: number): boolean {
    return this.checkedKingSquare() === this.squareName(row, col);
  }

  isLegalTarget(row: number, col: number): boolean {
    return this.legalTargets().has(this.squareName(row, col));
  }

  promotionPieceCode(code: string): string {
    return this.state().your_color === 'black' ? code.toLowerCase() : code.toUpperCase();
  }

  squareAriaLabel(row: number, col: number): string {
    const sq = this.squareName(row, col);
    const piece = this.pieceAt(row, col);
    if (!piece) {
      return sq;
    }
    const color = this.isWhitePiece(piece) ? 'oq' : 'qora';
    return `${sq}, ${color} ${this.pieceNameUz(piece)}`;
  }

  onSquareTap(row: number, col: number): void {
    if (!this.isMyTurn()) {
      return;
    }
    const sq = this.squareName(row, col);
    const current = this.selectedSquare();

    if (current && this.legalTargets().has(sq)) {
      const matching = (this.state().legal_moves ?? []).filter((uci) => uci.startsWith(`${current}${sq}`));
      const hasPromotion = matching.some((uci) => uci.length === 5);
      if (hasPromotion) {
        this.telegram.haptic('light');
        this.pendingPromotion.set({ from: current, to: sq });
      } else {
        this.telegram.haptic('medium');
        this.moveSubmitted.emit({ from: current, to: sq, promotion: '' });
      }
      this.selectedSquare.set(null);
      return;
    }

    const piece = this.pieceAt(row, col);
    const myWhite = this.state().your_color === 'white';
    const isOwn =
      piece !== '' &&
      ((myWhite && this.isWhitePiece(piece)) || (this.state().your_color === 'black' && !this.isWhitePiece(piece)));

    if (isOwn) {
      this.telegram.haptic('light');
      this.selectedSquare.set(sq);
    } else {
      this.selectedSquare.set(null);
    }
  }

  confirmPromotion(from: string, to: string, promotion: string): void {
    this.telegram.haptic('medium');
    this.pendingPromotion.set(null);
    this.moveSubmitted.emit({ from, to, promotion });
  }

  private pieceNameUz(piece: string): string {
    switch (piece.toLowerCase()) {
      case 'k':
        return 'shoh';
      case 'q':
        return 'farzin';
      case 'r':
        return 'rux';
      case 'b':
        return 'fil';
      case 'n':
        return 'ot';
      default:
        return 'piyoda';
    }
  }
}

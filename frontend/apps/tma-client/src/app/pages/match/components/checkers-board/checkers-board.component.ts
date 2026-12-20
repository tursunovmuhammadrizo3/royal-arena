import { Component, computed, effect, inject, input, output, signal } from '@angular/core';
import { CheckersLegalMove, CheckersState } from '@shared';
import { TelegramService } from '../../../../core/telegram.service';

const FILES = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];
const STARTING_PIECES = 12;
const ALL_DIRS: [number, number][] = [
  [-1, -1],
  [-1, 1],
  [1, -1],
  [1, 1],
];

interface CapturedInfo {
  count: number;
  items: number[];
  isWhite: boolean;
}

let crownSeq = 0;

function cloneBoard(board: number[][]): number[][] {
  return board.map((row) => [...row]);
}

function diffBoards(prev: number[][] | null, next: number[][]): Set<string> {
  const changed = new Set<string>();
  if (!prev || prev.length !== 8 || next.length !== 8) {
    return changed;
  }
  for (let r = 0; r < 8; r++) {
    for (let c = 0; c < 8; c++) {
      if ((prev[r]?.[c] ?? 0) !== (next[r]?.[c] ?? 0)) {
        changed.add(`${r},${c}`);
      }
    }
  }
  return changed.size <= 4 ? changed : new Set<string>();
}

@Component({
  selector: 'app-checkers-board',
  standalone: true,
  templateUrl: './checkers-board.component.html',
  styleUrl: './checkers-board.component.scss',
})
export class CheckersBoardComponent {
  private readonly telegram = inject(TelegramService);

  readonly state = input.required<CheckersState>();
  readonly myUserId = input.required<number>();
  readonly isSpectator = input<boolean>(false);
  readonly moveSubmitted = output<{ from: [number, number]; to: [number, number] }>();

  readonly crownGradId = `ck-crown-gold-${++crownSeq}`;
  readonly selected = signal<[number, number] | null>(null);
  readonly lastMoveSquares = signal<Set<string>>(new Set<string>());

  private previousBoard: number[][] | null = null;
  private lastMoveCount = -1;

  readonly isMyTurn = computed(
    () =>
      !this.isSpectator() &&
      this.state().you_are !== 'spectator' &&
      this.state().current_turn === this.myUserId() &&
      !this.state().finished,
  );
  readonly myColor = computed(() => this.state().you_are);
  readonly mySide = computed(() => (this.state().you_are === 'white' ? 1 : this.state().you_are === 'black' ? -1 : 0));

  readonly roleLabel = computed(() => {
    const color = this.state().you_are;
    if (color === 'white') {
      return 'Siz: Oq';
    }
    if (color === 'black') {
      return 'Siz: Qora';
    }
    return 'Tomoshabin';
  });

  readonly rowOrder = computed(() =>
    this.state().you_are === 'black' ? [7, 6, 5, 4, 3, 2, 1, 0] : [0, 1, 2, 3, 4, 5, 6, 7],
  );
  readonly colOrder = computed(() =>
    this.state().you_are === 'black' ? [7, 6, 5, 4, 3, 2, 1, 0] : [0, 1, 2, 3, 4, 5, 6, 7],
  );

  readonly forcedPos = computed<[number, number] | null>(
    () => this.state().must_continue_from ?? this.state().forced_piece ?? null,
  );
  readonly chainActive = computed(() => !!this.forcedPos());

  readonly activeFrom = computed<[number, number] | null>(() => {
    const forced = this.forcedPos();
    if (forced && this.isMyTurn()) {
      return forced;
    }
    return this.selected();
  });

  readonly availableLegalMoves = computed<CheckersLegalMove[]>(() => {
    if (!this.isMyTurn()) {
      return [];
    }
    const serverMoves = this.state().legal_moves;
    if (serverMoves && serverMoves.length > 0) {
      return serverMoves;
    }
    return this.computeLocalLegalMoves();
  });

  readonly mandatorySources = computed<Set<string>>(() => {
    const sources = new Set<string>();
    if (!this.isMyTurn() || !this.state().must_capture) {
      return sources;
    }
    for (const move of this.availableLegalMoves()) {
      if (move.capture) {
        sources.add(`${move.from[0]},${move.from[1]}`);
      }
    }
    return sources;
  });

  readonly activeLegalMoves = computed<CheckersLegalMove[]>(() => {
    const from = this.activeFrom();
    if (!from || !this.isMyTurn()) {
      return [];
    }
    return this.availableLegalMoves().filter(
      (move) => move.from[0] === from[0] && move.from[1] === from[1],
    );
  });

  readonly legalTargets = computed<Map<string, CheckersLegalMove>>(() => {
    const map = new Map<string, CheckersLegalMove>();
    for (const move of this.activeLegalMoves()) {
      map.set(`${move.to[0]},${move.to[1]}`, move);
    }
    return map;
  });

  readonly capturedJumpSquares = computed<Set<string>>(() => {
    const result = new Set<string>();
    const board = this.state().board;
    const side = this.mySide();
    if (side === 0) {
      return result;
    }
    for (const move of this.activeLegalMoves()) {
      if (!move.capture) {
        continue;
      }
      const dr = Math.sign(move.to[0] - move.from[0]);
      const dc = Math.sign(move.to[1] - move.from[1]);
      let r = move.from[0] + dr;
      let c = move.from[1] + dc;
      while (r !== move.to[0] || c !== move.to[1]) {
        const piece = board[r]?.[c] ?? 0;
        if (this.isEnemy(piece, side)) {
          result.add(`${r},${c}`);
          break;
        }
        r += dr;
        c += dc;
      }
    }
    return result;
  });

  readonly pieceCounts = computed(() => {
    let white = 0;
    let black = 0;
    for (const row of this.state().board) {
      for (const cell of row) {
        if (cell > 0) {
          white++;
        } else if (cell < 0) {
          black++;
        }
      }
    }
    return { white, black };
  });

  readonly topCaptured = computed<CapturedInfo>(() => {
    const counts = this.pieceCounts();
    const isBlackPerspective = this.state().you_are === 'black';
    const count = isBlackPerspective
      ? Math.max(0, STARTING_PIECES - counts.white)
      : Math.max(0, STARTING_PIECES - counts.black);
    return {
      count,
      items: Array.from({ length: count }, (_, i) => i),
      isWhite: isBlackPerspective,
    };
  });

  readonly bottomCaptured = computed<CapturedInfo>(() => {
    const counts = this.pieceCounts();
    const isBlackPerspective = this.state().you_are === 'black';
    const count = isBlackPerspective
      ? Math.max(0, STARTING_PIECES - counts.black)
      : Math.max(0, STARTING_PIECES - counts.white);
    return {
      count,
      items: Array.from({ length: count }, (_, i) => i),
      isWhite: !isBlackPerspective,
    };
  });

  readonly topAdvantage = computed(() =>
    Math.max(0, this.topCaptured().count - this.bottomCaptured().count),
  );

  readonly bottomAdvantage = computed(() =>
    Math.max(0, this.bottomCaptured().count - this.topCaptured().count),
  );

  constructor() {
    effect(() => {
      const s = this.state();
      if (s.move_count !== this.lastMoveCount || !this.previousBoard) {
        if (this.previousBoard && s.move_count > 0) {
          this.lastMoveSquares.set(diffBoards(this.previousBoard, s.board));
        } else if (s.move_count === 0) {
          this.lastMoveSquares.set(new Set<string>());
        }
        this.previousBoard = cloneBoard(s.board);
        this.lastMoveCount = s.move_count;
      }
      if (!this.isMyTurn()) {
        this.selected.set(null);
      }
    });
  }

  fileLabel(col: number): string {
    return FILES[col] ?? '';
  }

  isDarkSquare(r: number, c: number): boolean {
    return (r + c) % 2 === 1;
  }

  pieceAt(r: number, c: number): number {
    return this.state().board[r]?.[c] ?? 0;
  }

  isKing(piece: number): boolean {
    return piece === 2 || piece === -2;
  }

  isSelected(r: number, c: number): boolean {
    const active = this.activeFrom();
    return !!active && active[0] === r && active[1] === c;
  }

  isChainSource(r: number, c: number): boolean {
    const forced = this.forcedPos();
    return !!forced && this.isMyTurn() && forced[0] === r && forced[1] === c;
  }

  isMandatorySource(r: number, c: number): boolean {
    return this.mandatorySources().has(`${r},${c}`);
  }

  isLastMoveSquare(r: number, c: number): boolean {
    return this.lastMoveSquares().has(`${r},${c}`);
  }

  isHintSquare(r: number, c: number): boolean {
    return this.legalTargets().has(`${r},${c}`);
  }

  isCaptureDestination(r: number, c: number): boolean {
    return this.legalTargets().get(`${r},${c}`)?.capture ?? false;
  }

  isJumpTargetPathSquare(r: number, c: number): boolean {
    return this.capturedJumpSquares().has(`${r},${c}`);
  }

  squareAriaLabel(r: number, c: number): string {
    const piece = this.pieceAt(r, c);
    const name = `${this.fileLabel(c)}${8 - r}`;
    if (piece === 0) {
      return name;
    }
    const side = piece > 0 ? 'oq' : 'qora';
    const kind = this.isKing(piece) ? 'damka' : 'dona';
    return `${name}, ${side} ${kind}`;
  }

  onSquareTap(r: number, c: number): void {
    if (!this.isMyTurn()) {
      return;
    }

    const forced = this.forcedPos();
    if (forced) {
      if (this.isHintSquare(r, c)) {
        this.telegram.haptic('medium');
        this.moveSubmitted.emit({ from: [forced[0], forced[1]], to: [r, c] });
        this.selected.set(null);
      }
      return;
    }

    const current = this.selected();
    if (current && this.isHintSquare(r, c)) {
      this.telegram.haptic('medium');
      this.moveSubmitted.emit({ from: [current[0], current[1]], to: [r, c] });
      this.selected.set(null);
      return;
    }

    const piece = this.pieceAt(r, c);
    const side = this.mySide();
    if (this.belongsToSide(piece, side)) {
      this.telegram.haptic('light');
      this.selected.set([r, c]);
    } else {
      this.selected.set(null);
    }
  }

  private computeLocalLegalMoves(): CheckersLegalMove[] {
    const side = this.mySide();
    if (side === 0) {
      return [];
    }
    const board = this.state().board;
    const forced = this.forcedPos();
    const captures: CheckersLegalMove[] = [];
    const simples: CheckersLegalMove[] = [];

    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 8; c++) {
        if (forced && (forced[0] !== r || forced[1] !== c)) {
          continue;
        }
        const piece = board[r]?.[c] ?? 0;
        if (!this.belongsToSide(piece, side)) {
          continue;
        }
        const king = this.isKing(piece);
        for (const [dr, dc] of ALL_DIRS) {
          if (!king) {
            const er = r + dr;
            const ec = c + dc;
            const lr = r + 2 * dr;
            const lc = c + 2 * dc;
            if (this.inBounds(lr, lc) && board[lr][lc] === 0 && this.isEnemy(board[er][ec], side)) {
              captures.push({ from: [r, c], to: [lr, lc], capture: true });
            }
          } else {
            let sr = r + dr;
            let sc = c + dc;
            while (this.inBounds(sr, sc) && board[sr][sc] === 0) {
              sr += dr;
              sc += dc;
            }
            if (this.inBounds(sr, sc) && this.isEnemy(board[sr][sc], side)) {
              let lr = sr + dr;
              let lc = sc + dc;
              while (this.inBounds(lr, lc) && board[lr][lc] === 0) {
                captures.push({ from: [r, c], to: [lr, lc], capture: true });
                lr += dr;
                lc += dc;
              }
            }
          }
        }
        if (forced || this.state().must_capture) {
          continue;
        }
        for (const [dr, dc] of ALL_DIRS) {
          if (!king) {
            const forward = side === 1 ? -1 : 1;
            if (dr !== forward) {
              continue;
            }
            const nr = r + dr;
            const nc = c + dc;
            if (this.inBounds(nr, nc) && board[nr][nc] === 0) {
              simples.push({ from: [r, c], to: [nr, nc], capture: false });
            }
          } else {
            let nr = r + dr;
            let nc = c + dc;
            while (this.inBounds(nr, nc) && board[nr][nc] === 0) {
              simples.push({ from: [r, c], to: [nr, nc], capture: false });
              nr += dr;
              nc += dc;
            }
          }
        }
      }
    }

    return captures.length > 0 || this.state().must_capture || !!forced ? captures : simples;
  }

  private belongsToSide(piece: number, side: number): boolean {
    return (side === 1 && piece > 0) || (side === -1 && piece < 0);
  }

  private isEnemy(piece: number, side: number): boolean {
    return piece !== 0 && !this.belongsToSide(piece, side);
  }

  private inBounds(r: number, c: number): boolean {
    return r >= 0 && r < 8 && c >= 0 && c < 8;
  }
}

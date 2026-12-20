import { CheckersLegalMove, CheckersState } from '@shared';

export const CHECKERS_HUMAN_ID = 1;
export const CHECKERS_BOT_ID = 2;

const ALL_DIRS: [number, number][] = [
  [-1, -1],
  [-1, 1],
  [1, -1],
  [1, 1],
];

interface CaptureStep {
  from: [number, number];
  to: [number, number];
  captured: [number, number];
}

function initialBoard(): number[][] {
  const board = Array.from({ length: 8 }, () => new Array<number>(8).fill(0));
  for (let r = 0; r < 3; r++) {
    for (let c = 0; c < 8; c++) {
      if ((r + c) % 2 === 1) {
        board[r][c] = -1;
      }
    }
  }
  for (let r = 5; r < 8; r++) {
    for (let c = 0; c < 8; c++) {
      if ((r + c) % 2 === 1) {
        board[r][c] = 1;
      }
    }
  }
  return board;
}

function inBounds(r: number, c: number): boolean {
  return r >= 0 && r < 8 && c >= 0 && c < 8;
}

function belongsTo(piece: number, side: number): boolean {
  return (side === 1 && piece > 0) || (side === -1 && piece < 0);
}

function isEnemy(piece: number, side: number): boolean {
  return piece !== 0 && !belongsTo(piece, side);
}

function isKing(piece: number): boolean {
  return piece === 2 || piece === -2;
}

function maybePromote(piece: number, row: number): number {
  if (piece === 1 && row === 0) {
    return 2;
  }
  if (piece === -1 && row === 7) {
    return -2;
  }
  return piece;
}

export class PracticeCheckersEngine {
  private board: number[][] = [];
  private currentTurn = CHECKERS_HUMAN_ID;
  private moveCount = 0;
  private inChain = false;
  private forcedPiece: [number, number] | null = null;
  private capturedKeys = new Set<string>();
  private finished = false;
  private winnerId = 0;

  constructor() {
    this.reset();
  }

  reset(): void {
    this.board = initialBoard();
    this.currentTurn = CHECKERS_HUMAN_ID;
    this.moveCount = 0;
    this.inChain = false;
    this.forcedPiece = null;
    this.capturedKeys = new Set<string>();
    this.finished = false;
    this.winnerId = 0;
  }

  getState(): CheckersState {
    const turnSide = this.currentTurn === CHECKERS_HUMAN_ID ? 1 : -1;
    const captures = this.inChain && this.forcedPiece
      ? this.capturesFrom(this.forcedPiece[0], this.forcedPiece[1], turnSide)
      : this.allCaptures(turnSide);
    const mustCapture = !this.finished && captures.length > 0;
    const legalMoves: CheckersLegalMove[] = [];
    if (!this.finished) {
      if (mustCapture) {
        for (const cap of captures) {
          legalMoves.push({ from: cap.from, to: cap.to, capture: true });
        }
      } else {
        for (const simple of this.allSimpleMoves(turnSide)) {
          legalMoves.push(simple);
        }
      }
    }

    return {
      board: this.board.map((row) => [...row]),
      white_player_id: CHECKERS_HUMAN_ID,
      black_player_id: CHECKERS_BOT_ID,
      you_are: 'white',
      current_turn: this.finished ? 0 : this.currentTurn,
      move_count: this.moveCount,
      must_capture: mustCapture,
      forced_piece: this.inChain && this.forcedPiece ? [...this.forcedPiece] as [number, number] : undefined,
      must_continue_from: this.inChain && this.forcedPiece ? [...this.forcedPiece] as [number, number] : undefined,
      legal_moves: legalMoves,
      finished: this.finished,
      winner_id: this.winnerId || undefined,
    };
  }

  applyMove(playerId: number, from: [number, number], to: [number, number]): string | null {
    if (this.finished) {
      return 'O‘yin yakunlangan.';
    }
    if (playerId !== this.currentTurn) {
      return 'Hozir sizning navbatingiz emas.';
    }
    const side = playerId === CHECKERS_HUMAN_ID ? 1 : -1;
    if (this.inChain && this.forcedPiece && (from[0] !== this.forcedPiece[0] || from[1] !== this.forcedPiece[1])) {
      return 'Zanjir urishni shu dona bilan davom ettiring.';
    }
    const piece = this.board[from[0]]?.[from[1]] ?? 0;
    if (!belongsTo(piece, side)) {
      return 'Bu sizning donangiz emas.';
    }

    const captures = this.inChain && this.forcedPiece
      ? this.capturesFrom(this.forcedPiece[0], this.forcedPiece[1], side)
      : this.allCaptures(side);

    if (captures.length > 0) {
      const cap = captures.find(
        (item) =>
          item.from[0] === from[0] &&
          item.from[1] === from[1] &&
          item.to[0] === to[0] &&
          item.to[1] === to[1],
      );
      if (!cap) {
        return 'Majburiy urish mavjud!';
      }
      const moved = maybePromote(this.board[cap.from[0]][cap.from[1]], cap.to[0]);
      this.board[cap.from[0]][cap.from[1]] = 0;
      this.board[cap.to[0]][cap.to[1]] = moved;
      this.capturedKeys.add(`${cap.captured[0]},${cap.captured[1]}`);

      if (this.capturesFrom(cap.to[0], cap.to[1], side).length > 0) {
        this.inChain = true;
        this.forcedPiece = [cap.to[0], cap.to[1]];
        return null;
      }

      for (const key of this.capturedKeys) {
        const [cr, cc] = key.split(',').map(Number);
        this.board[cr][cc] = 0;
      }
      this.capturedKeys.clear();
      this.inChain = false;
      this.forcedPiece = null;
      this.endTurn(playerId, side);
      return null;
    }

    const simple = this.allSimpleMoves(side).find(
      (item) =>
        item.from[0] === from[0] &&
        item.from[1] === from[1] &&
        item.to[0] === to[0] &&
        item.to[1] === to[1],
    );
    if (!simple) {
      return 'Noto‘g‘ri yurish.';
    }
    this.board[from[0]][from[1]] = 0;
    this.board[to[0]][to[1]] = maybePromote(piece, to[0]);
    this.endTurn(playerId, side);
    return null;
  }

  makeBotStep(): boolean {
    if (this.finished || this.currentTurn !== CHECKERS_BOT_ID) {
      return false;
    }
    const captures = this.inChain && this.forcedPiece
      ? this.capturesFrom(this.forcedPiece[0], this.forcedPiece[1], -1)
      : this.allCaptures(-1);

    if (captures.length > 0) {
      const picked = captures[Math.floor(Math.random() * captures.length)];
      this.applyMove(CHECKERS_BOT_ID, picked.from, picked.to);
      return this.inChain && !this.finished;
    }

    const simples = this.allSimpleMoves(-1);
    if (simples.length === 0) {
      this.finished = true;
      this.winnerId = CHECKERS_HUMAN_ID;
      return false;
    }
    const promoting = simples.filter((move) => move.to[0] === 7);
    const pool = promoting.length > 0 ? promoting : simples;
    const picked = pool[Math.floor(Math.random() * pool.length)];
    this.applyMove(CHECKERS_BOT_ID, picked.from, picked.to);
    return false;
  }

  private endTurn(playerId: number, side: number): void {
    this.moveCount++;
    const oppSide = -side;
    const hasOppPiece = this.board.some((row) => row.some((cell) => belongsTo(cell, oppSide)));
    const hasOppMove = this.allCaptures(oppSide).length > 0 || this.allSimpleMoves(oppSide).length > 0;
    if (!hasOppPiece || !hasOppMove) {
      this.finished = true;
      this.winnerId = playerId;
      return;
    }
    this.currentTurn = oppSide === 1 ? CHECKERS_HUMAN_ID : CHECKERS_BOT_ID;
  }

  private allCaptures(side: number): CaptureStep[] {
    const out: CaptureStep[] = [];
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 8; c++) {
        if (belongsTo(this.board[r][c], side)) {
          out.push(...this.capturesFrom(r, c, side));
        }
      }
    }
    return out;
  }

  private capturesFrom(r: number, c: number, side: number): CaptureStep[] {
    const piece = this.board[r][c];
    const king = isKing(piece);
    const out: CaptureStep[] = [];
    for (const [dr, dc] of ALL_DIRS) {
      if (!king) {
        const er = r + dr;
        const ec = c + dc;
        const lr = r + 2 * dr;
        const lc = c + 2 * dc;
        if (
          inBounds(lr, lc) &&
          this.board[lr][lc] === 0 &&
          isEnemy(this.board[er][ec], side) &&
          !this.capturedKeys.has(`${er},${ec}`)
        ) {
          out.push({ from: [r, c], to: [lr, lc], captured: [er, ec] });
        }
      } else {
        let sr = r + dr;
        let sc = c + dc;
        while (inBounds(sr, sc) && this.board[sr][sc] === 0) {
          sr += dr;
          sc += dc;
        }
        if (
          inBounds(sr, sc) &&
          isEnemy(this.board[sr][sc], side) &&
          !this.capturedKeys.has(`${sr},${sc}`)
        ) {
          let lr = sr + dr;
          let lc = sc + dc;
          while (inBounds(lr, lc) && this.board[lr][lc] === 0) {
            out.push({ from: [r, c], to: [lr, lc], captured: [sr, sc] });
            lr += dr;
            lc += dc;
          }
        }
      }
    }
    return out;
  }

  private allSimpleMoves(side: number): CheckersLegalMove[] {
    const out: CheckersLegalMove[] = [];
    const forward = side === 1 ? -1 : 1;
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 8; c++) {
        const piece = this.board[r][c];
        if (!belongsTo(piece, side)) {
          continue;
        }
        const king = isKing(piece);
        for (const [dr, dc] of ALL_DIRS) {
          if (!king) {
            if (dr !== forward) {
              continue;
            }
            const nr = r + dr;
            const nc = c + dc;
            if (inBounds(nr, nc) && this.board[nr][nc] === 0) {
              out.push({ from: [r, c], to: [nr, nc], capture: false });
            }
          } else {
            let nr = r + dr;
            let nc = c + dc;
            while (inBounds(nr, nc) && this.board[nr][nc] === 0) {
              out.push({ from: [r, c], to: [nr, nc], capture: false });
              nr += dr;
              nc += dc;
            }
          }
        }
      }
    }
    return out;
  }
}

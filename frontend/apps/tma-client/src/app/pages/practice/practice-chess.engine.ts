import { ChessState } from '@shared';

export const CHESS_HUMAN_ID = 1;
export const CHESS_BOT_ID = 2;

const FILES = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];
const PROMO_TYPES = ['q', 'r', 'b', 'n'];
const VALUE_MAP: Record<string, number> = { q: 9, r: 5, b: 3, n: 3, p: 1 };

interface ChessMove {
  fr: number;
  fc: number;
  tr: number;
  tc: number;
  promotion?: string;
  uci: string;
  isCapture: boolean;
}

interface CastlingRights {
  K: boolean;
  Q: boolean;
  k: boolean;
  q: boolean;
}

interface Position {
  board: string[][];
  turn: 'w' | 'b';
  castling: CastlingRights;
  enPassant: [number, number] | null;
  halfMove: number;
  fullMove: number;
}

function isWhite(piece: string): boolean {
  return piece !== '' && piece === piece.toUpperCase();
}

function isColor(piece: string, color: 'w' | 'b'): boolean {
  if (!piece) {
    return false;
  }
  return color === 'w' ? isWhite(piece) : !isWhite(piece);
}

function inBounds(r: number, c: number): boolean {
  return r >= 0 && r < 8 && c >= 0 && c < 8;
}

function sqName(r: number, c: number): string {
  return `${FILES[c]}${8 - r}`;
}

function clonePosition(pos: Position): Position {
  return {
    board: pos.board.map((row) => [...row]),
    turn: pos.turn,
    castling: { ...pos.castling },
    enPassant: pos.enPassant ? [pos.enPassant[0], pos.enPassant[1]] : null,
    halfMove: pos.halfMove,
    fullMove: pos.fullMove,
  };
}

function initialPosition(): Position {
  return {
    board: [
      ['r', 'n', 'b', 'q', 'k', 'b', 'n', 'r'],
      ['p', 'p', 'p', 'p', 'p', 'p', 'p', 'p'],
      ['', '', '', '', '', '', '', ''],
      ['', '', '', '', '', '', '', ''],
      ['', '', '', '', '', '', '', ''],
      ['', '', '', '', '', '', '', ''],
      ['P', 'P', 'P', 'P', 'P', 'P', 'P', 'P'],
      ['R', 'N', 'B', 'Q', 'K', 'B', 'N', 'R'],
    ],
    turn: 'w',
    castling: { K: true, Q: true, k: true, q: true },
    enPassant: null,
    halfMove: 0,
    fullMove: 1,
  };
}

function toFen(pos: Position): string {
  const rows: string[] = [];
  for (let r = 0; r < 8; r++) {
    let empty = 0;
    let rowStr = '';
    for (let c = 0; c < 8; c++) {
      const piece = pos.board[r][c];
      if (!piece) {
        empty++;
      } else {
        if (empty > 0) {
          rowStr += String(empty);
          empty = 0;
        }
        rowStr += piece;
      }
    }
    if (empty > 0) {
      rowStr += String(empty);
    }
    rows.push(rowStr);
  }
  const cStr =
    `${pos.castling.K ? 'K' : ''}${pos.castling.Q ? 'Q' : ''}${pos.castling.k ? 'k' : ''}${pos.castling.q ? 'q' : ''}` || '-';
  const epStr = pos.enPassant ? sqName(pos.enPassant[0], pos.enPassant[1]) : '-';
  return `${rows.join('/')} ${pos.turn} ${cStr} ${epStr} ${pos.halfMove} ${pos.fullMove}`;
}

function isSquareAttacked(pos: Position, r: number, c: number, byColor: 'w' | 'b'): boolean {
  const pawnDir = byColor === 'w' ? 1 : -1;
  const pawnChar = byColor === 'w' ? 'P' : 'p';
  for (const dc of [-1, 1]) {
    const pr = r + pawnDir;
    const pc = c + dc;
    if (inBounds(pr, pc) && pos.board[pr][pc] === pawnChar) {
      return true;
    }
  }

  const knightChar = byColor === 'w' ? 'N' : 'n';
  for (const [dr, dc] of [[-2, -1], [-2, 1], [-1, -2], [-1, 2], [1, -2], [1, 2], [2, -1], [2, 1]]) {
    const nr = r + dr;
    const nc = c + dc;
    if (inBounds(nr, nc) && pos.board[nr][nc] === knightChar) {
      return true;
    }
  }

  const kingChar = byColor === 'w' ? 'K' : 'k';
  for (let dr = -1; dr <= 1; dr++) {
    for (let dc = -1; dc <= 1; dc++) {
      if (dr === 0 && dc === 0) {
        continue;
      }
      const kr = r + dr;
      const kc = c + dc;
      if (inBounds(kr, kc) && pos.board[kr][kc] === kingChar) {
        return true;
      }
    }
  }

  const diagAttackers = byColor === 'w' ? ['B', 'Q'] : ['b', 'q'];
  for (const [dr, dc] of [[-1, -1], [-1, 1], [1, -1], [1, 1]]) {
    let nr = r + dr;
    let nc = c + dc;
    while (inBounds(nr, nc)) {
      const p = pos.board[nr][nc];
      if (p) {
        if (diagAttackers.includes(p)) {
          return true;
        }
        break;
      }
      nr += dr;
      nc += dc;
    }
  }

  const orthAttackers = byColor === 'w' ? ['R', 'Q'] : ['r', 'q'];
  for (const [dr, dc] of [[-1, 0], [1, 0], [0, -1], [0, 1]]) {
    let nr = r + dr;
    let nc = c + dc;
    while (inBounds(nr, nc)) {
      const p = pos.board[nr][nc];
      if (p) {
        if (orthAttackers.includes(p)) {
          return true;
        }
        break;
      }
      nr += dr;
      nc += dc;
    }
  }

  return false;
}

function isKingInCheck(pos: Position, color: 'w' | 'b'): boolean {
  const target = color === 'w' ? 'K' : 'k';
  for (let r = 0; r < 8; r++) {
    for (let c = 0; c < 8; c++) {
      if (pos.board[r][c] === target) {
        return isSquareAttacked(pos, r, c, color === 'w' ? 'b' : 'w');
      }
    }
  }
  return false;
}

function applyRawMove(pos: Position, move: ChessMove): Position {
  const next = clonePosition(pos);
  const piece = next.board[move.fr][move.fc];
  const target = next.board[move.tr][move.tc];
  const kind = piece.toLowerCase();

  next.board[move.fr][move.fc] = '';

  if (kind === 'p' && next.enPassant && move.tr === next.enPassant[0] && move.tc === next.enPassant[1] && !target) {
    next.board[move.fr][move.tc] = '';
  }

  if (kind === 'k' && Math.abs(move.tc - move.fc) === 2) {
    if (move.tc === 6) {
      next.board[move.tr][5] = next.board[move.tr][7];
      next.board[move.tr][7] = '';
    } else if (move.tc === 2) {
      next.board[move.tr][3] = next.board[move.tr][0];
      next.board[move.tr][0] = '';
    }
  }

  next.board[move.tr][move.tc] = move.promotion
    ? (pos.turn === 'w' ? move.promotion.toUpperCase() : move.promotion.toLowerCase())
    : piece;

  if (piece === 'K') {
    next.castling.K = false;
    next.castling.Q = false;
  } else if (piece === 'k') {
    next.castling.k = false;
    next.castling.q = false;
  }
  if (move.fr === 7 && move.fc === 0 || move.tr === 7 && move.tc === 0) {
    next.castling.Q = false;
  }
  if (move.fr === 7 && move.fc === 7 || move.tr === 7 && move.tc === 7) {
    next.castling.K = false;
  }
  if (move.fr === 0 && move.fc === 0 || move.tr === 0 && move.tc === 0) {
    next.castling.q = false;
  }
  if (move.fr === 0 && move.fc === 7 || move.tr === 0 && move.tc === 7) {
    next.castling.k = false;
  }

  if (kind === 'p' && Math.abs(move.tr - move.fr) === 2) {
    next.enPassant = [(move.fr + move.tr) / 2, move.fc];
  } else {
    next.enPassant = null;
  }

  next.halfMove = kind === 'p' || target !== '' ? 0 : next.halfMove + 1;
  if (pos.turn === 'b') {
    next.fullMove++;
  }
  next.turn = pos.turn === 'w' ? 'b' : 'w';
  return next;
}

function generatePseudoMoves(pos: Position): ChessMove[] {
  const moves: ChessMove[] = [];
  const color = pos.turn;
  const opp: 'w' | 'b' = color === 'w' ? 'b' : 'w';

  const pushMove = (fr: number, fc: number, tr: number, tc: number, isCapture: boolean, promo = '') => {
    moves.push({
      fr,
      fc,
      tr,
      tc,
      promotion: promo || undefined,
      uci: `${sqName(fr, fc)}${sqName(tr, tc)}${promo}`,
      isCapture,
    });
  };

  for (let r = 0; r < 8; r++) {
    for (let c = 0; c < 8; c++) {
      const piece = pos.board[r][c];
      if (!isColor(piece, color)) {
        continue;
      }
      const kind = piece.toLowerCase();

      if (kind === 'p') {
        const dir = color === 'w' ? -1 : 1;
        const startRow = color === 'w' ? 6 : 1;
        const promoRow = color === 'w' ? 0 : 7;
        const nr = r + dir;
        if (inBounds(nr, c) && !pos.board[nr][c]) {
          if (nr === promoRow) {
            for (const p of PROMO_TYPES) {
              pushMove(r, c, nr, c, false, p);
            }
          } else {
            pushMove(r, c, nr, c, false);
            const nnr = r + dir * 2;
            if (r === startRow && !pos.board[nnr][c]) {
              pushMove(r, c, nnr, c, false);
            }
          }
        }
        for (const dc of [-1, 1]) {
          const nc = c + dc;
          if (!inBounds(nr, nc)) {
            continue;
          }
          const target = pos.board[nr][nc];
          const isEp = !!pos.enPassant && pos.enPassant[0] === nr && pos.enPassant[1] === nc;
          if (isColor(target, opp) || isEp) {
            if (nr === promoRow) {
              for (const p of PROMO_TYPES) {
                pushMove(r, c, nr, nc, true, p);
              }
            } else {
              pushMove(r, c, nr, nc, true);
            }
          }
        }
      } else if (kind === 'n') {
        for (const [dr, dc] of [[-2, -1], [-2, 1], [-1, -2], [-1, 2], [1, -2], [1, 2], [2, -1], [2, 1]]) {
          const nr = r + dr;
          const nc = c + dc;
          if (!inBounds(nr, nc) || isColor(pos.board[nr][nc], color)) {
            continue;
          }
          pushMove(r, c, nr, nc, isColor(pos.board[nr][nc], opp));
        }
      } else if (kind === 'b' || kind === 'r' || kind === 'q') {
        const dirs: [number, number][] = [];
        if (kind === 'b' || kind === 'q') {
          dirs.push([-1, -1], [-1, 1], [1, -1], [1, 1]);
        }
        if (kind === 'r' || kind === 'q') {
          dirs.push([-1, 0], [1, 0], [0, -1], [0, 1]);
        }
        for (const [dr, dc] of dirs) {
          let nr = r + dr;
          let nc = c + dc;
          while (inBounds(nr, nc)) {
            const target = pos.board[nr][nc];
            if (!target) {
              pushMove(r, c, nr, nc, false);
            } else {
              if (isColor(target, opp)) {
                pushMove(r, c, nr, nc, true);
              }
              break;
            }
            nr += dr;
            nc += dc;
          }
        }
      } else if (kind === 'k') {
        for (let dr = -1; dr <= 1; dr++) {
          for (let dc = -1; dc <= 1; dc++) {
            if (dr === 0 && dc === 0) {
              continue;
            }
            const nr = r + dr;
            const nc = c + dc;
            if (!inBounds(nr, nc) || isColor(pos.board[nr][nc], color)) {
              continue;
            }
            pushMove(r, c, nr, nc, isColor(pos.board[nr][nc], opp));
          }
        }
        const homeRow = color === 'w' ? 7 : 0;
        if (r === homeRow && c === 4 && !isSquareAttacked(pos, homeRow, 4, opp)) {
          const canShort = color === 'w' ? pos.castling.K : pos.castling.k;
          const canLong = color === 'w' ? pos.castling.Q : pos.castling.q;
          if (
            canShort &&
            !pos.board[homeRow][5] &&
            !pos.board[homeRow][6] &&
            !isSquareAttacked(pos, homeRow, 5, opp) &&
            !isSquareAttacked(pos, homeRow, 6, opp)
          ) {
            pushMove(homeRow, 4, homeRow, 6, false);
          }
          if (
            canLong &&
            !pos.board[homeRow][1] &&
            !pos.board[homeRow][2] &&
            !pos.board[homeRow][3] &&
            !isSquareAttacked(pos, homeRow, 3, opp) &&
            !isSquareAttacked(pos, homeRow, 2, opp)
          ) {
            pushMove(homeRow, 4, homeRow, 2, false);
          }
        }
      }
    }
  }

  return moves;
}

function generateLegalMoves(pos: Position): ChessMove[] {
  return generatePseudoMoves(pos).filter((move) => {
    const next = applyRawMove(pos, move);
    return !isKingInCheck(next, pos.turn);
  });
}

function isInsufficientMaterial(pos: Position): boolean {
  const pieces: string[] = [];
  for (const row of pos.board) {
    for (const cell of row) {
      if (cell && cell.toLowerCase() !== 'k') {
        pieces.push(cell.toLowerCase());
      }
    }
  }
  if (pieces.length === 0) {
    return true;
  }
  return pieces.length === 1 && (pieces[0] === 'b' || pieces[0] === 'n');
}

export class PracticeChessEngine {
  private pos: Position = initialPosition();
  private moveCount = 0;
  private finished = false;
  private winnerId = 0;
  private isDraw = false;
  private outcome = '';

  constructor() {
    this.reset();
  }

  reset(): void {
    this.pos = initialPosition();
    this.moveCount = 0;
    this.finished = false;
    this.winnerId = 0;
    this.isDraw = false;
    this.outcome = '';
  }

  getState(): ChessState {
    const legal = this.finished ? [] : generateLegalMoves(this.pos);
    return {
      fen: toFen(this.pos),
      your_color: 'white',
      current_turn: this.finished ? 0 : (this.pos.turn === 'w' ? CHESS_HUMAN_ID : CHESS_BOT_ID),
      legal_moves: legal.map((move) => move.uci),
      in_check: isKingInCheck(this.pos, this.pos.turn),
      move_count: this.moveCount,
      finished: this.finished,
      winner_id: this.winnerId || undefined,
      is_draw: this.isDraw || undefined,
      outcome: this.outcome || undefined,
    };
  }

  applyMove(playerId: number, from: string, to: string, promotion = ''): string | null {
    if (this.finished) {
      return 'O‘yin yakunlangan.';
    }
    const expectedTurn = this.pos.turn === 'w' ? CHESS_HUMAN_ID : CHESS_BOT_ID;
    if (playerId !== expectedTurn) {
      return 'Hozir sizning navbatingiz emas.';
    }
    const targetUci = `${from}${to}${promotion}`.toLowerCase();
    const match = generateLegalMoves(this.pos).find((move) => move.uci === targetUci);
    if (!match) {
      return 'Noto‘g‘ri yurish.';
    }
    this.commitMove(match);
    return null;
  }

  makeBotMove(): void {
    if (this.finished || this.pos.turn !== 'b') {
      return;
    }
    const legal = generateLegalMoves(this.pos);
    if (legal.length === 0) {
      this.evaluateEnd();
      return;
    }

    let bestScore = -999;
    const scored: { move: ChessMove; score: number }[] = [];
    for (const move of legal) {
      const targetPiece = this.pos.board[move.tr][move.tc];
      let score = 0;
      if (targetPiece) {
        score += (VALUE_MAP[targetPiece.toLowerCase()] ?? 1) * 10;
      }
      if (move.promotion === 'q') {
        score += 80;
      }
      const next = applyRawMove(this.pos, move);
      if (isKingInCheck(next, 'w')) {
        score += 5;
      }
      if (move.tr >= 2 && move.tr <= 5 && move.tc >= 2 && move.tc <= 5) {
        score += 2;
      }
      score += Math.random() * 3;
      if (score > bestScore) {
        bestScore = score;
      }
      scored.push({ move, score });
    }

    const candidates = scored.filter((item) => item.score >= bestScore - 2.5);
    const chosen = candidates[Math.floor(Math.random() * candidates.length)].move;
    this.commitMove(chosen);
  }

  private commitMove(move: ChessMove): void {
    this.pos = applyRawMove(this.pos, move);
    this.moveCount++;
    this.evaluateEnd();
  }

  private evaluateEnd(): void {
    const legal = generateLegalMoves(this.pos);
    if (legal.length === 0) {
      this.finished = true;
      if (isKingInCheck(this.pos, this.pos.turn)) {
        this.winnerId = this.pos.turn === 'w' ? CHESS_BOT_ID : CHESS_HUMAN_ID;
        this.outcome = 'checkmate';
      } else {
        this.isDraw = true;
        this.outcome = 'stalemate';
      }
      return;
    }
    if (this.pos.halfMove >= 100 || isInsufficientMaterial(this.pos)) {
      this.finished = true;
      this.isDraw = true;
      this.outcome = 'draw';
    }
  }
}

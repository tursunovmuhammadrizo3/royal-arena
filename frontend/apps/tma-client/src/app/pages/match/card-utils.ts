export type CardSuit = 'S' | 'H' | 'D' | 'C';

export interface CardDisplay {
  code: string;
  rank: string;
  suit: string;
  isRed: boolean;
}

const SUIT_LABELS_UZ: Record<string, string> = {
  S: 'Qarg‘a',
  H: 'Toppon',
  D: 'G‘ishtin',
  C: 'Chillik',
};

export function normalizeSuit(suit: string): CardSuit {
  const upper = suit.trim().toUpperCase();
  if (upper === 'H' || upper === 'D' || upper === 'C') {
    return upper;
  }
  return 'S';
}

export function isRedSuit(suit: string): boolean {
  const upper = suit.trim().toUpperCase();
  return upper === 'H' || upper === 'D';
}

export function suitLabelUz(suit: string): string {
  return SUIT_LABELS_UZ[suit.trim().toUpperCase()] ?? suit;
}

export function parseCardDisplay(code: string): CardDisplay {
  const normalized = code.trim().toUpperCase();
  const suit = normalized.slice(-1);
  const rank = normalized.slice(0, -1);
  return {
    code: normalized,
    rank,
    suit,
    isRed: suit === 'H' || suit === 'D',
  };
}

export function buraCardPoints(code: string): number {
  const { rank } = parseCardDisplay(code);
  switch (rank) {
    case 'A':
      return 11;
    case '10':
      return 10;
    case 'K':
      return 4;
    case 'Q':
      return 3;
    case 'J':
      return 2;
    default:
      return 0;
  }
}

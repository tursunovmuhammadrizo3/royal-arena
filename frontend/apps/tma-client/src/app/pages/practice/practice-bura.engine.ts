import { BuraState } from '@shared';

export const PRACTICE_HUMAN_ID = 1;
export const PRACTICE_BOT_ID = 2;

interface BuraCard {
  code: string;
  rank: string;
  suit: string;
  points: number;
  strength: number;
}

const SUITS = ['S', 'H', 'D', 'C'] as const;
const RANKS = ['6', '7', '8', '9', 'J', 'Q', 'K', '10', 'A'] as const;
const MAX_HAND = 3;
const WIN_POINTS = 31;

function rankPoints(rank: string): number {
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

function makeShuffledDeck(): BuraCard[] {
  const deck: BuraCard[] = [];
  for (const suit of SUITS) {
    for (let strength = 0; strength < RANKS.length; strength++) {
      const rank = RANKS[strength];
      deck.push({
        code: `${rank}${suit}`,
        rank,
        suit,
        points: rankPoints(rank),
        strength,
      });
    }
  }
  for (let i = deck.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [deck[i], deck[j]] = [deck[j], deck[i]];
  }
  return deck;
}

function cardBeats(defender: BuraCard, attacker: BuraCard, trumpSuit: string): boolean {
  if (defender.suit === attacker.suit) {
    return defender.strength > attacker.strength;
  }
  return defender.suit === trumpSuit && attacker.suit !== trumpSuit;
}

function canBeatAll(attack: BuraCard[], defense: BuraCard[], trumpSuit: string): boolean {
  if (attack.length !== defense.length) {
    return false;
  }
  const used = new Array<boolean>(defense.length).fill(false);
  const match = (atkIdx: number): boolean => {
    if (atkIdx === attack.length) {
      return true;
    }
    for (let defIdx = 0; defIdx < defense.length; defIdx++) {
      if (used[defIdx]) {
        continue;
      }
      if (cardBeats(defense[defIdx], attack[atkIdx], trumpSuit)) {
        used[defIdx] = true;
        if (match(atkIdx + 1)) {
          return true;
        }
        used[defIdx] = false;
      }
    }
    return false;
  };
  return match(0);
}

function findBeatingSubset(attack: BuraCard[], hand: BuraCard[], trumpSuit: string): BuraCard[] | null {
  if (hand.length < attack.length) {
    return null;
  }
  const sortedHand = [...hand].sort((a, b) => {
    const aTrump = a.suit === trumpSuit ? 1 : 0;
    const bTrump = b.suit === trumpSuit ? 1 : 0;
    if (aTrump !== bTrump) {
      return aTrump - bTrump;
    }
    return a.strength - b.strength;
  });

  const used = new Array<boolean>(sortedHand.length).fill(false);
  const chosen: BuraCard[] = new Array(attack.length);

  const search = (atkIdx: number): boolean => {
    if (atkIdx === attack.length) {
      return true;
    }
    for (let i = 0; i < sortedHand.length; i++) {
      if (used[i]) {
        continue;
      }
      if (cardBeats(sortedHand[i], attack[atkIdx], trumpSuit)) {
        used[i] = true;
        chosen[atkIdx] = sortedHand[i];
        if (search(atkIdx + 1)) {
          return true;
        }
        used[i] = false;
      }
    }
    return false;
  };

  return search(0) ? chosen : null;
}

function isBuraHand(hand: BuraCard[], trumpSuit: string): boolean {
  return hand.length === MAX_HAND && hand.every((card) => card.suit === trumpSuit);
}

function sumPoints(cards: BuraCard[]): number {
  return cards.reduce((acc, card) => acc + card.points, 0);
}

export interface BuraMoveInput {
  action: 'attack' | 'defend' | 'declare_win' | 'declare_bura';
  cards?: string[];
  take?: boolean;
}

export class PracticeBuraEngine {
  private deck: BuraCard[] = [];
  private trumpCard: BuraCard = { code: '6S', rank: '6', suit: 'S', points: 0, strength: 0 };
  private hands: Record<number, BuraCard[]> = { [PRACTICE_HUMAN_ID]: [], [PRACTICE_BOT_ID]: [] };
  private points: Record<number, number> = { [PRACTICE_HUMAN_ID]: 0, [PRACTICE_BOT_ID]: 0 };
  private attackCards: BuraCard[] = [];
  private attacker = PRACTICE_HUMAN_ID;
  private currentTurn = PRACTICE_HUMAN_ID;
  private phase: 'attack' | 'defend' | 'finished' = 'attack';
  private tricksPlayed = 0;
  private finished = false;
  private winnerId = 0;
  private isDraw = false;

  constructor() {
    this.reset();
  }

  reset(): void {
    this.deck = makeShuffledDeck();
    this.hands = { [PRACTICE_HUMAN_ID]: [], [PRACTICE_BOT_ID]: [] };
    this.points = { [PRACTICE_HUMAN_ID]: 0, [PRACTICE_BOT_ID]: 0 };
    this.attackCards = [];
    this.tricksPlayed = 0;
    this.finished = false;
    this.winnerId = 0;
    this.isDraw = false;

    for (let i = 0; i < MAX_HAND; i++) {
      this.drawOne(PRACTICE_HUMAN_ID);
      this.drawOne(PRACTICE_BOT_ID);
    }

    this.trumpCard = this.deck[this.deck.length - 1];
    this.attacker = PRACTICE_HUMAN_ID;
    this.currentTurn = PRACTICE_HUMAN_ID;
    this.phase = 'attack';
  }

  getState(): BuraState {
    const humanHand = this.hands[PRACTICE_HUMAN_ID];
    return {
      phase: this.phase,
      current_turn: this.finished ? 0 : this.currentTurn,
      trump_suit: this.trumpCard.suit,
      trump_card: this.trumpCard.code,
      hand: humanHand.map((card) => card.code),
      opponent_card_count: this.hands[PRACTICE_BOT_ID].length,
      deck_count: this.deck.length,
      attack_cards: this.attackCards.map((card) => card.code),
      own_points: this.points[PRACTICE_HUMAN_ID],
      tricks_played: this.tricksPlayed,
      can_declare_bura:
        !this.finished &&
        this.phase === 'attack' &&
        this.currentTurn === PRACTICE_HUMAN_ID &&
        isBuraHand(humanHand, this.trumpCard.suit),
      finished: this.finished,
      winner_id: this.winnerId || undefined,
      is_draw: this.isDraw || undefined,
    };
  }

  applyMove(playerId: number, move: BuraMoveInput): string | null {
    if (this.finished) {
      return 'O‘yin yakunlangan.';
    }
    if (playerId !== this.currentTurn) {
      return 'Hozir sizning navbatingiz emas.';
    }
    if (move.action === 'declare_win' || move.action === 'declare_bura') {
      return this.applyDeclare(playerId, move.action === 'declare_bura');
    }
    if (move.action === 'attack') {
      return this.applyAttack(playerId, move.cards ?? []);
    }
    if (move.action === 'defend') {
      return this.applyDefend(playerId, move.cards ?? [], !!move.take);
    }
    return 'Noto‘g‘ri amal.';
  }

  makeBotMove(): void {
    if (this.finished || this.currentTurn !== PRACTICE_BOT_ID) {
      return;
    }
    const hand = this.hands[PRACTICE_BOT_ID];
    if (this.phase === 'attack') {
      if (isBuraHand(hand, this.trumpCard.suit) || this.points[PRACTICE_BOT_ID] >= WIN_POINTS) {
        this.applyMove(PRACTICE_BOT_ID, { action: 'declare_win' });
        return;
      }
      const nonTrumps = hand.filter((card) => card.suit !== this.trumpCard.suit);
      const pool = nonTrumps.length > 0 ? nonTrumps : hand;
      const picked = [...pool].sort((a, b) => a.points - b.points || a.strength - b.strength)[0];
      const sameSuit = pool.filter((card) => card.suit === picked.suit && card.points === 0);
      const attackSet = sameSuit.length >= 2 ? sameSuit.slice(0, 2) : [picked];
      this.applyMove(PRACTICE_BOT_ID, {
        action: 'attack',
        cards: attackSet.map((card) => card.code),
      });
      return;
    }

    const beating = findBeatingSubset(this.attackCards, hand, this.trumpCard.suit);
    if (beating) {
      this.applyMove(PRACTICE_BOT_ID, {
        action: 'defend',
        cards: beating.map((card) => card.code),
        take: true,
      });
      return;
    }

    const discard = [...hand]
      .sort((a, b) => {
        const aTrump = a.suit === this.trumpCard.suit ? 1 : 0;
        const bTrump = b.suit === this.trumpCard.suit ? 1 : 0;
        if (aTrump !== bTrump) {
          return aTrump - bTrump;
        }
        return a.points - b.points || a.strength - b.strength;
      })
      .slice(0, this.attackCards.length);

    this.applyMove(PRACTICE_BOT_ID, {
      action: 'defend',
      cards: discard.map((card) => card.code),
      take: false,
    });
  }

  private applyAttack(playerId: number, rawCodes: string[]): string | null {
    if (this.phase !== 'attack') {
      return 'Hozir hujum bosqichi emas.';
    }
    if (rawCodes.length < 1 || rawCodes.length > MAX_HAND) {
      return '1–3 ta karta tanlang.';
    }
    const removed = this.removeCards(this.hands[playerId], rawCodes);
    if (!removed) {
      return 'Tanlangan karta qo‘lda topilmadi.';
    }
    const suit = removed.played[0].suit;
    if (removed.played.some((card) => card.suit !== suit)) {
      return 'Bir nechta hujum kartalari bir xil mastda bo‘lishi kerak.';
    }
    this.hands[playerId] = removed.remaining;
    this.attackCards = removed.played;
    this.attacker = playerId;
    this.currentTurn = this.opponentOf(playerId);
    this.phase = 'defend';
    return null;
  }

  private applyDefend(playerId: number, rawCodes: string[], take: boolean): string | null {
    if (this.phase !== 'defend') {
      return 'Hozir himoya bosqichi emas.';
    }
    if (rawCodes.length !== this.attackCards.length) {
      return `Aniq ${this.attackCards.length} ta karta tanlang.`;
    }
    const removed = this.removeCards(this.hands[playerId], rawCodes);
    if (!removed) {
      return 'Tanlangan karta qo‘lda topilmadi.';
    }
    if (take && !canBeatAll(this.attackCards, removed.played, this.trumpCard.suit)) {
      return 'Bu kartalar hujumdagi barcha kartalarni ura olmaydi.';
    }
    this.hands[playerId] = removed.remaining;
    const trickPoints = sumPoints(this.attackCards) + sumPoints(removed.played);
    const winner = take ? playerId : this.attacker;
    this.points[winner] += trickPoints;
    this.attackCards = [];
    this.tricksPlayed++;

    const loser = this.opponentOf(winner);
    while (this.hands[winner].length < MAX_HAND && this.deck.length > 0) {
      this.drawOne(winner);
      if (this.hands[loser].length < MAX_HAND && this.deck.length > 0) {
        this.drawOne(loser);
      }
    }

    if (this.hands[PRACTICE_HUMAN_ID].length === 0 && this.hands[PRACTICE_BOT_ID].length === 0) {
      const h = this.points[PRACTICE_HUMAN_ID];
      const b = this.points[PRACTICE_BOT_ID];
      this.finished = true;
      this.phase = 'finished';
      if (h > b) {
        this.winnerId = PRACTICE_HUMAN_ID;
      } else if (b > h) {
        this.winnerId = PRACTICE_BOT_ID;
      } else {
        this.isDraw = true;
      }
      return null;
    }

    this.attacker = winner;
    this.currentTurn = winner;
    this.phase = 'attack';
    return null;
  }

  private applyDeclare(playerId: number, requireBura: boolean): string | null {
    if (this.phase !== 'attack') {
      return 'Faqat hujum navbatida e’lon qilish mumkin.';
    }
    const hand = this.hands[playerId];
    if (isBuraHand(hand, this.trumpCard.suit)) {
      this.finishWinner(playerId);
      return null;
    }
    if (requireBura) {
      return 'Qo‘lda 3 ta kozir karta yo‘q.';
    }
    if (this.points[playerId] >= WIN_POINTS) {
      this.finishWinner(playerId);
      return null;
    }
    this.finishWinner(this.opponentOf(playerId));
    return null;
  }

  private finishWinner(winnerId: number): void {
    this.finished = true;
    this.winnerId = winnerId;
    this.isDraw = false;
    this.phase = 'finished';
  }

  private drawOne(playerId: number): void {
    const next = this.deck.shift();
    if (next) {
      this.hands[playerId].push(next);
    }
  }

  private opponentOf(playerId: number): number {
    return playerId === PRACTICE_HUMAN_ID ? PRACTICE_BOT_ID : PRACTICE_HUMAN_ID;
  }

  private removeCards(
    hand: BuraCard[],
    rawCodes: string[],
  ): { played: BuraCard[]; remaining: BuraCard[] } | null {
    const remaining = [...hand];
    const played: BuraCard[] = [];
    for (const raw of rawCodes) {
      const target = raw.trim().toUpperCase();
      const idx = remaining.findIndex((card) => card.code === target);
      if (idx < 0) {
        return null;
      }
      played.push(remaining[idx]);
      remaining.splice(idx, 1);
    }
    return { played, remaining };
  }
}

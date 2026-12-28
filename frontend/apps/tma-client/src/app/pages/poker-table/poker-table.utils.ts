import { PokerSeat, PokerState } from '@shared';
import { formatNanoTon, formatTon, parseNanoTon } from '../../core/money';

export type DisplayUnit = 'TON' | 'BB';
export type PreActionType = 'check_fold' | 'check_only' | 'call_any' | null;
export type RaisePresetKey = 'third' | 'half' | 'three_quarter' | 'pot' | 'all_in';

export interface SeatCoord {
  top: string;
  left: string;
}

export interface SeatPlacement {
  seat: SeatCoord;
  bet: SeatCoord;
}

export interface RotatedSeatSlot {
  relativeIndex: number;
  seatIndex: number;
  seat: PokerSeat | null;
  placement: SeatPlacement;
}

export interface RaisePresetOption {
  key: RaisePresetKey;
  label: string;
  targetNano: bigint;
  disabled: boolean;
}

export interface ActionBadgeInfo {
  label: string;
  tone: 'emerald' | 'gold' | 'ton' | 'danger' | 'muted';
}

export interface HandRankGuideItem {
  name: string;
  example: string;
}

export const SLIDER_STEPS = 1000;
export const QUICK_REACTIONS = ['👏', '🔥', '😎', '😅'] as const;

export const HAND_RANK_GUIDE: HandRankGuideItem[] = [
  { name: 'Royal-flesh', example: 'A-K-Q-J-10 bir mast' },
  { name: 'Strit-flesh', example: 'Ketma-ket 5 karta bir mast' },
  { name: 'Kare', example: '4 ta bir xil karta' },
  { name: 'Full-xaus', example: 'Set + juftlik' },
  { name: 'Flesh', example: '5 ta bir mast karta' },
  { name: 'Strit', example: '5 ta ketma-ket karta' },
  { name: 'Set', example: '3 ta bir xil karta' },
  { name: 'Ikki juft', example: '2 ta alohida juftlik' },
  { name: 'Juftlik', example: '2 ta bir xil karta' },
  { name: 'Yuqori karta', example: 'Eng katta karta' },
];

export const SEAT_PLACEMENTS_5: readonly SeatPlacement[] = [
  { seat: { top: '86%', left: '50%' }, bet: { top: '70%', left: '50%' } },
  { seat: { top: '60%', left: '13%' }, bet: { top: '62%', left: '32%' } },
  { seat: { top: '24%', left: '18%' }, bet: { top: '32%', left: '33%' } },
  { seat: { top: '24%', left: '82%' }, bet: { top: '32%', left: '67%' } },
  { seat: { top: '60%', left: '87%' }, bet: { top: '62%', left: '68%' } },
];

export const SEAT_PLACEMENTS_9: readonly SeatPlacement[] = [
  { seat: { top: '88%', left: '50%' }, bet: { top: '70%', left: '50%' } },
  { seat: { top: '72%', left: '12%' }, bet: { top: '67%', left: '30%' } },
  { seat: { top: '50%', left: '10%' }, bet: { top: '58%', left: '27%' } },
  { seat: { top: '28%', left: '14%' }, bet: { top: '34%', left: '28%' } },
  { seat: { top: '11%', left: '32%' }, bet: { top: '23%', left: '36%' } },
  { seat: { top: '11%', left: '68%' }, bet: { top: '23%', left: '64%' } },
  { seat: { top: '28%', left: '86%' }, bet: { top: '34%', left: '72%' } },
  { seat: { top: '50%', left: '90%' }, bet: { top: '58%', left: '73%' } },
  { seat: { top: '72%', left: '88%' }, bet: { top: '67%', left: '70%' } },
];

export function getSeatPlacements(maxSeats: number): readonly SeatPlacement[] {
  return maxSeats === 9 ? SEAT_PLACEMENTS_9 : SEAT_PLACEMENTS_5;
}

export function rotateSeats(
  seats: readonly PokerSeat[] | undefined,
  maxSeats: number,
  heroSeatIndex: number,
): RotatedSeatSlot[] {
  const count = maxSeats === 9 ? 9 : 5;
  const placements = getSeatPlacements(count);
  const anchor = heroSeatIndex >= 0 && heroSeatIndex < count ? heroSeatIndex : 0;
  const byIndex = new Map<number, PokerSeat>();
  for (const seat of seats ?? []) {
    byIndex.set(seat.seat_index, seat);
  }
  const result: RotatedSeatSlot[] = [];
  for (let rel = 0; rel < count; rel++) {
    const seatIndex = (anchor + rel) % count;
    result.push({
      relativeIndex: rel,
      seatIndex,
      seat: byIndex.get(seatIndex) ?? null,
      placement: placements[rel],
    });
  }
  return result;
}

export function parseTonOrZero(raw: string | undefined | null): bigint {
  if (!raw) {
    return 0n;
  }
  return parseNanoTon(raw) ?? 0n;
}

export function clampNano(value: bigint, minValue: bigint, maxValue: bigint): bigint {
  if (maxValue <= minValue) {
    return minValue;
  }
  if (value < minValue) {
    return minValue;
  }
  if (value > maxValue) {
    return maxValue;
  }
  return value;
}

export function formatBigBlindNano(amountNano: bigint, bbNano: bigint): string {
  if (bbNano <= 0n) {
    return formatNanoTon(amountNano);
  }
  const negative = amountNano < 0n;
  const abs = negative ? -amountNano : amountNano;
  const scaledTenths = (abs * 10n + bbNano / 2n) / bbNano;
  const whole = scaledTenths / 10n;
  const tenths = scaledTenths % 10n;
  const prefix = negative ? '-' : '';
  return tenths === 0n ? `${prefix}${whole}` : `${prefix}${whole}.${tenths}`;
}

export function formatPokerAmount(
  raw: string | undefined | null,
  unit: DisplayUnit,
  bigBlindRaw: string | undefined | null,
): string {
  if (unit === 'BB') {
    const bbNano = parseTonOrZero(bigBlindRaw);
    if (bbNano > 0n) {
      return `${formatBigBlindNano(parseTonOrZero(raw), bbNano)} BB`;
    }
  }
  return `${formatTon(raw)} TON`;
}

export function formatPokerCompact(
  raw: string | undefined | null,
  unit: DisplayUnit,
  bigBlindRaw: string | undefined | null,
): string {
  if (unit === 'BB') {
    const bbNano = parseTonOrZero(bigBlindRaw);
    if (bbNano > 0n) {
      return `${formatBigBlindNano(parseTonOrZero(raw), bbNano)} BB`;
    }
  }
  return formatTon(raw);
}

export function formatNanoByUnit(amountNano: bigint, unit: DisplayUnit, bbNano: bigint): string {
  if (unit === 'BB' && bbNano > 0n) {
    return `${formatBigBlindNano(amountNano, bbNano)} BB`;
  }
  return `${formatNanoTon(amountNano)} TON`;
}

export function nanoToSlider(valueNano: bigint, minNano: bigint, maxNano: bigint): number {
  const span = maxNano - minNano;
  if (span <= 0n) {
    return 0;
  }
  const clamped = clampNano(valueNano, minNano, maxNano);
  const rawStep = ((clamped - minNano) * BigInt(SLIDER_STEPS)) / span;
  return Number(rawStep);
}

export function sliderToNano(
  step: number,
  minNano: bigint,
  maxNano: bigint,
  tickNano: bigint,
): bigint {
  if (maxNano <= minNano) {
    return minNano;
  }
  const boundedStep = Math.max(0, Math.min(SLIDER_STEPS, Math.round(step)));
  if (boundedStep === 0) {
    return minNano;
  }
  if (boundedStep === SLIDER_STEPS) {
    return maxNano;
  }
  const span = maxNano - minNano;
  const rawValue = minNano + (span * BigInt(boundedStep)) / BigInt(SLIDER_STEPS);
  const effectiveTick = tickNano > 0n ? tickNano : 10_000_000n;
  const snapped = (rawValue / effectiveTick) * effectiveTick;
  return clampNano(snapped, minNano, maxNano);
}

export function resolveRaiseTick(smallBlindNano: bigint, minNano: bigint, maxNano: bigint): bigint {
  const span = maxNano - minNano;
  if (smallBlindNano > 0n && span >= smallBlindNano * 4n) {
    return smallBlindNano;
  }
  if (span >= 10_000_000n) {
    return 10_000_000n;
  }
  if (span >= 1_000_000n) {
    return 1_000_000n;
  }
  return 1n;
}

export function computeRaisePresets(state: PokerState): RaisePresetOption[] {
  const potNano = parseTonOrZero(state.pot_total);
  const toCallNano = parseTonOrZero(state.to_call);
  const currentBetNano = parseTonOrZero(state.current_bet);
  const minNano = parseTonOrZero(state.min_raise_total);
  const maxNano = parseTonOrZero(state.max_raise_total);
  const effectivePot = potNano + toCallNano;

  const ratios: Array<{ key: RaisePresetKey; label: string; num: bigint; den: bigint }> = [
    { key: 'third', label: '1/3', num: 1n, den: 3n },
    { key: 'half', label: '1/2', num: 1n, den: 2n },
    { key: 'three_quarter', label: '3/4', num: 3n, den: 4n },
    { key: 'pot', label: 'Bank', num: 1n, den: 1n },
  ];

  const options: RaisePresetOption[] = ratios.map((ratio) => {
    const rawTarget = currentBetNano + (effectivePot * ratio.num) / ratio.den;
    const disabled = !state.can_raise || rawTarget < minNano || rawTarget > maxNano;
    return {
      key: ratio.key,
      label: ratio.label,
      targetNano: clampNano(rawTarget, minNano, maxNano),
      disabled,
    };
  });

  options.push({
    key: 'all_in',
    label: 'All-In',
    targetNano: maxNano,
    disabled: !state.can_raise || maxNano <= 0n,
  });

  return options;
}

export function formatActionBadge(seat: PokerSeat): ActionBadgeInfo | null {
  if (seat.pending_stand) {
    return { label: 'PAUZA', tone: 'muted' };
  }
  if (seat.is_sitting_out) {
    return { label: 'PAUZA', tone: 'muted' };
  }
  const code = (seat.last_action ?? '').trim().toLowerCase();
  switch (code) {
    case 'fold':
      return { label: 'FOLD', tone: 'danger' };
    case 'check':
      return { label: 'CHECK', tone: 'ton' };
    case 'call':
      return { label: 'CALL', tone: 'emerald' };
    case 'raise':
      return { label: 'RAISE', tone: 'gold' };
    case 'all_in':
      return { label: 'ALL-IN', tone: 'danger' };
    case 'sit_out':
      return { label: 'PAUZA', tone: 'muted' };
    case 'sb':
      return { label: 'SB', tone: 'muted' };
    case 'bb':
      return { label: 'BB', tone: 'muted' };
    default:
      return null;
  }
}

export function formatStreetUz(street: string | undefined | null): string {
  switch ((street ?? '').trim().toLowerCase()) {
    case 'preflop':
      return 'Preflop';
    case 'flop':
      return 'Flop';
    case 'turn':
      return 'Turn';
    case 'river':
      return 'River';
    case 'showdown':
      return 'Showdown';
    default:
      return 'Kutilmoqda';
  }
}

export function formatPlayerName(seat: PokerSeat, maxLength = 10): string {
  const base = (seat.username?.replace(/^@+/, '') || seat.display_name || `ID ${seat.user_id ?? ''}`).trim();
  if (!base) {
    return 'O‘yinchi';
  }
  return base.length > maxLength ? `${base.slice(0, maxLength - 1)}…` : base;
}

export function collectWinningCardSet(state: PokerState | null): Set<string> {
  const set = new Set<string>();
  if (!state || state.street !== 'showdown' || !state.last_showdown) {
    return set;
  }
  const sd = state.last_showdown;
  if (sd.hand_number !== state.hand_number || !sd.winning_cards) {
    return set;
  }
  for (const winnerId of sd.winner_ids ?? []) {
    const cards = sd.winning_cards[String(winnerId)];
    if (!cards) {
      continue;
    }
    for (const code of cards) {
      set.add(code.trim().toUpperCase());
    }
  }
  return set;
}

export function collectSeatWinningCards(state: PokerState | null, userId: number | undefined): Set<string> {
  const set = new Set<string>();
  if (!userId || !state || state.street !== 'showdown' || !state.last_showdown) {
    return set;
  }
  const sd = state.last_showdown;
  if (sd.hand_number !== state.hand_number || !sd.winning_cards) {
    return set;
  }
  if (!(sd.winner_ids ?? []).includes(userId)) {
    return set;
  }
  for (const code of sd.winning_cards[String(userId)] ?? []) {
    set.add(code.trim().toUpperCase());
  }
  return set;
}

export function resolvePokerErrorUz(raw: string | undefined | null, fallback: string): string {
  const normalized = (raw ?? '').trim().toLowerCase();
  if (!normalized) {
    return fallback;
  }
  if (normalized.includes('not your turn')) {
    return 'Hozir sizning navbatingiz emas.';
  }
  if (normalized.includes('cannot check')) {
    return 'Stavkaga qarshi Check qilib bo‘lmaydi.';
  }
  if (normalized.includes('nothing to call')) {
    return 'Call qilish uchun stavka yo‘q.';
  }
  if (normalized.includes('invalid raise')) {
    return 'Raise miqdori noto‘g‘ri.';
  }
  if (normalized.includes('cannot re-raise')) {
    return 'Qisqa All-In dan keyin qayta Raise qilib bo‘lmaydi.';
  }
  if (normalized.includes('time bank is not available')) {
    return 'Time Bank hozircha mavjud emas.';
  }
  if (normalized.includes('seat is already occupied')) {
    return 'Bu o‘rin band qilingan.';
  }
  if (normalized.includes('already seated')) {
    return 'Siz allaqachon bu stolda o‘tiribsiz.';
  }
  if (normalized.includes('not seated')) {
    return 'Siz bu stolda o‘tirmagansiz.';
  }
  if (normalized.includes('buy-in amount is outside')) {
    return 'Kirish summasi stol chegarasidan tashqarida.';
  }
  if (normalized.includes('minimal stavka 0.1')) {
    return 'Minimal stavka 0.1 TON.';
  }
  if (normalized.includes('rebuy amount')) {
    return 'Qo‘shimcha chip summasi noto‘g‘ri yoki limitdan oshib ketdi.';
  }
  if (normalized.includes('insufficient balance')) {
    return 'Hamyon balansi yetarli emas.';
  }
  if (normalized.includes('settling previous hand')) {
    return 'Oldingi qo‘l hisoblanmoqda, biroz kuting.';
  }
  if (normalized.includes('table is inactive')) {
    return 'Bu stol hozircha faol emas.';
  }
  if (normalized.includes('game is already finished')) {
    return 'Qo‘l yakunlangan, keyingi qo‘lni kuting.';
  }
  if (normalized.includes('table not found')) {
    return 'Poker stoli topilmadi.';
  }
  return raw?.trim() || fallback;
}

export function buildEmptyPokerSeats(maxSeats: number): PokerSeat[] {
  const count = maxSeats === 9 ? 9 : 5;
  const seats: PokerSeat[] = [];
  for (let i = 0; i < count; i++) {
    seats.push({
      seat_index: i,
      occupied: false,
      in_hand: false,
      folded: false,
      all_in: false,
      is_sitting_out: false,
      has_cards: false,
      is_dealer: false,
      is_small_blind: false,
      is_big_blind: false,
      is_turn: false,
    });
  }
  return seats;
}

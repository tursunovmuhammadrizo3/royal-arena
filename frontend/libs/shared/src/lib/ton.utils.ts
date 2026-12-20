const NANO_DECIMALS = 9;
const NANO_FACTOR = 1_000_000_000n;
const UNSIGNED_DECIMAL_PATTERN = /^\d+(?:\.\d+)?$/;

export function parseNanoTon(raw: string | undefined | null): bigint | null {
  if (!raw) {
    return null;
  }
  const trimmed = raw.trim();
  if (!UNSIGNED_DECIMAL_PATTERN.test(trimmed)) {
    return null;
  }
  const [whole, frac = ''] = trimmed.split('.');
  const paddedFrac = frac.slice(0, NANO_DECIMALS).padEnd(NANO_DECIMALS, '0');
  return BigInt(whole) * NANO_FACTOR + BigInt(paddedFrac);
}

export function parseSignedNanoTon(raw: string | undefined | null): bigint | null {
  if (!raw) {
    return null;
  }
  const trimmed = raw.trim();
  const isNegative = trimmed.startsWith('-');
  const unsigned = isNegative || trimmed.startsWith('+') ? trimmed.slice(1) : trimmed;
  const nano = parseNanoTon(unsigned);
  if (nano === null) {
    return null;
  }
  return isNegative ? -nano : nano;
}

export function isPositiveTon(raw: string | undefined | null): boolean {
  const nano = parseNanoTon(raw);
  return nano !== null && nano > 0n;
}

export function formatNanoTonExact(nano: bigint): string {
  const isNegative = nano < 0n;
  const abs = isNegative ? -nano : nano;
  const whole = abs / NANO_FACTOR;
  const frac = (abs % NANO_FACTOR).toString().padStart(NANO_DECIMALS, '0').replace(/0+$/, '');
  const displayFrac = frac.length >= 2 ? frac : frac.padEnd(2, '0');
  return `${isNegative ? '-' : ''}${whole}.${displayFrac}`;
}

export function formatNanoTon(nano: bigint, maxDecimals = 2, groupThousands = false): string {
  const safeDecimals = Math.max(0, Math.min(NANO_DECIMALS, Math.trunc(maxDecimals)));
  const isNegative = nano < 0n;
  const abs = isNegative ? -nano : nano;
  const scaleDiff = NANO_DECIMALS - safeDecimals;
  const divisor = 10n ** BigInt(scaleDiff);
  const roundedUnits = scaleDiff > 0 ? (abs + divisor / 2n) / divisor : abs;
  const unitFactor = 10n ** BigInt(safeDecimals);
  const whole = roundedUnits / unitFactor;
  const wholeText = groupThousands
    ? whole.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ' ')
    : whole.toString();
  const sign = isNegative && roundedUnits > 0n ? '-' : '';
  if (safeDecimals === 0) {
    return `${sign}${wholeText}`;
  }
  const frac = (roundedUnits % unitFactor).toString().padStart(safeDecimals, '0');
  return `${sign}${wholeText}.${frac}`;
}

export function formatTon(
  raw: string | number | undefined | null,
  maxDecimals = 2,
  groupThousands = false,
): string {
  if (raw === undefined || raw === null) {
    return formatNanoTon(0n, maxDecimals, groupThousands);
  }
  const text = typeof raw === 'number' ? (Number.isFinite(raw) ? raw.toFixed(NANO_DECIMALS) : '0') : raw;
  const nano = parseSignedNanoTon(text);
  if (nano === null) {
    return formatNanoTon(0n, maxDecimals, groupThousands);
  }
  return formatNanoTon(nano, maxDecimals, groupThousands);
}

export function formatSignedTon(
  raw: string | number | undefined | null,
  maxDecimals = 2,
  groupThousands = false,
): string {
  if (raw === undefined || raw === null) {
    return formatNanoTon(0n, maxDecimals, groupThousands);
  }
  const text = typeof raw === 'number' ? (Number.isFinite(raw) ? raw.toFixed(NANO_DECIMALS) : '0') : raw;
  const nano = parseSignedNanoTon(text);
  if (nano === null) {
    return formatNanoTon(0n, maxDecimals, groupThousands);
  }
  const formatted = formatNanoTon(nano, maxDecimals, groupThousands);
  if (nano > 0n && formatted !== formatNanoTon(0n, maxDecimals, groupThousands)) {
    return `+${formatted}`;
  }
  return formatted;
}

export function trimTonForInput(raw: string | undefined | null): string {
  if (!raw) {
    return '';
  }
  const trimmed = raw.trim();
  if (!trimmed.includes('.')) {
    return trimmed;
  }
  const [whole, frac] = trimmed.split('.');
  const cleanFrac = frac.replace(/0+$/, '');
  return cleanFrac ? `${whole}.${cleanFrac}` : whole;
}

export function addTon(a: string | undefined | null, b: string | undefined | null): string {
  const left = parseSignedNanoTon(a) ?? 0n;
  const right = parseSignedNanoTon(b) ?? 0n;
  return formatNanoTonExact(left + right);
}

export function compareTon(a: string, b: string): number {
  const left = parseSignedNanoTon(a) ?? 0n;
  const right = parseSignedNanoTon(b) ?? 0n;
  if (left > right) {
    return 1;
  }
  if (left < right) {
    return -1;
  }
  return 0;
}

export function tonToNanoString(raw: string): string | null {
  const nano = parseNanoTon(raw);
  if (nano === null || nano <= 0n) {
    return null;
  }
  return nano.toString();
}

export interface DuelPayoutPreview {
  stake: string;
  pot: string;
  commission: string;
  netPayout: string;
}

export function calcDuelPayout(stakeRaw: string, commissionBps = 600n): DuelPayoutPreview | null {
  const stakeNano = parseNanoTon(stakeRaw);
  if (stakeNano === null || stakeNano <= 0n) {
    return null;
  }
  const potNano = stakeNano * 2n;
  const commissionNano = (potNano * commissionBps) / 10_000n;
  const netNano = potNano - commissionNano;
  return {
    stake: formatNanoTon(stakeNano, 2),
    pot: formatNanoTon(potNano, 2),
    commission: formatNanoTon(commissionNano, 2),
    netPayout: formatNanoTon(netNano, 2),
  };
}

export interface TournamentPrizePreview {
  grossPool: string;
  commission: string;
  netPool: string;
  firstPrize: string;
  secondPrize: string;
  commissionPercent: string;
}

export function calcTournamentPrizes(
  poolRaw: string | undefined | null,
  commissionBps: bigint,
  playerCount: number,
): TournamentPrizePreview {
  const grossNano = parseNanoTon(poolRaw ?? '0') ?? 0n;
  const commissionNano = grossNano > 0n ? (grossNano * commissionBps + 5_000n) / 10_000n : 0n;
  const netNano = grossNano > commissionNano ? grossNano - commissionNano : 0n;
  const isHeadsUp = playerCount <= 2;
  const firstNano = isHeadsUp ? netNano : (netNano * 70n + 50n) / 100n;
  const secondNano = isHeadsUp ? 0n : netNano - firstNano;
  const pctWhole = commissionBps / 100n;
  const pctFrac = commissionBps % 100n;
  const commissionPercent =
    pctFrac === 0n ? `${pctWhole}` : `${pctWhole}.${pctFrac.toString().padStart(2, '0').replace(/0+$/, '')}`;
  return {
    grossPool: formatNanoTon(grossNano, 2),
    commission: formatNanoTon(commissionNano, 2),
    netPool: formatNanoTon(netNano, 2),
    firstPrize: formatNanoTon(firstNano, 2),
    secondPrize: formatNanoTon(secondNano, 2),
    commissionPercent,
  };
}

export function calcEstimatedCashback(
  currentWeekNetRaw: string | undefined | null,
  cashbackPctRaw: string | undefined | null,
): string {
  const netNano = parseSignedNanoTon(currentWeekNetRaw);
  if (netNano === null || netNano >= 0n) {
    return '0.00';
  }
  const pctNano = parseNanoTon(cashbackPctRaw ?? '0');
  if (pctNano === null || pctNano <= 0n) {
    return '0.00';
  }
  const lossNano = -netNano;
  const denominator = 100n * NANO_FACTOR;
  const cashbackNano = (lossNano * pctNano + denominator / 2n) / denominator;
  return formatNanoTon(cashbackNano, 2);
}

export function wagerProgressPercent(balance: string, wagerRemaining: string): number {
  const rem = parseNanoTon(wagerRemaining) ?? 0n;
  if (rem === 0n) {
    return 100;
  }
  const bal = parseNanoTon(balance) ?? 0n;
  const total = bal + rem;
  if (total === 0n) {
    return 0;
  }
  const completed = (bal * 100n) / total;
  return Number(completed);
}

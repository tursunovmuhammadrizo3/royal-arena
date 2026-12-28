import { HttpErrorResponse } from '@angular/common/http';
import { formatTon as sharedFormatTon } from '@shared';

const MONEY_SCALE = 9;
const TEN_POW_NINE = 1000000000n;
const DECIMAL_RE = /^-?\d+(?:\.\d+)?$/;

const ERROR_MAP: Record<string, string> = {
  'invalid credentials': 'Email yoki parol noto‘g‘ri.',
  'account is blocked': 'Bu akkaunt bloklangan.',
  'forbidden': 'Bu amal uchun ruxsat yetarli emas.',
  'unauthorized': 'Avtorizatsiya muddati tugagan. Qayta kiring.',
  'authentication not configured': 'Autentifikatsiya tizimi sozlanmagan.',
  'internal server error': 'Serverda ichki xatolik yuz berdi.',
  'invalid request body': 'So‘rov ma’lumotlari noto‘g‘ri.',
  'invalid setting key or value': 'Sozlama qiymati noto‘g‘ri formatda.',
  'invalid game configuration': 'O‘yin konfiguratsiyasi noto‘g‘ri (max >= min bo‘lishi kerak).',
  'minimal stavka 0.1 ton': 'Minimal stavka 0.1 TON.',
  "tasdiqlash matni reset_club bo'lishi kerak": 'Tasdiqlash matni RESET_CLUB bo‘lishi kerak.',
  'invalid user_type filter': 'Foydalanuvchi turi filtri noto‘g‘ri.',
  'game not found': 'O‘yin topilmadi.',
  'game is inactive or not found': 'Tanlangan o‘yin faol emas yoki topilmadi.',
  'invalid tournament parameters': 'Turnir parametrlari noto‘g‘ri (boshlanish vaqti kelajakda bo‘lishi kerak).',
  'tournament not found': 'Turnir topilmadi.',
  'tournament cannot be canceled': 'Bu turnirni bekor qilib bo‘lmaydi.',
  'invalid poker table parameters': 'Poker stoli parametrlari noto‘g‘ri.',
  'poker table not found': 'Poker stoli topilmadi.',
  'poker table name already exists': 'Bu nomdagi poker stoli allaqachon mavjud.',
  'cannot reduce max_seats while players occupy higher seats':
    'Yuqori o‘rindiqlarda o‘yinchilar o‘tirgan paytda o‘rindiqlar sonini kamaytirib bo‘lmaydi.',
  'user not found': 'Foydalanuvchi topilmadi.',
  'cannot block your own admin account': 'O‘zingizning admin akkauntingizni bloklay olmaysiz.',
  'invalid withdrawal status filter': 'Pul yechish holat filtri noto‘g‘ri.',
  'invalid withdrawal rejection reason': 'Rad etish sababi 3 dan 500 gacha belgidan iborat bo‘lishi kerak.',
  'invalid transaction hash': 'Tranzaksiya hash formati noto‘g‘ri.',
  'duplicate transaction hash': 'Bu tranzaksiya hash avval ishlatilgan.',
  'transfer not found': 'So‘rov topilmadi.',
  'transfer is not pending': 'Bu so‘rov allaqachon yakunlangan yoki bekor qilingan.',
  'insufficient locked balance': 'Band qilingan balans yetarli emas.',
};

export function formatTon(raw: string | undefined | null): string {
  return sharedFormatTon(raw, 2, true);
}

export function formatEditableDecimal(raw: string | undefined | null): string {
  if (!raw) {
    return '';
  }
  const trimmed = raw.trim();
  if (!trimmed.includes('.')) {
    return trimmed;
  }
  const [whole, frac = ''] = trimmed.split('.');
  const stripped = frac.replace(/0+$/, '');
  if (!stripped) {
    return `${whole}.00`;
  }
  return `${whole}.${stripped.length === 1 ? stripped + '0' : stripped}`;
}

export function formatInteger(value: number | undefined | null): string {
  const num = Number.isFinite(value) ? Math.trunc(value as number) : 0;
  return String(num).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');
}

export function formatShortAddress(value: string | undefined | null, head = 8, tail = 6): string {
  if (!value) {
    return '—';
  }
  const trimmed = value.trim();
  if (trimmed.length <= head + tail + 3) {
    return trimmed;
  }
  return `${trimmed.slice(0, head)}…${trimmed.slice(-tail)}`;
}

export function parseScaledDecimal(raw: string | undefined | null): bigint | null {
  if (!raw) {
    return null;
  }
  const trimmed = raw.trim();
  if (!DECIMAL_RE.test(trimmed)) {
    return null;
  }
  const negative = trimmed.startsWith('-');
  const unsigned = negative ? trimmed.slice(1) : trimmed;
  const [whole = '0', frac = ''] = unsigned.split('.');
  if (frac.length > MONEY_SCALE) {
    return null;
  }
  const paddedFrac = frac.padEnd(MONEY_SCALE, '0');
  const scaled = BigInt(whole) * TEN_POW_NINE + BigInt(paddedFrac);
  return negative ? -scaled : scaled;
}

export function isValidDecimalInput(
  raw: string,
  options: { positive?: boolean; maxScale?: number; maxInteger?: bigint } = {},
): boolean {
  const trimmed = raw.trim();
  if (!DECIMAL_RE.test(trimmed) || trimmed.startsWith('-')) {
    return false;
  }
  const maxScale = options.maxScale ?? MONEY_SCALE;
  const [whole = '0', frac = ''] = trimmed.split('.');
  if (frac.length > maxScale) {
    return false;
  }
  const scaled = BigInt(whole) * TEN_POW_NINE + BigInt(frac.padEnd(MONEY_SCALE, '0'));
  if (options.positive && scaled <= 0n) {
    return false;
  }
  if (options.maxInteger !== undefined && scaled > options.maxInteger * TEN_POW_NINE) {
    return false;
  }
  return true;
}

export function compareDecimals(a: string, b: string): number | null {
  const parsedA = parseScaledDecimal(a);
  const parsedB = parseScaledDecimal(b);
  if (parsedA === null || parsedB === null) {
    return null;
  }
  if (parsedA < parsedB) {
    return -1;
  }
  if (parsedA > parsedB) {
    return 1;
  }
  return 0;
}

export function calcRatioPercent(value: string | undefined | null, max: string | undefined | null): number {
  const scaledValue = parseScaledDecimal(value);
  const scaledMax = parseScaledDecimal(max);
  if (scaledValue === null || scaledMax === null || scaledMax <= 0n || scaledValue <= 0n) {
    return 0;
  }
  const pct = Number((scaledValue * 100n) / scaledMax);
  return Math.min(100, Math.max(0, pct));
}

export function isGreaterThanZero(raw: string | undefined | null): boolean {
  const parsed = parseScaledDecimal(raw);
  return parsed !== null && parsed > 0n;
}

export async function copyText(value: string): Promise<boolean> {
  const text = value.trim();
  if (!text) {
    return false;
  }
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      return fallbackCopy(text);
    }
  }
  return fallbackCopy(text);
}

function fallbackCopy(text: string): boolean {
  if (typeof document === 'undefined') {
    return false;
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.focus();
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

export function extractErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof HttpErrorResponse) {
    const body = err.error as { error?: string } | null;
    if (body && typeof body.error === 'string' && body.error.trim()) {
      const normalized = body.error.trim().toLowerCase();
      return ERROR_MAP[normalized] ?? body.error.trim();
    }
    if (err.status === 0) {
      return 'Server bilan aloqa o‘rnatib bo‘lmadi.';
    }
  }
  if (err instanceof Error && err.message.trim()) {
    return err.message.trim();
  }
  return fallback;
}

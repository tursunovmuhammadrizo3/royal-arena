export function formatCountdown(targetIso: string | undefined | null, nowMs: number): string {
  if (!targetIso) {
    return '—';
  }
  const targetMs = Date.parse(targetIso);
  if (Number.isNaN(targetMs)) {
    return '—';
  }
  const diffSec = Math.floor((targetMs - nowMs) / 1000);
  if (diffSec <= 0) {
    return '00:00:00';
  }
  const days = Math.floor(diffSec / 86400);
  const hours = Math.floor((diffSec % 86400) / 3600);
  const minutes = Math.floor((diffSec % 3600) / 60);
  const seconds = diffSec % 60;
  const hh = String(hours).padStart(2, '0');
  const mm = String(minutes).padStart(2, '0');
  const ss = String(seconds).padStart(2, '0');
  if (days > 0) {
    return `${days}k ${hh}s ${mm}d`;
  }
  return `${hh}:${mm}:${ss}`;
}

export function isPastTimestamp(targetIso: string | undefined | null, nowMs: number): boolean {
  if (!targetIso) {
    return true;
  }
  const targetMs = Date.parse(targetIso);
  return Number.isNaN(targetMs) || targetMs <= nowMs;
}

export function cleanHandle(raw: string | undefined | null): string {
  return (raw ?? '').replace(/^@+/, '').trim();
}

export function nameInitials(source: string | undefined | null): string {
  const cleaned = cleanHandle(source);
  if (!cleaned) {
    return 'P';
  }
  const parts = cleaned.split(/[\s_.-]+/).filter(Boolean);
  if (parts.length >= 2) {
    return (parts[0][0] + parts[1][0]).toUpperCase();
  }
  return cleaned.slice(0, 2).toUpperCase();
}

export function shortHash(value: string | undefined | null, head = 8, tail = 6): string {
  const trimmed = (value ?? '').trim();
  if (trimmed.length <= head + tail + 3) {
    return trimmed;
  }
  return `${trimmed.slice(0, head)}...${trimmed.slice(-tail)}`;
}

export async function copyTextToClipboard(value: string): Promise<boolean> {
  const trimmed = value.trim();
  if (!trimmed) {
    return false;
  }
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(trimmed);
      return true;
    }
  } catch {
    return fallbackCopy(trimmed);
  }
  return fallbackCopy(trimmed);
}

function fallbackCopy(value: string): boolean {
  if (typeof document === 'undefined') {
    return false;
  }
  try {
    const textarea = document.createElement('textarea');
    textarea.value = value;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(textarea);
    return ok;
  } catch {
    return false;
  }
}

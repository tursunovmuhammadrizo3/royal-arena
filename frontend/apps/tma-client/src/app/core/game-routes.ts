import type { GameCode } from '@shared';

export type GameRouteSlug = 'poker' | 'bura' | 'shashka' | 'shaxmat';

export const GAME_SLUGS: Record<GameCode, GameRouteSlug> = {
  poker: 'poker',
  bura: 'bura',
  checkers: 'shashka',
  chess: 'shaxmat',
};

export function routeSlugForGame(code: GameCode): GameRouteSlug {
  return GAME_SLUGS[code];
}

export function resolveGameCodeFromSlug(raw: string | null | undefined): GameCode | null {
  const normalized = (raw ?? '').trim().toLowerCase();
  switch (normalized) {
    case 'poker':
      return 'poker';
    case 'bura':
      return 'bura';
    case 'shashka':
    case 'checkers':
      return 'checkers';
    case 'shaxmat':
    case 'chess':
      return 'chess';
    default:
      return null;
  }
}

export function isSpectatorWsState(state: unknown): boolean {
  if (!state || typeof state !== 'object') {
    return false;
  }
  const record = state as { you_are?: unknown; your_color?: unknown; hand?: unknown };
  if (record.you_are === 'spectator' || record.your_color === 'spectator') {
    return true;
  }
  return false;
}

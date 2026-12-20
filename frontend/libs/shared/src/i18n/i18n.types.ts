import type { AppLang } from '../models/domain.models';

export type TranslationDict = Record<string, string>;
export type TranslationParams = Record<string, string | number | undefined | null>;

export interface LangOption {
  id: AppLang;
  short: string;
  label: string;
}

export const LANG_OPTIONS: readonly LangOption[] = [
  { id: 'uz', short: 'UZ', label: 'O‘zbekcha' },
  { id: 'ru', short: 'RU', label: 'Русский' },
  { id: 'en', short: 'EN', label: 'English' },
];

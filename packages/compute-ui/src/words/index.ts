import { ar } from './ar.js';
import { en } from './en.js';
import type { Words } from './en.js';
import { ja } from './ja.js';

export type { Words };

const catalogues: Record<string, Words> = { en, ja, ar };

/** The words for a language tag such as "ja-JP". English when we don't have it. */
export const wordsFor = (locale: string): Words => catalogues[locale.toLowerCase().split('-')[0] ?? 'en'] ?? en;

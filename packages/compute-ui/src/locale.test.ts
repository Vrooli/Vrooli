import { describe, expect, it } from 'vitest';
import { localeFor, usableLocale } from './locale.js';

describe('the language a browser says it speaks', () => {
  it.each([
    [['en-US@posix'], 'en', 'en'],
    [['en-US@posix', 'en-GB', 'en-US'], 'en', 'en-GB'],
    [['C', '', 'en_US'], 'en', 'en'],
    [['ar', 'ja_JP', 'ja-JP'], 'ja', 'ja-JP'],
    [['de-DE'], 'ar', 'ar'],
    [[], 'en', 'en'],
  ])('%j, read in %s, is %s', (tags, language, said) => {
    expect(localeFor(language, tags)).toBe(said);
  });

  it.each([['en-US@posix', 'en'], ['ja_JP.UTF-8', 'ja'], ['C', 'en'], ['', 'en'], ['en-GB', 'en-GB']])('%j can always write a date, as %s', (tag, said) => {
    expect(usableLocale(tag)).toBe(said);
    expect(() => new Intl.DateTimeFormat(usableLocale(tag))).not.toThrow();
  });
});

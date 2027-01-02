import { create } from '@bufbuild/protobuf';
import { MoneySchema } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import { describe, expect, it } from 'vitest';
import { createFormat } from './format.js';
import { wordsFor } from './words/index.js';

const NOW = new Date('2026-06-18T18:20:00Z');
const as = (locale: string, timeZone = 'America/New_York') => createFormat({ locale, timeZone, now: () => NOW, words: wordsFor(locale) });
const dollars = (amount: number) => create(MoneySchema, { currency: 'USD', micros: BigInt(Math.round(amount * 1e6)) });
/** Some locales put a narrow space before PM. */
const plain = (text: string) => text.replace(/[\u202f\u00a0]/g, ' ');

describe('money', () => {
  it.each([[89, '$89'], [2.4, '$2.40'], [0, '$0'], [-6, '-$6'], [1.999, '$2']])('says %s as %s', (amount, said) => {
    expect(as('en-US').money(dollars(amount))).toBe(said);
  });

  it('never calls a price under a cent nothing', () => {
    expect(as('en-US').money(dollars(0.0042))).toBe('$0.0042');
  });

  it('follows the person’s own way of writing it', () => {
    expect(plain(as('de-DE').money(dollars(2.4)))).toBe('2,40 $');
  });
});

describe('times', () => {
  it('names the day whenever it isn’t today', () => {
    const f = as('en-US');
    expect(plain(f.when(new Date('2026-06-18T20:30:00Z')))).toBe('4:30 PM');
    expect(plain(f.when(new Date('2026-06-19T07:00:00Z')))).toBe('3:00 AM tomorrow');
    expect(plain(f.when(new Date('2026-06-17T21:32:00Z')))).toBe('5:32 PM yesterday');
    expect(plain(f.when(new Date('2026-06-20T05:00:00Z')))).toBe('1:00 AM on June 20');
  });

  it('counts days where the person is, not where the server is', () => {
    const late = new Date('2026-06-19T02:00:00Z');
    expect(as('en-US').daysAway(late)).toBe(0);
    expect(as('en-US', 'Asia/Tokyo').daysAway(late)).toBe(0);
    expect(as('en-US', 'UTC').daysAway(late)).toBe(1);
  });

  it('adds the year to a day that is far away', () => {
    expect(as('en-US').day(new Date('2027-07-01T12:00:00Z'))).toBe('July 1, 2027');
  });

  it('finds midnight on the day the clocks change', () => {
    const noon = new Date('2026-03-08T16:00:00Z');
    expect(as('en-US').startOfDay(noon).toISOString()).toBe('2026-03-08T05:00:00.000Z');
  });
});

describe('sizes and spans', () => {
  const f = as('en-US');
  const GB = 1024 ** 3;
  it('uses the unit a person would', () => {
    expect(f.bytes(64 * GB)).toBe('64 GB');
    expect(f.bytes(1.24 * 1024 * GB)).toBe('1.24 TB');
    expect(f.bytes(BigInt(300 * 1024 ** 2))).toBe('0.3 GB');
    expect(f.bytes(20 * 1024 ** 2)).toBe('20 MB');
  });

  it('says how long in whole minutes, hours or days', () => {
    expect(f.span(4 * 60_000)).toBe('4 min');
    expect(f.span(125 * 60_000)).toBe('2 h 5 min');
    expect(f.span(3 * 86_400_000)).toBe('3 days');
  });

  it('leaves out what nobody knows', () => {
    expect(f.dots(['', '24 cores', undefined, 'Linux'])).toBe('24 cores · Linux');
  });

  it('keeps a Latin name and its number in order in a right-to-left line', () => {
    expect(as('ar').dots(['RTX 4080', '24'])).toBe('\u2068RTX 4080\u2069 · \u206824\u2069');
  });
});

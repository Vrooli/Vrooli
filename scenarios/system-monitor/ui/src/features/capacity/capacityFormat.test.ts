import { describe, expect, it } from 'vitest';
import { consumer } from '../../test-utils/factories/capacity';
import {
  NOT_READ,
  consumerLabel,
  describeReserved,
  formatClock,
  formatConsumerBytes,
  formatConsumerCores,
  formatConsumerTasks,
  formatUtcOffset,
  formatWhen,
  hostClockNote,
  hostTime,
  sharedConsumerNames,
} from './capacityFormat';

// Thursday 10 December 2026, 15:30 UTC.
const at = new Date(Date.UTC(2026, 11, 10, 15, 30));
const readerOffset = -at.getTimezoneOffset() * 60;

describe('the machine clock', () => {
  it("reads an instant's weekday and hour on the machine's offset, crossing midnight", () => {
    expect(hostTime(at, { zone: 'EST', offsetSeconds: -5 * 3600 })).toEqual({ weekday: 4, hour: 10 });
    expect(hostTime(at, { zone: 'JST', offsetSeconds: 9 * 3600 })).toEqual({ weekday: 5, hour: 0 });
    expect(hostTime(at)).toEqual({ weekday: at.getDay(), hour: at.getHours() });
  });

  it('formats times on the machine clock and leaves an absent instant empty', () => {
    const india = { zone: 'IST', offsetSeconds: 5.5 * 3600 };
    expect(formatClock(at.toISOString(), india)).toBe('21:00');
    expect(formatWhen(at.toISOString(), india, at)).toMatch(/Thu.*21:00/);
    expect(formatWhen('', india)).toBe('');
    expect(formatClock('not a time', india)).toBe('');
  });

  it('names the date, not the weekday, once the weekday would be ambiguous', () => {
    const india = { zone: 'IST', offsetSeconds: 5.5 * 3600 };
    const fiveWeeksLater = new Date(at.getTime() + 35 * 24 * 3600 * 1000);
    const far = formatWhen(at.toISOString(), india, fiveWeeksLater);
    expect(far).toMatch(/10/);
    expect(far).toMatch(/Dec/);
    expect(far).toMatch(/21:00/);
    expect(far).not.toMatch(/Thu/);
    const sixDaysLater = new Date(at.getTime() + 6 * 24 * 3600 * 1000);
    expect(formatWhen(at.toISOString(), india, sixDaysLater)).toMatch(/Thu.*21:00/);
  });

  it('words offsets with a true minus sign and half hours', () => {
    expect(formatUtcOffset(-5 * 3600)).toBe('UTC−5');
    expect(formatUtcOffset(5.5 * 3600)).toBe('UTC+5:30');
    expect(formatUtcOffset(0)).toBe('UTC');
  });

  it("notes the machine's zone only when the reader's clock differs", () => {
    expect(hostClockNote(undefined, at)).toBe('');
    expect(hostClockNote({ zone: 'TST', offsetSeconds: readerOffset }, at)).toBe('');
    const ahead = readerOffset + 3 * 3600;
    const note = hostClockNote({ zone: 'MCH', offsetSeconds: ahead }, at);
    expect(note).toBe(`Times are the machine's local time, ${formatUtcOffset(ahead)} (MCH).`);
    // A zone without an abbreviation is not repeated as a name.
    expect(hostClockNote({ zone: '+0530', offsetSeconds: ahead }, at)).toBe(`Times are the machine's local time, ${formatUtcOffset(ahead)}.`);
  });
});

describe('who is using the machine', () => {
  it('never shows an unread figure as zero', () => {
    for (const read of [formatConsumerBytes, formatConsumerCores, formatConsumerTasks]) {
      expect(read(-1n)).toBe(NOT_READ);
      expect(read(-1)).toBe(NOT_READ);
    }
    expect(formatConsumerBytes(0n)).toBe('0 B');
    expect(formatConsumerCores(0n)).toBe('0.0 cores');
    expect(formatConsumerTasks(0n)).toBe('0');
    expect(formatConsumerCores(2500n)).toBe('2.5 cores');
    expect(formatConsumerTasks(40n)).toBe('40');
  });

  it('adds the instance only to names that more than one unit carries', () => {
    const a = consumer({ scope: '/a', name: 'agent', instance: '0123456789abcdef' });
    const b = consumer({ scope: '/b', name: 'agent', instance: 'fedcba9876543210' });
    const c = consumer({ scope: '/c', name: 'other', instance: 'aaaaaaaaaaaa' });
    const noInstance = consumer({ scope: '/d', name: 'agent' });
    const shared = sharedConsumerNames([a, b, c]);
    expect(consumerLabel(a, shared)).toBe('scenario:agent (01234567)');
    expect(consumerLabel(b, shared)).toBe('scenario:agent (fedcba98)');
    expect(consumerLabel(c, shared)).toBe('scenario:other');
    // A shared name with no instance to add stays as it is.
    expect(consumerLabel(noInstance, sharedConsumerNames([a, noInstance]))).toBe('scenario:agent');
  });

  it('says what a unit\'s claims reserve, or that it holds none', () => {
    expect(describeReserved(consumer())).toBe('no claim');
    expect(describeReserved(consumer({ claims: 2, claimed: { cpu: 2000n, ram: 4n * 1024n ** 3n, vram: 8n * 1024n ** 3n } }))).toBe('reserves 8.00 GiB GPU memory · 4.00 GiB memory · 2.0 cores');
    expect(describeReserved(consumer({ claims: 1 }))).toBe('1 claim');
  });
});

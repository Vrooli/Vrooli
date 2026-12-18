import { describe, expect, it } from 'vitest';
import { parseBuddyInfoDistribution } from './buddyInfoModel';

describe('Linux buddyinfo presentation model', () => {
  it('keeps identical zones from different NUMA nodes separate and retains zero counts', () => {
    expect(parseBuddyInfoDistribution({
      'Node 0 · Normal': '[0 0 1]',
      'Node 1 · Normal': '[0 2 0]',
    })).toEqual([
      { zone: 'Node 0 · Normal', order: 0, freeBlocks: 0n, blockSizeBytes: 4096n },
      { zone: 'Node 0 · Normal', order: 1, freeBlocks: 0n, blockSizeBytes: 8192n },
      { zone: 'Node 0 · Normal', order: 2, freeBlocks: 1n, blockSizeBytes: 16384n },
      { zone: 'Node 1 · Normal', order: 0, freeBlocks: 0n, blockSizeBytes: 4096n },
      { zone: 'Node 1 · Normal', order: 1, freeBlocks: 2n, blockSizeBytes: 8192n },
      { zone: 'Node 1 · Normal', order: 2, freeBlocks: 0n, blockSizeBytes: 16384n },
    ]);
  });

  it('fails closed for malformed, empty, or excessive histograms', () => {
    expect(parseBuddyInfoDistribution(undefined)).toBeNull();
    expect(parseBuddyInfoDistribution({ Normal: '0 1 2' })).toBeNull();
    expect(parseBuddyInfoDistribution({ Normal: '[]' })).toBeNull();
    expect(parseBuddyInfoDistribution({ Normal: `[${Array(65).fill('0').join(' ')}]` })).toBeNull();
  });
});

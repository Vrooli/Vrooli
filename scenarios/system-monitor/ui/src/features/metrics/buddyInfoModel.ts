export interface BuddyInfoOrder {
  zone: string;
  order: number;
  freeBlocks: bigint;
  blockSizeBytes: bigint;
}

const MAX_ORDERS = 64;

/** Parse Linux buddyinfo without exposing kernel text as UI. Any malformed zone fails the view closed. */
export function parseBuddyInfoDistribution(
  zones: Readonly<Record<string, string>> | undefined,
): BuddyInfoOrder[] | null {
  if (!zones || Object.keys(zones).length === 0) return null;

  const rows: BuddyInfoOrder[] = [];
  for (const [zone, encodedCounts] of Object.entries(zones).sort(([left], [right]) => left.localeCompare(right, undefined, { numeric: true }))) {
    if (!zone.trim() || typeof encodedCounts !== 'string') return null;
    const match = /^\[(\d+(?:\s+\d+)*)\]$/.exec(encodedCounts.trim());
    const encoded = match?.[1];
    if (!encoded) return null;
    const counts = encoded.split(/\s+/);
    if (counts.length > MAX_ORDERS) return null;

    for (const [order, rawCount] of counts.entries()) {
      try {
        const freeBlocks = BigInt(rawCount);
        rows.push({ zone, order, freeBlocks, blockSizeBytes: 4096n * (2n ** BigInt(order)) });
      } catch {
        return null;
      }
    }
  }
  return rows.length > 0 ? rows : null;
}

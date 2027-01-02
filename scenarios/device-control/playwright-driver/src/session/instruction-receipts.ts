/** Full-size screenshots and DOM snapshots can each occupy 10 MiB. */
export const MAX_OUTCOME_BYTES = 32 * 1024 * 1024;
const MAX_RECEIPTS = 1000;

export interface InstructionReceipt {
  readonly fingerprint: string;
  readonly response: Uint8Array;
}

/** FIFO on a single lease. Expiry never releases the operation number. */
export class InstructionReceipts {
  private readonly retained = new Map<number, InstructionReceipt>();
  private bytes = 0;

  get size(): number {
    return this.retained.size;
  }

  get(sequence: number): InstructionReceipt | undefined {
    return this.retained.get(sequence);
  }

  retain(sequence: number, receipt: InstructionReceipt): void {
    const size = receipt.response.byteLength;
    if (size > MAX_OUTCOME_BYTES || this.retained.has(sequence)) {
      throw new RangeError('Invalid instruction receipt');
    }
    for (const [prior, entry] of this.retained) {
      if (this.retained.size < MAX_RECEIPTS && this.bytes + size <= MAX_OUTCOME_BYTES) break;
      this.retained.delete(prior);
      this.bytes -= entry.response.byteLength;
    }
    this.retained.set(sequence, receipt);
    this.bytes += size;
  }

  clear(): void {
    this.retained.clear();
    this.bytes = 0;
  }
}

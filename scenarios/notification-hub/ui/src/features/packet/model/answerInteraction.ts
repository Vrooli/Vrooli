const MAX_GAP_MS = 15_000;
const MAX_ESTIMATE_MS = 30 * 60_000;

/** Sum short intervals between observed draft edits and submission in one view. */
export class AnswerInteraction {
  private lastEdit: number | undefined;
  private total = 0;

  edit(at: number) {
    this.include(at);
    this.lastEdit = at;
  }

  interrupt() {
    this.lastEdit = undefined;
  }

  estimateAtSubmit(at: number) {
    this.include(at);
    this.interrupt();
    return Math.round(this.total);
  }

  private include(at: number) {
    if (this.lastEdit === undefined) return;
    const gap = at - this.lastEdit;
    if (gap > 0 && gap <= MAX_GAP_MS) {
      this.total = Math.min(this.total + gap, MAX_ESTIMATE_MS);
    }
  }
}

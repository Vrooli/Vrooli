import type { Input } from "../api/surfaces";

export function isMove(action: Input) {
  return action.type === "pointer" && action.action === "move";
}

// Preserve click, drag, navigation and keystroke order. Hover samples are
// replaceable only with an adjacent move, never across a down/up boundary.
export class InputQueue {
  private waiting: Input[] = [];
  private flight?: Promise<void>;
  private halted = false;

  constructor(
    private apply: (event: Input) => Promise<void>,
    private failed: (reason: unknown) => void,
  ) {}

  push(event: Input) {
    if (this.halted) return false;
    if (event.type === "controller" || event.type === "clear") {
      // A hold describes current state. Discard superseded samples even when
      // a keyboard or pointer event arrived in the middle of a slow hold.
      this.waiting = this.waiting.filter((item) => item.type !== "controller");
    }
    const last = this.waiting.at(-1);
    if (last && isMove(last) && isMove(event)) {
      this.waiting[this.waiting.length - 1] = event;
    } else if (
      last?.type === "wheel" &&
      event.type === "wheel" &&
      last.x === event.x &&
      last.y === event.y &&
      last.expected_viewport_height === event.expected_viewport_height &&
      last.expected_viewport_width === event.expected_viewport_width
    ) {
      last.delta_x += event.delta_x;
      last.delta_y += event.delta_y;
    } else if (this.waiting.length >= 48) {
      this.waiting.length = 0;
      return false;
    } else this.waiting.push(event);
    this.flight ??= this.drain();
    return true;
  }

  private async drain() {
    try {
      let event;
      while (!this.halted && (event = this.waiting.shift())) await this.apply(event);
    } catch (error) {
      this.waiting.length = 0;
      if (!this.halted) this.failed(error);
    } finally {
      this.flight = undefined;
    }
  }

  async idle() {
    while (this.flight) await this.flight;
  }

  close() {
    this.halted = true;
    this.waiting.length = 0;
  }
}

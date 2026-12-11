import type { DesktopPoint } from "./desktopViewportGeometry";

export type DesktopInputMode = "direct" | "trackpad" | "scroll";
export type DesktopTouchMode = DesktopInputMode | "pan";
export type DesktopTouchAction =
  | { type: "tap" | "rightClick"; point: DesktopPoint }
  | { type: "pointer" | "pan"; delta: DesktopPoint }
  | { type: "scroll"; delta: DesktopPoint; point: DesktopPoint }
  | { type: "zoom"; anchor: DesktopPoint; destination: DesktopPoint; factor: number };

const tapSlop = 8;
export const desktopLongPressMs = 520;
export const desktopDoubleTapMs = 280;
const pinchSlop = .08;
const difference = (a: DesktopPoint, b: DesktopPoint) => ({ x: a.x - b.x, y: a.y - b.y });
const length = ({ x, y }: DesktopPoint) => Math.hypot(x, y);
const midpoint = (a: DesktopPoint, b: DesktopPoint) => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });

export function isDesktopDoubleTap(a: DesktopPoint, b: DesktopPoint) {
  return length(difference(a, b)) <= 28;
}

/** Each contact sequence locks to one intent. A remaining finger may never restart a gesture. */
export class DesktopTouchGesture {
  private contacts = new Map<number, DesktopPoint>();
  private start?: DesktopPoint;
  private previous?: DesktopPoint;
  private pair?: { center: DesktopPoint; distance: number };
  private pairStart?: Map<number, DesktopPoint>;
  private intent?: "single" | "pan" | "scroll" | "zoom" | "finished";
  private mode: DesktopTouchMode = "direct";

  get count() { return this.contacts.size; }
  get awaitingPair() { return this.count === 2 && !this.intent; }
  has(id: number) { return this.contacts.has(id); }

  begin(id: number, point: DesktopPoint, mode: DesktopTouchMode) {
    this.contacts.set(id, point);
    if (this.count === 1) {
      this.mode = mode;
      this.start = point;
      this.previous = point;
    } else if (this.count === 2 && this.intent !== "finished") {
      this.intent = undefined;
      this.pair = this.measurePair();
      this.pairStart = new Map(this.contacts);
    } else {
      this.intent = "finished";
    }
  }

  move(id: number, point: DesktopPoint): DesktopTouchAction | undefined {
    if (!this.contacts.has(id) || this.intent === "finished") return;
    this.contacts.set(id, point);
    if (this.count === 2) return this.movePair(false);
    if (!this.start || !this.previous) return;
    if (!this.intent && length(difference(point, this.start)) < tapSlop) return;
    this.intent = "single";
    const delta = difference(point, this.previous);
    this.previous = point;
    if (this.mode === "trackpad") return { type: "pointer", delta };
    if (this.mode === "scroll") return { type: "scroll", delta, point: this.start };
    return { type: "pan", delta };
  }

  settlePair() {
    if (this.awaitingPair) return this.movePair(true);
  }

  end(id: number, point: DesktopPoint): DesktopTouchAction | undefined {
    if (!this.contacts.delete(id)) return;
    const isTap = !this.count && !this.intent && this.start &&
      length(difference(point, this.start)) < tapSlop;
    if (this.count) this.intent = "finished";
    else this.cancel();
    if (isTap) return { type: "tap", point };
  }

  longPress(): DesktopTouchAction | undefined {
    if (this.count !== 1 || this.intent || !this.start || (this.mode !== "trackpad" && this.mode !== "direct")) return;
    this.intent = "finished";
    return { type: "rightClick", point: this.start };
  }

  cancel() {
    this.contacts.clear();
    this.start = this.previous = undefined;
    this.pair = this.pairStart = undefined;
    this.intent = undefined;
  }

  private movePair(settled: boolean): DesktopTouchAction | undefined {
    const previous = this.pair;
    if (!previous || !this.pairStart) return;
    const next = this.measurePair();
    const factor = Math.max(1, next.distance) / Math.max(1, previous.distance);
    const delta = difference(next.center, previous.center);
    if (!this.intent) {
      const start = this.pairStart;
      const travel = Array.from(this.contacts, ([id, point]) => length(difference(point, start.get(id)!)));
      const bothMoved = Math.min(...travel) > 1;
      const separation = Math.abs(next.distance - previous.distance);
      const anchoredPinch = settled && Math.max(...travel) >= 28 && separation >= 20;
      const pinch = Math.abs(factor - 1) >= pinchSlop && separation >= Math.max(6, length(delta) * .65);
      if ((bothMoved || anchoredPinch) && pinch) this.intent = "zoom";
      else if (bothMoved && length(delta) >= tapSlop) this.intent = this.mode === "trackpad" ? "scroll" : "pan";
      else return;
    }
    this.pair = next;
    if (this.intent === "zoom") return { type: "zoom", anchor: previous.center, destination: next.center, factor };
    if (this.intent === "scroll") return { type: "scroll", delta, point: next.center };
    return { type: "pan", delta };
  }

  private measurePair() {
    // Called only in the two-contact branch.
    const [a, b] = [...this.contacts.values()] as [DesktopPoint, DesktopPoint];
    return { center: midpoint(a, b), distance: length(difference(a, b)) };
  }
}

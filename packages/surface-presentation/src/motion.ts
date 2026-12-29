import { validSize, type ActivityEvent, type ActivityKind, type Point, type Size } from "./activity.js";

export type Pace = "natural" | "demonstration" | "instant";

function clamp(n: number) {
  return Math.max(0, Math.min(1, n));
}

export interface Travel {
  start: Point;
  finish: Point;
  bend: Point;
  startTime: number;
  duration: number;
}

export function travel(
  start: Point, finish: Point, viewport: Size, startTime: number, pace: Pace, random = Math.random,
): Travel {
  const dx = (finish.x - start.x) * viewport.width;
  const dy = (finish.y - start.y) * viewport.height;
  const distance = Math.hypot(dx, dy);
  const span = Math.hypot(viewport.width, viewport.height);
  // Perturb only the hand's arc and speed. Contacts always land on the
  // reported pixels. A short adjustment has less bend than a long reach.
  const curve = (random() - 0.5) * Math.min(0.34, distance / 300);
  const bend = {
    x: clamp((start.x + finish.x) / 2 - dy * curve / viewport.width),
    y: clamp((start.y + finish.y) / 2 + dx * curve / viewport.height),
  };
  const base = 54 + 220 * Math.sqrt(distance / span);
  const duration = pace === "instant" || distance < 2 ? 0
    : Math.round(base * (0.91 + random() * 0.18) * (pace === "demonstration" ? 1.48 : 1));
  return { start, finish, bend, startTime, duration };
}

/** A minimum-jerk reach with a slightly longer braking phase. Coordinates are relative to content. */
export function pointOn(path: Travel, now: number): Point {
  const { start, bend, finish, duration, startTime } = path;
  if (now >= startTime + duration) return finish;
  if (now <= startTime) return start;
  const time = (now - startTime) / duration;
  const t = time * (1.28 - 0.28 * time);
  const u = t * t * t * (10 + t * (-15 + 6 * t));
  const a = (1 - u) ** 2, b = 2 * (1 - u) * u, c = u * u;
  return {
    x: a * start.x + b * bend.x + c * finish.x,
    y: a * start.y + b * bend.y + c * finish.y,
  };
}

function position(event: ActivityEvent, point: Point | undefined, viewport: Size): Point | undefined {
  if (!point) return;
  const size = event.size ?? viewport;
  if (point.x >= size.width || point.y >= size.height) return;
  // A stream can lag a rotation or navigation. Rescaling a matching aspect
  // ratio is safe for high-DPI video, projecting across different layouts isn't.
  if (Math.abs(size.width * viewport.height / (size.height * viewport.width) - 1) > 0.02) return;
  return { x: point.x / size.width, y: point.y / size.height };
}

export interface Contact {
  kind: ActivityKind;
  at: Point;
  when: number;
}
export interface Frame {
  kind: ActivityKind;
  now: number;
  age: number;
  at?: Point;
  destination?: Point;
  typingAnchor?: Point;
  gesture?: Travel;
  tail?: Travel;
  contacts: Contact[];
  pressed: boolean;
  opacity: number;
  pace: Pace;
  nextIn: number;
}

// Keep only the latest destination, plus brief impressions at verified contacts.
// No input queue or wall-clock synchronization lives in the presentation.
export class Motion {
  private reach?: Travel;
  private last?: Point;
  private typingAnchor?: Point;
  private stroke?: Travel;
  private contacts: Contact[] = [];
  private kind: ActivityKind = "clear";
  private started = 0;
  private until = 0;
  private origin?: Size;

  constructor(private readonly pace: Pace) {}

  clear() {
    this.kind = "clear";
    this.contacts = [];
    this.typingAnchor = undefined;
    this.last = this.origin = this.reach = this.stroke = undefined;
  }

  private point(now: number) {
    if (this.stroke && now >= this.stroke.startTime) return pointOn(this.stroke, now);
    return this.reach && pointOn(this.reach, now);
  }

  present(event: ActivityEvent, viewport: Size, now: number) {
    if (event.kind === "clear" || !validSize(viewport)) {
      this.clear();
      return;
    }
    if (event.kind === "navigate" || this.origin?.width !== viewport.width ||
        this.origin?.height !== viewport.height) this.clear();
    this.origin = { ...viewport };
    const at = position(event, event.at, viewport);
    const to = position(event, event.to, viewport);
    const previous = this.point(now) ?? this.last;
    const path = at && travel(previous ?? at, at, viewport, now, this.pace);
    // High-rate provider movement already contains a trajectory. Match its
    // cadence rather than restarting a long ease on every small delta.
    if (path && (this.kind === "move" || this.kind === "click" && event.kind === "click") && now - this.started < 90) {
      path.duration = Math.min(path.duration, Math.max(12, (now - this.started) * 1.35));
    }
    const contact = now + (path?.duration ?? 0);
    // A drag reports its endpoints only. Preserve the direct segment for
    // inspection instead of implying a curved user gesture was recorded.
    const stroke = at && to && travel(at, to, viewport, contact, this.pace, () => 0.5);
    if (stroke && this.pace !== "instant") stroke.duration = Math.max(155, stroke.duration);
    this.contacts = this.contacts.filter(marker => now - marker.when < 435);
    // If another action interrupts a reach, show the confirmed contact
    // immediately instead of leaving a delayed pulse on the next action.
    for (const marker of this.contacts) marker.when = Math.min(marker.when, now);
    if (at && ["click", "tap", "focus", "drag", "swipe"].includes(event.kind)) {
      this.contacts.push({ kind: event.kind, at, when: contact });
      this.contacts = this.contacts.slice(-3);
    }
    // Typing carries no coordinates. Keep the badge at the last confirmed
    // contact through a continuous burst, without fabricating a pointer.
    // Any intervening action (including scroll or Tab) breaks the association.
    if (event.kind === "click" || event.kind === "focus" || event.kind === "tap") {
      this.typingAnchor = at;
    } else if (event.kind !== "typing" || now >= this.until) {
      this.typingAnchor = undefined;
    }
    // Consecutive typing signals extend a single generic indicator.
    if (event.kind !== "typing" || this.kind !== "typing" || now >= this.until) this.started = now;
    this.last = to ?? at ?? this.last;
    this.kind = event.kind;
    this.reach = path;
    this.stroke = stroke;
    this.until = contact + (stroke?.duration ?? 0) + (this.pace === "demonstration" ? 1780 : 1200);
  }

  frame(now: number, retain = false): Frame | undefined {
    if (this.kind === "clear" || (!retain && now >= this.until)) return;
    const instant = this.pace === "instant";
    const elapsed = this.reach ? now - this.reach.startTime - this.reach.duration : 0;
    const tail = this.pace === "demonstration" && this.reach?.duration && elapsed < 130 ? this.reach : undefined;
    const moving = !!this.stroke && elapsed >= 0 && elapsed <= this.stroke.duration;
    const pressed = moving || (this.kind === "click" || this.kind === "tap") && elapsed >= 0 && elapsed < 115;
    const contacts = this.contacts.filter(marker => now - marker.when < 435);
    const remaining = retain ? Infinity : this.until - now;
    const fade = instant ? 0 : 205;
    const next = instant ? remaining : Math.max(0, remaining - fade);
    // Leave a stationary canvas untouched until the next visible change.
    const animated = !instant && (elapsed < 0 || !!tail || moving || pressed || contacts.length ||
      this.kind === "typing" && now < this.until || remaining <= fade);
    return {
      kind: this.kind, now, age: now - this.started,
      at: this.point(now), destination: this.stroke?.finish ?? this.reach?.finish,
      typingAnchor: this.kind === "typing" ? this.typingAnchor : undefined,
      tail, gesture: elapsed >= 0 ? this.stroke : undefined, contacts,
      pressed: !instant && pressed, opacity: instant ? 1 : clamp(remaining / fade),
      pace: this.pace, nextIn: animated ? 0 : next,
    };
  }
}

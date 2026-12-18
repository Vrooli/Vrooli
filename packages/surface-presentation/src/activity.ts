const kinds = [
  "move", "click", "focus", "tap", "swipe", "drag", "scroll", "typing", "key", "navigate", "clear",
] as const;

export type ActivityKind = (typeof kinds)[number];
export interface Point { x: number; y: number }
export interface Size { width: number; height: number }

export interface ActivityEvent {
  kind: ActivityKind;
  at?: Point;
  to?: Point;
  size?: Size;
}

export type PresentationMode = "auto" | "instant" | "natural" | "demonstration" | "off";

export interface PresentationOptions {
  /** A localized UI name. Never derive a label from the contents of a page. */
  actor: string;
  /** Logical size of the currently displayed surface, independent of pixel density. */
  viewport: () => Size | null;
  labels?: Partial<Record<ActivityKind, string>>;
  mode?: PresentationMode;
  reducedMotion?: boolean;
  /** Keep the last preview visible for manual inspection in a replay. */
  retain?: boolean;
  onAnnouncement?: (message: string) => void;
}

export type OpenStream = (signal: AbortSignal) => Promise<Response>;

export interface Presentation {
  /** Display one validated action. Does not inject input or read the source frame. */
  show(event: unknown): void;
  /** Replace the previous subscription. An ended or denied stream is not polled. */
  follow(open: OpenStream): void;
  clear(): void;
  destroy(): void;
}

function object(value: unknown, keys: readonly string[]): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value) &&
    Object.keys(value).every(key => keys.includes(key));
}

const maxDimension = 65536;

function coordinate(n: unknown): n is number {
  return typeof n === "number" && Number.isSafeInteger(n) && n >= 0;
}

export function validSize(value: unknown): value is Size {
  return object(value, ["width", "height"]) && coordinate(value.width) && value.width > 0 && value.width <= maxDimension &&
    coordinate(value.height) && value.height > 0 && value.height <= maxDimension;
}

function validPoint(value: unknown, size?: Size): value is Point {
  return object(value, ["x", "y"]) && coordinate(value.x) && coordinate(value.y) &&
    value.x < (size?.width ?? maxDimension) && value.y < (size?.height ?? maxDimension);
}

/** Copy only whitelisted geometry. Never retain a caller's object or decode text. */
export function parseActivity(value: unknown): ActivityEvent | null {
  if (!object(value, ["kind", "at", "to", "size"])) return null;
  const kind = kinds.find(candidate => candidate === value.kind);
  if (!kind) return null;
  const { at, to, size } = value;
  if (kind === "clear" || kind === "typing" || kind === "key" || kind === "navigate") {
    return at === undefined && to === undefined && size === undefined ? { kind } : null;
  }
  const event: ActivityEvent = { kind };
  if (size !== undefined) {
    if (at === undefined || !validSize(size)) return null;
    event.size = { width: size.width, height: size.height };
  }
  if (at !== undefined) {
    if (!validPoint(at, event.size)) return null;
    event.at = { x: at.x, y: at.y };
  }
  if (to !== undefined) {
    if (!event.at || (kind !== "drag" && kind !== "swipe") || !validPoint(to, event.size)) return null;
    event.to = { x: to.x, y: to.y };
  }
  return event;
}

// Reject damaged data as a unit. A partial last record has no framing assurance.
// A slow or malicious writer can never grow our line buffer beyond this limit.
const maxRecord = 512;

export async function readActivity(
  response: Response,
  signal: AbortSignal,
  receive: (event: ActivityEvent) => void,
): Promise<void> {
  const type = response.headers.get("content-type")?.split(";", 1)[0]?.trim().toLowerCase();
  if (signal.aborted || response.status !== 200 || !response.body || type !== "application/x-ndjson") {
    await response.body?.cancel();
    return;
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder("utf-8", { fatal: true });
  const line = new Uint8Array(maxRecord);
  let length = 0;
  const cancel = () => { void reader.cancel().catch(() => {}); };
  signal.addEventListener("abort", cancel, { once: true });
  try {
    while (!signal.aborted) {
      const { done, value } = await reader.read();
      if (done || signal.aborted) return;
      let offset = 0;
      while (offset < value.length && !signal.aborted) {
        const newline = value.indexOf(10, offset);
        const end = newline === -1 ? value.length : newline;
        if (length + end - offset > maxRecord) return;
        line.set(value.subarray(offset, end), length);
        length += end - offset;
        if (newline === -1) break;
        const raw = decoder.decode(line.subarray(0, length)).trim();
        length = 0;
        offset = end + 1;
        if (!raw) continue;
        let event: ActivityEvent | null;
        try {
          event = parseActivity(JSON.parse(raw));
        } catch {
          return;
        }
        if (!event) return;
        receive(event);
      }
    }
  } finally {
    signal.removeEventListener("abort", cancel);
    cancel();
    reader.releaseLock();
  }
}

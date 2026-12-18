import { createHash } from 'node:crypto';

const safeEventNames = new Set([
  'BeginFrame',
  'DrawFrame',
  'DroppedFrame',
  'RasterTask',
  'ScrollLayer',
  'Profile',
  'ProfileChunk',
  'RunTask',
  'Program',
  'EvaluateScript',
  'FunctionCall',
  'EventDispatch',
  'Layout',
  'UpdateLayoutTree',
  'Paint',
  'CompositeLayers',
  'Commit',
  'FireAnimationFrame',
  'TimerFire',
  'TimerInstall',
  'ParseHTML',
  'ResourceSendRequest',
  'ResourceReceiveResponse',
  'ResourceReceivedData',
  'ResourceFinish',
  'FrameStartedLoading',
  'firstContentfulPaint',
  'firstPaint',
  'navigationStart',
  'largestContentfulPaint::Candidate',
]);
const safePhases = new Set([
  'P',
  'B',
  'E',
  'X',
  'I',
  'C',
  'M',
  's',
  't',
  'f',
  'b',
  'e',
  'n',
  'O',
  'D',
  'R',
  'N',
  'T',
  'p',
  'F',
]);

const inputTypes = new Set([
  'click',
  'dblclick',
  'input',
  'beforeinput',
  'change',
  'scroll',
  'scrollend',
  'wheel',
  'keydown',
  'keyup',
  'keypress',
  'touchstart',
  'touchmove',
  'touchend',
  'touchcancel',
  'mousemove',
  'mousedown',
  'mouseup',
  'mouseover',
  'mouseout',
  'pointermove',
  'pointerdown',
  'pointerup',
  'pointercancel',
  'pointerenter',
  'pointerleave',
  'drag',
  'dragend',
  'dragstart',
  'dragover',
  'drop',
  'focus',
  'blur',
  'resize',
  'load',
  'DOMContentLoaded',
  'visibilitychange',
]);

type Fields = Record<string, unknown>;

function fields(value: unknown): Fields {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Fields) : {};
}

// Trace identifiers correlate timestamps within this document only. Never
// export operating-system PIDs, memory addresses or caller-supplied local IDs.
function ordinals() {
  const ids = new Map<string | number, number>();
  return (value: string | number): number => {
    const existing = ids.get(value);
    if (existing) return existing;
    const next = ids.size + 1;
    ids.set(value, next);
    return next;
  };
}

// Component symbols are page data. Publish opaque references, which the
// analysis owner can resolve against declarations in its local source tree.
function componentReference(name: string): string | undefined {
  const match =
    /^⚛\s*([A-Z][A-Za-z0-9_$]{0,127})(?:\s*(?:\((?:mount|update|nested-update)\)|\[(?:mount|update|nested-update)\]))?$/.exec(
      name
    );
  if (!match?.[1]) return;
  return '⚛ component-' + createHash('sha256').update(match[1]).digest('hex').slice(0, 32);
}

// Only timing, allowlisted names and bounded input categories leave the driver.
// Raw args, metadata, URLs, profile call frames, headers and user timing text
// may all contain page or credential material, even on an isolated process.
export function projectTraceEvents(
  raw: unknown[],
  allowed: readonly string[],
  channel: 'monitor' | 'performance'
): Fields[] {
  const categories = new Set(allowed);
  const pid = ordinals();
  const tid = ordinals();
  const local = ordinals();
  const events: Fields[] = [];
  for (const value of raw) {
    const event = fields(value);
    if (
      typeof event.name !== 'string' ||
      typeof event.cat !== 'string' ||
      typeof event.ph !== 'string' ||
      !safePhases.has(event.ph) ||
      typeof event.ts !== 'number' ||
      !Number.isFinite(event.ts)
    )
      continue;
    const accepted = event.cat.split(',').filter((cat) => categories.has(cat));
    if (!accepted.length) continue;
    const projected: Fields = {
      name: safeEventNames.has(event.name) ? event.name : 'OtherEvent',
      cat: accepted.join(','),
      ph: event.ph,
      ts: event.ts,
    };
    if (typeof event.dur === 'number' && Number.isFinite(event.dur) && event.dur >= 0)
      projected.dur = event.dur;
    if (typeof event.pid === 'number' && Number.isSafeInteger(event.pid))
      projected.pid = pid(event.pid);
    if (typeof event.tid === 'number' && Number.isSafeInteger(event.tid))
      projected.tid = tid(event.tid);
    if (channel === 'performance') {
      if (event.name === 'EventDispatch') {
        const data = fields(fields(event.args).data);
        const type = data.type ?? data.eventType;
        if (typeof type === 'string' && inputTypes.has(type)) projected.args = { data: { type } };
      }
      if (accepted.includes('blink.user_timing') && (event.ph === 'b' || event.ph === 'e')) {
        const id = fields(event.id2).local;
        const ref = componentReference(event.name);
        if (ref && typeof id === 'string' && id.length > 0 && id.length <= 64) {
          projected.name = ref;
          projected.id2 = { local: '0x' + local(id).toString(16) };
        }
      }
    }
    events.push(projected);
  }
  return events;
}

function metrics(value: unknown, names: string[]): Fields {
  const input = fields(value);
  const result: Fields = {};
  for (const name of names) {
    const number = input[name];
    if (typeof number === 'number' && Number.isFinite(number) && number >= 0) result[name] = number;
  }
  return result;
}

// The page controls the observer global. Treat every field as untrusted.
export function projectWebVitals(value: unknown): Fields {
  const input = fields(value);
  const out = metrics(input, ['startedAt', 'fcp']);
  if (input.lcp) out.lcp = metrics(input.lcp, ['value', 'size', 'renderTime', 'loadTime']);
  if (input.cls) out.cls = metrics(input.cls, ['value', 'entries']);
  if (input.navigation) {
    const nav = metrics(input.navigation, [
      'domContentLoaded',
      'loadEventEnd',
      'responseEnd',
      'domInteractive',
    ]);
    const type = fields(input.navigation).type;
    if (
      typeof type === 'string' &&
      ['navigate', 'reload', 'back_forward', 'prerender'].includes(type)
    )
      nav.type = type;
    out.navigation = nav;
  }
  if (Array.isArray(input.longTasks)) {
    out.longTasks = input.longTasks.map((task) => metrics(task, ['duration', 'startTime']));
  }
  if (Array.isArray(input.paint)) {
    out.paint = input.paint.flatMap((paint) => {
      const name = fields(paint).name;
      return name === 'first-contentful-paint' || name === 'first-paint'
        ? [{ name, ...metrics(paint, ['startTime']) }]
        : [];
    });
  }
  return out;
}

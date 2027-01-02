import { randomUUID } from 'node:crypto';
import type { CDPSession, Page } from 'playwright-core';
import { getCachedCDPSession } from './cdp-session';

export interface Click {
  pointer: 'mouse' | 'touch' | 'pen';
  target: number;
  x: number;
  y: number;
  width: number;
  height: number;
  view_width: number;
  view_height: number;
  travel: number;
  samples: number;
  overshoot?: number;
}
type Input = { focus: boolean; order: number } | Click;

// A fresh isolated world on each top document. Only emit click endpoints,
// accumulated CSS travel and Tab focus counts. No key, page text, selectors,
// continuous traces, cursor decorations or movement across scroll boundaries.
function listener(binding: string): string {
  return `(() => {
    if (window !== top) return;
    const emit = window[${JSON.stringify(binding)}];
    const targets = new WeakMap(), focused = new WeakMap();
    const options = {capture:true, passive:true};
    let position, start, segment=0, targetCount=0, travel=0, samples=0, tab=false, order=0;
    const points = [];
    const reset = () => { segment++; position=undefined; start=undefined; points.length=0; travel=0; samples=0; };
    let w=innerWidth,h=innerHeight;
    window.addEventListener("scroll", reset, options);
    // A Chromium screenshot can resize the viewport briefly and restore it.
    // Only an input observed in a changed viewport starts a new segment.
    const viewport = () => {
      if (innerWidth===w && innerHeight===h) return;
      w=innerWidth; h=innerHeight; reset();
    };
    window.addEventListener("keydown", e => {tab = e.isTrusted && e.key==="Tab";}, options);
    window.addEventListener("keyup", () => {tab=false;}, options);
    window.addEventListener("focusin", e => {
      if (!tab || !e.isTrusted || !(e.target instanceof Element)) return;
      tab=false;
      const visited=focused.has(e.target);
      if (!visited) focused.set(e.target, ++order);
      emit(JSON.stringify({segment,focus:visited,order:focused.get(e.target)}));
    }, options);
    window.addEventListener("pointermove", e => {
      if (!e.isTrusted || !position || e.pointerType!=="mouse") return;
      viewport();
      if (!position) return;
      const distance=Math.hypot(e.clientX-position.x, e.clientY-position.y);
      if (distance>0) {
        travel+=distance; samples++; position={x:e.clientX,y:e.clientY};
        if (points.length<512) points.push(position);
      }
    }, options);
    window.addEventListener("click", e => {
      if (!e.isTrusted || e.detail<1 || !(e.target instanceof Element)) return;
      viewport();
      const target = e.target.closest('button,input,select,textarea,a[href],[role="button"],[role="link"],[role="menuitem"]') || e.target;
      const pointer=e.pointerType;
      if (pointer!=="mouse" && pointer!=="touch" && pointer!=="pen") return;
      if (pointer!=="mouse") reset();
      const {width,height}=target.getBoundingClientRect();
      if (!targets.has(target)) targets.set(target, ++targetCount);
      const x=e.clientX,y=e.clientY;
      if (position) travel+=Math.hypot(x-position.x, y-position.y);
      // Maximum projection past the click along the movement axis. Never
      // persist or transmit the individual movement samples.
      let overshoot;
      if (start && samples>0 && samples===points.length) {
        const dx=x-start.x, dy=y-start.y, distance=Math.hypot(dx,dy);
        if (distance>0) {
          overshoot=0;
          for (const p of points) overshoot=Math.max(overshoot,((p.x-x)*dx+(p.y-y)*dy)/distance);
        }
      }
      emit(JSON.stringify({segment,pointer,target:targets.get(target),x,y,width,height,view_width:innerWidth,view_height:innerHeight,samples,travel,overshoot}));
      if (pointer==="mouse") start=position={x,y};
      points.length=0;
      travel=0; samples=0;
    }, options);
  })();`;
}

export async function observeInput(
  cdp: CDPSession,
  record: (input: Input, segment: number) => void,
  missing: () => void
): Promise<void> {
  const worldName = randomUUID(),
    name = randomUUID();
  let previous = '',
    segment = 0;
  cdp.on('Runtime.bindingCalled', (event) => {
    if (event.name !== name) return;
    try {
      const { segment: local, ...input } = JSON.parse(event.payload) as Input & { segment: number };
      const key = event.executionContextId + '/' + local;
      if (previous !== key) {
        segment++;
        previous = key;
      }
      record(input, segment);
    } catch {
      missing();
    }
  });
  await cdp.send('Runtime.addBinding', { name, executionContextName: worldName });
  await cdp.send('Page.enable');
  await cdp.send('Page.addScriptToEvaluateOnNewDocument', {
    worldName,
    source: listener(name),
    runImmediately: true,
  });
}

type Contact = { x: number; y: number };
type ContactTarget = { frame_path?: readonly string[]; selector?: string };

// A watched click only needs its endpoint. A document with a permanent
// listener would also observe the operator's input after a takeover. Arm one
// passive listener in a CDP isolated world, release it before yielding the
// page and keep all browser work optional.
const contactWorld = 'vrooli.surface-contact';
const watchContact = (target: ContactTarget): string => `new Promise(resolve => {
  let scope = window;
  for (const frame of ${JSON.stringify(target.frame_path ?? [])}) {
    scope = scope.document.querySelector(frame)?.contentWindow;
    if (!scope) { resolve(null); return; }
  }
  const selector = ${JSON.stringify(target.selector ?? '')};
  const expected = selector && scope.document.querySelector(selector);
  const stop = () => {
    scope.removeEventListener('click', click, true);
    clearTimeout(timer);
    delete globalThis.finishContact;
    resolve(null);
  };
  const click = event => {
    if (!event.isTrusted || event.detail < 1) return;
    const matched = !selector || (!!expected && event.composedPath().includes(expected));
    resolve({x:event.clientX,y:event.clientY,ordinal:event.detail,matched});
    stop();
  };
  const timer = setTimeout(stop, 30000);
  globalThis.finishContact = stop;
  scope.addEventListener('click', click, {capture:true, passive:true});
})`;

// An overloaded or remote debugging channel must not stall an action.
// A timed-out arm can finish its RPC but may no longer attach a listener.
export async function optionalInputObservation<T>(operation: (signal: AbortSignal) => Promise<T>): Promise<T | undefined> {
  const deadline = new AbortController();
  let timer: NodeJS.Timeout | undefined;
  try {
    return await Promise.race([
      operation(deadline.signal),
      new Promise<undefined>((resolve) => {
        timer = setTimeout(() => {
          deadline.abort();
          resolve(undefined);
        }, 50);
      }),
    ]);
  } catch {
    return undefined;
  } finally {
    clearTimeout(timer);
  }
}

type ObservedContact = Contact & { ordinal: number; matched: boolean };

async function armContact(page: Page, signal: AbortSignal, target: ContactTarget): Promise<(() => Promise<ObservedContact | undefined>) | undefined> {
  const cdp = await getCachedCDPSession(page);
  const { frameTree } = await cdp.send('Page.getFrameTree');
  const { executionContextId: contextId } = await cdp.send('Page.createIsolatedWorld', {
    frameId: frameTree.frame.id,
    worldName: contactWorld,
  });
  if (signal.aborted) return;
  let settled = false;
  // Start waiting before dispatch. A successful click can replace the
  // document immediately, before locator.click resolves.
  const contact = cdp
    .send('Runtime.evaluate', {
      expression: watchContact(target),
      contextId,
      awaitPromise: true,
      returnByValue: true,
    })
    .then(({ result }): ObservedContact | undefined => {
      const point = result.value as ObservedContact | undefined;
      if (point && Number.isSafeInteger(point.x) && Number.isSafeInteger(point.y)) {
        return point;
      }
      return undefined;
    })
    .catch(() => undefined)
    .finally(() => {
      settled = true;
    });
  return async (): Promise<ObservedContact | undefined> => {
    if (settled) return contact;
    await cdp
      .send('Runtime.evaluate', { contextId, expression: 'globalThis.finishContact?.()' })
      .catch(() => {});
    return contact;
  };
}

export async function clickWithContact(
  page: Page,
  click: () => Promise<void>,
  target: ContactTarget = {}
): Promise<ObservedContact | undefined> {
  const finish = await optionalInputObservation((signal) => armContact(page, signal, target));
  let at: ObservedContact | undefined;
  try {
    // Never put the action inside a telemetry retry or fallback.
    await click();
  } finally {
    if (finish) at = await optionalInputObservation(finish);
  }
  return at;
}

export async function clickWithPosition(page: Page, click: () => Promise<void>): Promise<Contact | undefined> {
  const at = await clickWithContact(page, click);
  return at && { x: at.x, y: at.y };
}

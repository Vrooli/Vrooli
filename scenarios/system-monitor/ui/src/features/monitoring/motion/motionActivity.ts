// Ambient motion can rest while the live SVG and numeric readings keep updating.
// Keep one timeout even during continuous pointer movement.
export function motionActivity(resume: () => void, rest: () => void) {
  const delay = 15_000;
  const events = ['pointermove', 'pointerdown', 'keydown', 'wheel', 'focus'] as const;
  let last = performance.now();
  let timer: number | undefined = window.setTimeout(check, delay);

  function check() {
    const remaining = delay - (performance.now() - last);
    if (remaining > 0) {
      timer = window.setTimeout(check, Math.ceil(remaining));
      return;
    }
    timer = undefined;
    rest();
  }

  function wake() {
    last = performance.now();
    if (timer !== undefined) return;
    timer = window.setTimeout(check, delay);
    resume();
  }

  for (const event of events) window.addEventListener(event, wake, { passive: true });
  return {
    wake,
    dispose() {
      window.clearTimeout(timer);
      for (const event of events) window.removeEventListener(event, wake);
    },
  };
}

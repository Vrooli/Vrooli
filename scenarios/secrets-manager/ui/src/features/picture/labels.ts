import type { World } from "./worlds";

// Measure once on resize. All coordinates are percentages of the square sky.
export function arrangeLabels(stage: HTMLElement, side: number, worlds: World[]) {
  const measure = (el: HTMLElement) => ({
    w: (50 * el.offsetWidth) / side,
    h: (50 * el.offsetHeight) / side,
  });
  const labels = Array.from(stage.querySelectorAll<HTMLElement>(".sky-label[data-kind]"), (el) => ({
    el,
    ...measure(el),
  }));
  const fixed = Array.from(stage.querySelectorAll<HTMLElement>(".sky-label.sun,.sky-label.train"), (el) => ({
    ...measure(el),
    x: 0,
    y: el.classList.contains("sun") ? -14 : 19,
  }));
  return (angle: number) => {
    if (!labels.length || !side) return;
    const c = Math.cos(angle),
      s = Math.sin(angle);
    const centers = worlds.map(({ x, y, r }) => ({
      x: (x - 50) * c - (y - 50) * s,
      y: (x - 50) * s + (y - 50) * c,
      w: r,
      h: r,
    }));
    const taken = [...fixed, ...centers, { x: 0, y: 0, w: 10, h: 10 }];
    labels.forEach(({ el, w, h }, i) => {
      const body = centers[i];
      if (!body) return;
      const { x, y } = body;
      const dy = body.h + h + 2,
        dx = body.w + w + 1;
      let best = Infinity,
        left = x,
        top = y;
      for (const [horizontal, vertical] of [
        [0, dy],
        [0, -dy],
        [-dx, 0],
        [dx, 0],
        [-w, dy],
        [w, dy],
        [-w, -dy],
        [w, -dy],
      ] as const) {
        const a = Math.max(w - 49, Math.min(49 - w, x + horizontal));
        const b = Math.max(h - 49, Math.min(49 - h, y + vertical));
        const overlap = taken.reduce(
          (sum, r) =>
            sum + Math.max(0, r.w + w + 1 - Math.abs(r.x - a)) * Math.max(0, r.h + h + 1 - Math.abs(r.y - b)),
          0,
        );
        if (overlap < best) {
          best = overlap;
          left = a;
          top = b;
        }
        if (best < 0.001) break;
      }
      taken.push({ x: left, y: top, w, h });
      el.style.setProperty("--dx", left - x + "cqi");
      el.style.setProperty("--dy", top - y + "cqi");
    });
  };
}

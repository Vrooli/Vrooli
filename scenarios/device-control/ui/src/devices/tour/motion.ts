// Small imperative motion helpers. Each one is a no-op when the visitor asked
// for reduced motion or the browser has no Web Animations support.
const OUT = "cubic-bezier(.32,.72,0,1)";

export function reduced(): boolean {
  return (
    document.documentElement.hasAttribute("data-reduce-motion") ||
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}
const still = (node: Element) => reduced() || typeof node.animate !== "function";

export const sleep = (ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms));

export function center(node: Element) {
  const box = node.getBoundingClientRect();
  return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
}

const at = (x: number, y: number, extra = "") => `translate(${x}px,${y}px) ${extra}`;

/** Carry a recorded step from the control that made it to its place in the list. */
export function fly(from: Element, to: Element) {
  if (still(from)) return;
  const chip = document.createElement("div");
  chip.className = "tour-chip";
  chip.setAttribute("aria-hidden", "true");
  const icon = to.querySelector("svg");
  if (icon) chip.append(icon.cloneNode(true));
  chip.append(to.getAttribute("data-label") ?? "");
  document.body.append(chip);
  const a = center(from);
  const b = to.getBoundingClientRect();
  const w = chip.offsetWidth;
  const h = chip.offsetHeight;
  const x0 = a.x - w / 2;
  const y0 = a.y - h / 2;
  const x1 = b.left + 6;
  const y1 = b.top + b.height / 2 - h / 2;
  const frames = [
    { transform: at(x0, y0, "scale(.5)"), opacity: 0 },
    { transform: at(x0, y0 - 14), opacity: 1, offset: 0.16 },
    { transform: at((x0 + x1) / 2, Math.min(y0, y1) - 46, "scale(1.05)"), opacity: 1, offset: 0.58 },
    { transform: at(x1, y1, "scale(.82)"), opacity: 0 },
  ];
  const done = () => chip.remove();
  chip.animate(frames, { duration: 680, easing: "cubic-bezier(.45,0,.2,1)" }).finished.then(done, done);
}

/** The pointer that performs steps for the visitor. */
export class Pointer {
  private x = 0;
  private y = 0;
  constructor(private readonly node: HTMLElement) {}

  private place() {
    this.node.style.transform = at(this.x, this.y);
    this.node.toggleAttribute("data-flip", this.x > window.innerWidth - 170);
  }
  show(point: { x: number; y: number }) {
    this.x = point.x;
    this.y = point.y;
    this.place();
    this.node.setAttribute("data-on", "");
  }
  hide() {
    this.node.removeAttribute("data-on");
  }
  async to(target: Element, ms: number) {
    const from = { x: this.x, y: this.y };
    const point = center(target);
    this.x = point.x - 4;
    this.y = point.y - 3;
    this.place();
    if (still(this.node)) return;
    const lift = Math.min(46, Math.hypot(this.x - from.x, this.y - from.y) * 0.16);
    const frames = [
      { transform: at(from.x, from.y) },
      { transform: at((from.x + this.x) / 2, (from.y + this.y) / 2 - lift), offset: 0.5 },
      { transform: at(this.x, this.y) },
    ];
    await this.node
      .animate(frames, { duration: ms, easing: "cubic-bezier(.6,.05,.25,1)" })
      .finished.catch(() => undefined);
  }
  async press(target: Element) {
    target.setAttribute("data-pressed", "");
    window.setTimeout(() => target.removeAttribute("data-pressed"), 190);
    if (still(this.node)) return;
    const ring = document.createElement("div");
    ring.className = "tour-ripple";
    ring.setAttribute("aria-hidden", "true");
    document.body.append(ring);
    const x = this.x + 4;
    const y = this.y + 3;
    const done = () => ring.remove();
    ring
      .animate(
        [
          { transform: at(x, y, "scale(.3)"), opacity: 1 },
          { transform: at(x, y, "scale(1.5)"), opacity: 0 },
        ],
        { duration: 520, easing: OUT },
      )
      .finished.then(done, done);
    await sleep(170);
  }
}

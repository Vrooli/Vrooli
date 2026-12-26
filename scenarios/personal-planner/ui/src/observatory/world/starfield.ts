/**
 * Procedural night sky: a deterministic star field with a soft Milky Way band.
 * A few bright stars twinkle. The same seed always draws the same sky, so the
 * stars do not jump between visits.
 */

/** Linear congruential generator: deterministic numbers in [0, 1). */
export function seededRandom(seed: number): () => number {
  let s = seed >>> 0;
  return () => {
    s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
    return s / 4294967296;
  };
}

type Star = { x: number; y: number; brightness: number; radius: number; color: string; phase: number; twinkles: boolean };

const STAR_COLORS = { warm: "#ffd9a8", cool: "#cfe0ff", neutral: "#f5eedf" } as const;

/** Stars per square pixel: the focus aperture is denser than the page sky. */
const DENSITY = { page: 2300, aperture: 900 } as const;

export type StarfieldKind = keyof typeof DENSITY;

function makeStars(width: number, height: number, kind: StarfieldKind): Star[] {
  const rand = seededRandom(kind === "aperture" ? 11 : 7);
  const count = Math.round((width * height) / DENSITY[kind]);
  const band = kind === "aperture" ? 1 : 0.78;
  const stars: Star[] = [];
  for (let i = 0; i < count; i++) {
    const brightness = Math.pow(rand(), 3);
    const x = rand() * width;
    const y = rand() * height * band;
    const color = rand() < 0.14 ? STAR_COLORS.warm : rand() < 0.22 ? STAR_COLORS.cool : STAR_COLORS.neutral;
    stars.push({ x, y, brightness, radius: 0.35 + brightness * 1.35, color, phase: rand() * 6.28, twinkles: brightness > 0.55 });
  }
  return stars;
}

function paintMilkyWay(width: number, height: number, dpr: number): HTMLCanvasElement {
  const haze = document.createElement("canvas");
  haze.width = width * dpr;
  haze.height = height * dpr;
  const ctx = haze.getContext("2d");
  if (!ctx) return haze;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const gradient = ctx.createLinearGradient(0, height, width, 0);
  gradient.addColorStop(0, "rgba(216,217,233,0)");
  gradient.addColorStop(0.35, "rgba(216,217,233,.08)");
  gradient.addColorStop(0.6, "rgba(215,225,238,.06)");
  gradient.addColorStop(1, "rgba(174,190,216,0)");
  ctx.filter = "blur(28px)";
  ctx.strokeStyle = gradient;
  ctx.lineWidth = Math.max(120, width * 0.12);
  ctx.beginPath();
  ctx.moveTo(-60, height * 0.98);
  ctx.bezierCurveTo(width * 0.25, height * 0.7, width * 0.6, height * 0.35, width + 80, -40);
  ctx.stroke();
  return haze;
}

/**
 * Sizes the canvas to its box and returns a painter for time `t` (ms).
 * Returns null when the canvas has no size yet.
 */
export function prepareStarfield(canvas: HTMLCanvasElement, kind: StarfieldKind): ((t: number) => void) | null {
  const box = canvas.getBoundingClientRect();
  if (!box.width) return null;
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  canvas.width = box.width * dpr;
  canvas.height = box.height * dpr;
  const ctx = canvas.getContext("2d");
  if (!ctx) return null;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const stars = makeStars(box.width, box.height, kind);
  const haze = paintMilkyWay(box.width, box.height, dpr);
  return (t: number) => {
    ctx.clearRect(0, 0, box.width, box.height);
    ctx.drawImage(haze, 0, 0, box.width, box.height);
    for (const s of stars) {
      const twinkle = s.twinkles ? 0.55 + 0.45 * Math.sin(t / 900 + s.phase) : 1;
      ctx.globalAlpha = (0.22 + s.brightness * 0.78) * twinkle;
      ctx.fillStyle = s.color;
      ctx.beginPath();
      ctx.arc(s.x, s.y, s.radius, 0, 6.283);
      ctx.fill();
      if (s.brightness > 0.8) {
        ctx.globalAlpha = 0.18 * twinkle;
        ctx.beginPath();
        ctx.arc(s.x, s.y, s.radius * 3.2, 0, 6.283);
        ctx.fill();
      }
    }
    ctx.globalAlpha = 1;
  };
}

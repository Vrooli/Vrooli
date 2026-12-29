/* Cepheus: the five bright stars, turned upright, one unit high. */
const STARS: [number, number][] = (() => {
  const s = ([[21.31, 62.6], [21.478, 70.6], [23.655, 77.6], [22.828, 66.2], [22.18, 58.2]] as const).map(
    ([h, d]): [number, number] => [-(h - 22.3) * 15 * Math.cos((d * Math.PI) / 180), -(d - 67)],
  );
  const m = [(s[0]![0] + s[4]![0]) / 2, (s[0]![1] + s[4]![1]) / 2];
  const a = -Math.PI / 2 - Math.atan2(s[2]![1] - m[1]!, s[2]![0] - m[0]!);
  const turned = s.map(([x, y]): [number, number] => [(x - m[0]!) * Math.cos(a) - (y - m[1]!) * Math.sin(a), (x - m[0]!) * Math.sin(a) + (y - m[1]!) * Math.cos(a)]);
  const h = Math.max(...turned.map((q) => -q[1]));
  return turned.map((q) => [q[0] / h, q[1] / h]);
})();

/** The constellation in canvas pixels, clear of the title on a phone. */
export function starsAt(width: number, height: number, apex?: number): [number, number][] {
  const narrow = width < 700;
  const size = height * (narrow ? 0.085 : 0.15);
  const x = width * (apex !== undefined ? 0.78 : narrow ? 0.74 : 0.47);
  const y = apex !== undefined ? Math.max(apex - 70, height * 0.36 + size) : height * (narrow ? 0.5 : 0.235);
  return STARS.map(([dx, dy]) => [x + dx * size, y + dy * size]);
}

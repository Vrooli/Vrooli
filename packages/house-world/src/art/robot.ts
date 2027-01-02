/** The residents. */
import { Geo, MAT, MOVE } from '../gl/geo.js';
import { tone } from '../color.js';
import { INK, LAMP, MINT, type Hat, type Pose } from './palette.js';

/* A resident. Same three body shapes, eyes, hats and poses as before. */
export
function robot(b: Geo, k: string, pose: Pose = 'stand', s = 1, shape = 0, eyes = 0, hat: Hat = 'mast', k2 = '#E8694F') {
  b.push().scale(s);
  const F = { mv: MOVE.bob }, f = (o = {}) => ({ ...F, ...o, free: 1 }), keep = b.keep;
  b.keep = 0;
  for (const x of [-4, 4]) {
    b.box(x - 2, 0, -2.500, 4, 6, 5.500, INK, { r: 1.200 });
  }
  b.blob(0, 13, 0, 9.500, 9, 7.500, k, f({ e: [.55, .3, .8][shape] }));
  b.disc(0, 13, 6.500, 2.200, 1.200, k2, F);
  const arm = (s1: number, to: [number, number, number]) => { b.rod([s1 * 8.500, 17, 0], to, 2.100, k, F); b.ball(...to, 2.700, '#F7F3FF', f()); };
  arm(-1, [-13, 7, 2]);
  if (pose === 'wave') {
    arm(1, [16, 29, 2]);
  }
  else if (pose === 'type') {
    arm(1, [13, 14, 10]);
  }
  else if (pose === 'hold') {
    arm(1, [12, 15, 9]);
    b.box(8, 17, 7, 11, 9, 8, k2, F);
  }
  else {
    arm(1, [13, 7, 2]);
  }
  b.blob(0, 32.500, 0, 13.500, 11.500, 11, '#F7F3FF', f({ e: [.55, .34, .75][shape], n: 18 }));
  b.blob(0, 32, 6.500, 10.500, 7.600, 5.200, INK, f({ e: .5, n: 16 }));
  for (const x of [-4.300, 4.300]) {
    eyes === 1 ? b.box(x - 1.600, 29.500, 11.200, 3.200, 5.500, 1.200, MINT, { ...F, m: MAT.glow, r: .4 }) : eyes === 2 ? (b.box(x - 3, 32, 11.200, 2.700, 1.800, 1.200, MINT, { ...F, m: MAT.glow, r: .3 }), b.box(x + .3, 32, 11.200, 2.700, 1.800, 1.200, MINT, { ...F, m: MAT.glow, r: .3 })) : b.ball(x, 32, 11.300, 2.100, MINT, f({ m: MAT.glow }));
  }
  const H: Record<Hat, () => void> = { mast() { b.cyl(0, 43, 0, .9, 5, INK, F); b.ball(0, 49.500, 0, 2.500, LAMP, f({ m: MAT.glow })); }, two() { for (const x of [-1, 1]) {
      b.rod([x * 5, 42, 0], [x * 9, 49, 0], .9, INK, F);
      b.ball(x * 9, 50, 0, 2.200, LAMP, f({ m: MAT.glow }));
    } }, chef() { b.cyl(0, 42, 0, 8, 7, '#FFFFFF', F); b.blob(0, 52, 0, 10, 6, 9, '#FFFFFF', f()); }, phones() { for (const x of [-1, 1]) {
      b.box(x * 14 - 2.500, 27, -5, 5, 12, 10, k2, { ...F, r: 2 });
    } let l = [-14, 37, 0]; for (let i = 1; i <= 8; i++) {
      const a = Math.PI - i / 8 * Math.PI, n = [Math.cos(a) * 14, 37 + Math.sin(a) * 10, 0];
      b.rod(l, n, 1.400, INK, F);
      l = n;
    } }, cap() { b.blob(0, 41, 0, 12, 6, 10.500, k2, f()); b.box(-8, 40.500, 8, 16, 1.800, 9, k2, { ...F, r: .8 }); }, hard() { b.blob(0, 41, 0, 13.500, 8, 12, '#FFCF70', f()); b.cyl(0, 40, 0, 15.500, 2, '#E4AE45', F); }, leaf() { b.cyl(0, 43, 0, .8, 5, INK, F); b.push().move(0, 48, 0); for (const x of [-1, 1]) {
      b.push().rz(-x * .8);
      b.blob(0, 6, 0, 3.500, 7, 1.500, '#57AD7F', f());
      b.pop();
    } b.pop(); }, bow() { for (const x of [-1, 1]) {
      b.blob(x * 6, 45, 2, 5.500, 4.500, 3, k2, f());
    } b.ball(0, 45, 3, 2.500, tone(k2, .8), f()); }, beret() { b.blob(1, 43, 0, 14, 4.500, 12, k2, f()); b.cyl(2, 46, 0, 1, 4, k2, F); }, visor() { b.box(-14, 40, -9, 28, 3.500, 19, '#2F7657', { ...F, r: 1.500 }); b.box(-11, 40, 9, 22, 1.500, 8, '#57AD7F', { ...F, r: .7 }); }, star() { b.cyl(0, 43, 0, .8, 4, INK, F); const p = []; for (let i = 0; i < 10; i++) {
      const a = Math.PI / 2 + i * Math.PI / 5, r = i % 2 ? 3.200 : 7;
      p.push([Math.cos(a) * r, 53 + Math.sin(a) * r]);
    } b.slab(p, -1.500, 3, LAMP, { ...F, m: MAT.glow }); } };
  H[hat]?.();
  b.keep = keep;
  b.pop();
}


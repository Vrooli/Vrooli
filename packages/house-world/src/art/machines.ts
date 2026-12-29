/** What stands in the cellar: one machine for each job, plus the keys and the toolbox. */
import { Geo, MAT } from '../gl/geo.js';
import { INK, LAMP, LIN, MINT, WOOD2 } from './palette.js';
import { KIT, LOGM, PUL, GLS, MET } from './props.js';

export const MACH: Record<string, (b: Geo, k: string, on: boolean) => void> = {
  keys(b) { b.box(0, 8, 0, 46, 54, 8, WOOD2, LOGM); for (let i = 0; i < 4; i++) {
    const x = 12 + (i % 2) * 22, y = 44 - (i > 1 ? 26 : 0), k = ['#E8694F', '#6FD0D6', '#C9BCE6', '#FFCF70'][i];
    b.disc(x, y, 8, 5, 2, k, MET);
    b.box(x - 1.200, y - 17, 8.500, 2.400, 13, 1.500, k, MET);
    b.box(x, y - 16, 8.500, 5, 2.300, 1.500, k, MET);
  } },
  tools(b) { b.box(0, 0, 0, 48, 26, 26, '#C94F38', { r: 2.500 }); b.box(-1, 24, -1, 50, 5, 28, '#8E3426', { r: 1.500 }); b.box(20, 17, 26, 9, 10, 2, LAMP, MET); b.rod([13, 29, 13], [13, 40, 13], 2, LIN); b.rod([35, 29, 13], [35, 40, 13], 2, LIN); b.rod([12, 40, 13], [36, 40, 13], 2.600, LIN); },
  store(b, k, on) { for (const [x, z, h] of [[14, 12, 44], [37, 6, 34], [34, 28, 24]] as const) {
    b.at(x, 0, z, (g: Geo) => { g.lathe([[11, 0], [13.500, h * .5], [11, h], [0, h]], 16, k, { m: MAT.plank }); for (const y of [h * .18, h * .8]) {
      g.at(0, y, 0, (q: Geo) => q.lathe([[12.900, 0], [12.900, 3]], 16, INK));
    } });
  } on && b.air.push(); },
  think(b, k, on) { b.box(0, 0, 0, 48, 54, 30, '#F1EEF8', { r: 6 }); b.box(6, 24, 29, 36, 22, 2, INK, { r: 1 }); for (const x of [17, 31]) {
    b.ball(x, 35, 31.500, 3.600, MINT, on ? PUL : {});
  } for (let i = 0; i < 4; i++) {
    b.box(7 + i * 9, 8, 29.500, 6, 9, 2, i % 2 ? k : LAMP, on ? PUL : {});
  } b.cyl(24, 54, 15, 1.500, 8, INK); b.ball(24, 64, 15, 3.500, LAMP, on ? PUL : {}); },
  speech(b, k, on) { b.cyl(24, 0, 16, 15, 4, INK); b.cyl(24, 4, 16, 2.500, 20, LIN); b.blob(24, 40, 16, 12, 18, 12, '#D9D3EA', MET); b.cyl(24, 32, 16, 12.600, 3, k); b.cyl(24, 40, 16, 12.600, 3, k, on ? PUL : {}); },
  make(b, k, on) { b.box(0, 0, 0, 50, 42, 30, k, { r: 4 }); b.disc(16, 20, 30, 11, 3, INK); b.disc(16, 20, 32, 6, 2, on ? '#FFB347' : '#5C5478', on ? { m: MAT.fire } : {}); b.box(32, 26, 30, 12, 5, 2, LIN); b.box(32, 14, 30, 12, 5, 2, LIN); b.cyl(38, 42, 14, 5, 24, INK); b.disc(38, 66, 10, 8, 8, LAMP, MET); },
  read(b, k, on) { b.box(6, 0, 4, 32, 50, 18, LIN, { r: 2 }); for (let i = 0; i < 4; i++) {
    b.box(11, 40 - i * 9, 21.500, [22, 18, 22, 12][i], 3, 1, k, { r: .3 });
  } b.at(38, 24, 28, (g: Geo) => { for (let i = 0; i < 12; i++) {
    const a = i / 12 * 6.283, c = (i + 1) / 12 * 6.283;
    g.rod([Math.cos(a) * 12, Math.sin(a) * 12, 0], [Math.cos(c) * 12, Math.sin(c) * 12, 0], 2.400, k);
  } g.disc(0, 0, -1, 11, 1, '#CDE8F2', GLS); g.rod([8, -9, 0], [16, -20, 0], 2.800, k); }); },
  link(b, k, on) { b.box(4, 0, 2, 42, 32, 26, k, { r: 4 }); b.disc(25, 15, 28, 7, 2, LAMP, on ? PUL : {}); b.cyl(25, 32, 14, 2, 18, LIN); for (const r of [10, 18]) {
    for (let i = 0; i < 7; i++) {
      const a = .5 + i * .306, c = a + .306;
      b.rod([25 + Math.cos(a) * r, 50 + Math.sin(a) * r, 14], [25 + Math.cos(c) * r, 50 + Math.sin(c) * r, 14], 1.700, LIN, on ? PUL : {});
    }
  } },
  whole(b, k, on) { KIT.crates(b, [k || '#8DB59B', '#E4AE45', '#E8694F'], () => 0); }
};


/** The names that hang on the picture. Names are only ever set as text, never as markup. */
import { COLUMN, FLOOR_HEIGHT, OWN_ROOMS } from '../layout.js';
import type { NoteSpec, View } from '../types.js';
import type { CellarItem } from './cellar.js';
import type { Isle } from './isles.js';
import { ANNEX, MANY, type Model } from './model.js';
import { isNarrow, nameRows } from './camera.js';

export interface Tag {
  key: string;
  text: string;
  /** House units, y down. */
  x: number;
  y: number;
  z: number;
  /** A second, smaller line of a `note`. */
  line?: string;
  /** `bubble` above a thing, `cap` under a room, `down` plain under a machine, `note` above one of
   * the computer's own places. */
  look: 'bubble' | 'cap' | 'down' | 'asleep' | 'note';
  /** For `down`: how many name heights lower it hangs, so neighbours do not collide. */
  row?: number;
}

/** Where a note points, or nothing when this house has no such place. The two rooms are a floor
 * apart so their labels do not meet. */
function place(m: Model, at: NoteSpec['at']): { x: number; y: number } | undefined {
  if (at === 'annex') return m.spec.annex ? { x: m.width + ANNEX.gap + ANNEX.width / 2, y: -126 } : undefined;
  const i = at === 'hall' ? 0 : 1;
  const room = OWN_ROOMS[i]!;
  return m.own.length ? { x: (room.column + room.width / 2) * COLUMN, y: -(i + 1) * FLOOR_HEIGHT + 18 } : undefined;
}

export function tagsFor(m: Model, view: View, hover: string, items: readonly CellarItem[], isles: readonly Isle[], canvasWidth: number): Tag[] {
  if (view.at === 'cellar') {
    if (view.whole) return [];
    const rows = nameRows(items.length, isNarrow(canvasWidth));
    return items.map((item, i) => ({
      key: item.id,
      text: item.parts.length > 1 ? `${item.label} ${item.parts.length}` : item.label,
      x: item.x + 24,
      y: 118,
      row: i % rows,
      z: -56,
      look: 'down',
    }));
  }
  if (view.at === 'street') {
    const home: Tag[] = m.spec.name ? [{ key: '~home', text: m.spec.name, x: m.width / 2, y: -(m.height + m.roof + 12), z: 0, look: 'bubble' }] : [];
    const others: Tag[] = isles
      .filter((q) => !q.fleet || hover === q.spec.id)
      .map((q) => ({
        key: q.spec.id,
        text: q.spec.name,
        x: q.x,
        y: -(q.y + q.rise * q.scale + 12),
        z: q.z,
        look: q.spec.glow === 'asleep' ? ('asleep' as const) : ('bubble' as const),
      }));
    return [...others, ...home];
  }
  if (m.spec.closed) return [];
  const notes: Tag[] = [];
  if (view.at === 'front' && !view.blueprint) {
    for (const note of m.spec.notes ?? []) {
      const at = place(m, note.at);
      if (at) notes.push({ key: `~${note.at}`, text: note.title, line: note.line, ...at, z: 0, look: 'note' });
    }
  }
  if (view.at === 'near') {
    return m.rooms.map((q) => ({ key: q.id, text: q.spec!.name, x: q.x + q.w / 2, y: q.y + FLOOR_HEIGHT - 30, z: 0, look: 'cap' }));
  }
  if (view.at === 'front' && m.rooms.length > MANY) {
    const q = m.rooms.find((r) => r.id === hover);
    if (q) return [...notes, { key: q.id, text: q.spec!.name, x: q.x + q.w / 2, y: q.y, z: 0, look: 'bubble' }];
  }
  return notes;
}

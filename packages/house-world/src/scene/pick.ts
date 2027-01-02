/** What lies under a point of the house. Used where the picture is straight on. */
import { FLOOR_HEIGHT } from '../layout.js';
import type { Pick } from '../types.js';
import type { SceneState } from './state.js';
import { reach } from './isles.js';

const inside = (x: number, y: number, bx: number, by: number, w: number, h: number): boolean => x >= bx && x < bx + w && y >= by && y < by + h;

export function pickAt(state: SceneState, x: number, y: number): Pick | null {
  const m = state.model;
  if (state.view.at === 'street') {
    for (const q of state.isles) {
      const cy = -q.y - q.floors * FLOOR_HEIGHT * 0.3 * q.scale;
      if (Math.hypot(x - q.x, y - cy) < q.reach * q.scale) return { kind: 'island', id: q.spec.id };
    }
    return Math.hypot(x - m.width / 2, y + m.height * 0.4) < reach(m.spec.world.house, m.width) ? { kind: 'home', id: '' } : null;
  }
  if (m.spec.balloon && Math.hypot(x - (m.width + 40), y + m.height + 110) < 75) return { kind: 'balloon', id: '' };
  if (state.view.at === 'cellar') {
    for (const item of state.items) {
      // A bay of several answers with its job; keys and toolbox with their own ids.
      if (inside(x, y, item.x - 4, FLOOR_HEIGHT - 70, 56, 100)) return { kind: 'part', id: item.parts.length === 1 ? item.parts[0]!.id : item.id };
    }
  }
  if (m.spec.closed) return null;
  const room = m.rooms.find((q) => inside(x, y, q.x, q.y, q.w, q.h));
  return room ? { kind: 'room', id: room.id } : null;
}

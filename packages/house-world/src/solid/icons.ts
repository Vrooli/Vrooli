/**
 * The apps' own pictures, on one sheet the graphics chip reads from. Only pictures from the
 * page itself are loaded (see safeIcon); a room without one wears its crest.
 */
import type { Renderer } from '../gl/renderer.js';
import { safeIcon } from '../icons.js';

const PER_ROW = 16;
const CELL = 128;
const SLOTS = PER_ROW * PER_ROW;

export interface IconSheet {
  /** The slot of this picture once it has arrived; `undefined` until then, or if there is none. */
  slot(url: string | undefined): number | undefined;
  /** Resolves when the picture has arrived or failed. */
  ready(url: string | undefined): Promise<void>;
  dispose(): void;
}

export function createIconSheet(R: Renderer, doc: Document, arrived: () => void): IconSheet {
  const slots = new Map<string, number>();
  const loads = new Map<string, Promise<void>>();
  let sheet: HTMLCanvasElement | null = null;
  let next = 0;
  let pending = 0;
  let gone = false;

  const load = (url: string): Promise<void> => {
    let made = loads.get(url);
    if (made) return made;
    made = new Promise<void>((done) => {
      const image = new (doc.defaultView as Window & typeof globalThis).Image();
      const settle = () => {
        pending--;
        if (!gone && !pending && sheet) {
          R.setIcons(sheet);
          arrived();
        }
        done();
      };
      image.onload = () => {
        if (!gone && next < SLOTS) {
          sheet ??= Object.assign(doc.createElement('canvas'), { width: PER_ROW * CELL, height: PER_ROW * CELL });
          sheet.getContext('2d')?.drawImage(image, (next % PER_ROW) * CELL + 2, Math.floor(next / PER_ROW) * CELL + 2, CELL - 4, CELL - 4);
          slots.set(url, next++);
        }
        settle();
      };
      image.onerror = settle;
      pending++;
      image.src = url;
    });
    loads.set(url, made);
    return made;
  };

  return {
    slot(url) {
      const safe = safeIcon(url);
      if (!safe) return undefined;
      void load(safe);
      return slots.get(safe);
    },
    ready(url) {
      const safe = safeIcon(url);
      return safe ? load(safe) : Promise.resolve();
    },
    dispose() {
      gone = true;
      slots.clear();
      loads.clear();
      sheet = null;
    },
  };
}

/** Everything a painter needs to draw one picture, and what it answers to. */
import type { Inset, Pick, Stats, ThumbSpec, View, World } from '../types.js';
import type { CellarItem } from './cellar.js';
import type { Isle } from './isles.js';
import type { Model } from './model.js';

export interface SceneState {
  model: Model;
  view: View;
  panel: Inset;
  items: CellarItem[];
  isles: Isle[];
  lit: ReadonlySet<string>;
  dimOthers: boolean;
  /** Id under the pointer, or ''. */
  hover: string;
  reduced: boolean;
  /** Canvas size in CSS pixels. */
  width: number;
  height: number;
  /** What the pointer added: turn and tilt in radians, and a magnification about a point. */
  turn: number;
  tilt: number;
  zoom: number;
  panX: number;
  panY: number;
}

export interface Painter {
  readonly kind: Stats['renderer'];
  show(state: SceneState): void;
  /** Where a point of the house lands on the canvas, in CSS pixels. */
  project(x: number, y: number, z: number): [number, number];
  pick(px: number, py: number): Pick | null;
  setRunning(running: boolean): void;
  /** The pointer's place over the canvas, -1 to 1 each way: the view leans with it. */
  lean(x: number, y: number): void;
  thumbnail(thumb: ThumbSpec, width: number, height: number): Promise<ImageBitmap | string>;
  picture(width: number, height: number): Promise<ImageBitmap | string>;
  send: World['send'];
  travel: World['travel'];
  celebrate(): void;
  stats(): Stats;
  dispose(): void;
}

/** What a painter tells the world about. */
export interface PainterHooks {
  /** The camera moved: hang the names again. */
  moved(): void;
  /** The painter can no longer draw: fall back. */
  lost(): void;
}

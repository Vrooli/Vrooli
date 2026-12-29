/**
 * The whole contract between the house and whoever draws it. Plain data goes in,
 * picks come out. The package knows no app and makes no request of its own.
 */

export type Light = 'night' | 'dusk' | 'day';

export type HouseId = 'town' | 'log' | 'tree' | 'castle' | 'burrow' | 'light' | 'rocket' | 'pagoda';
export type PlaceId = 'hills' | 'shore' | 'snow' | 'deep' | 'moon' | 'clouds' | 'blossom' | 'desk';

export type KindId =
  | 'workbench' | 'watch' | 'search' | 'books' | 'post' | 'paint' | 'film' | 'sound'
  | 'cook' | 'plan' | 'bank' | 'vault' | 'lab' | 'garden' | 'map' | 'press'
  | 'store' | 'wires' | 'engine' | 'shop' | 'crew' | 'play' | 'gadget' | 'study';

export type JobId = 'store' | 'think' | 'speech' | 'make' | 'read' | 'link' | 'whole';

/** How a room stands: lit, switching on, dimmed, or dark with a red frame. */
export type Glow = 'on' | 'starting' | 'asleep' | 'stopped';
export type PartGlow = 'awake' | 'asleep' | 'off' | 'trouble';

/** A full house, a row of rooms, a front door to a house elsewhere, or a workshop that lends its power. */
export type Shape = 'house' | 'cabin' | 'door' | 'shop';

export interface WorldChoice {
  house: HouseId;
  place: PlaceId;
  light: Light;
}

export interface RoomSpec {
  /** Stable key. The same id gets the same room on every computer. */
  id: string;
  /** Only ever drawn as text. */
  name: string;
  kind: KindId;
  glow: Glow;
  /** The kept place, as returned by {@link HousePlan}. Leave both out for a new room. */
  column?: number;
  floor?: number;
  /**
   * The app's own picture, hung on the wall. Only `data:`, `blob:` and same-origin
   * addresses are read; anything else gets the drawn crest.
   */
  iconUrl?: string;
}

/** An engine in the cellar. */
export interface PartSpec {
  id: string;
  name: string;
  job: JobId;
  glow: PartGlow;
  /** Room ids that use it. Pipes run to these when the part is looked at. */
  users: string[];
  /** The users that cannot work without it. Their pipes are amber, the rest green. */
  needs?: string[];
}

/** Another computer, drawn as its own island on the street. */
export interface IslandSpec {
  id: string;
  name: string;
  world: WorldChoice;
  glow: 'on' | 'asleep';
  rooms: number;
}

export interface HouseSize {
  columns: number;
  floors: number;
}

/** A small label on one of the computer's own places: the hall, your own room, the machine house. */
export interface NoteSpec {
  at: 'hall' | 'own' | 'annex';
  title: string;
  /** Left out on a narrow canvas. */
  line?: string;
}

export interface HouseSpec {
  /** What this computer is called, hung over the house on the street. Only ever drawn as text. */
  name?: string;
  shape: Shape;
  world: WorldChoice;
  rooms: RoomSpec[];
  parts: PartSpec[];
  islands?: IslandSpec[];
  /** The kept size of the house, from the last {@link HousePlan}. */
  size?: HouseSize;
  /** A room that is not here yet, drawn as an outline where it would go. */
  preview?: RoomSpec;
  /** The doors are shut: nothing inside is shown yet. */
  closed?: boolean;
  /** A balloon passes. Pressing it picks `balloon`. */
  balloon?: boolean;
  /** The constellation Cepheus stands in the night sky. */
  stars?: boolean;
  /** A small machine house stands beside the house: this computer's own works, found and counted. */
  annex?: boolean;
  /** Labels hung from the front. Only ever drawn as text, and hidden from screen readers: say the
   * same facts in the page. */
  notes?: NoteSpec[];
}

export type View =
  | { at: 'front'; blueprint?: boolean }
  | { at: 'room'; id: string }
  /** Close up on one part of a big house. Without an id, the ground floor by the door. */
  | { at: 'near'; id?: string }
  /** `part` is a part id, or a job id for a bay of several. `cut` shows its pipes dead, as when it is off. */
  /** `whole` steps back to the whole house with the cellar lit under it, and hangs no names. */
  | { at: 'cellar'; part?: string; cut?: boolean; whole?: boolean }
  | { at: 'street'; id?: string }
  /** The house builds itself; `progress` runs from 0 to 1. */
  | { at: 'rise'; progress: number };

export type PickKind = 'room' | 'part' | 'island' | 'home' | 'balloon';

export interface Pick {
  kind: PickKind;
  /** Room, part or island id. Empty for `home` and `balloon`. */
  id: string;
}

export interface PlannedRoom {
  id: string;
  column: number;
  floor: number;
  /** Width in columns, decided by the id alone. */
  width: number;
}

export interface HousePlan extends HouseSize {
  rooms: PlannedRoom[];
}

export type ThumbSpec =
  | { type: 'room'; room: { id: string; kind: KindId; iconUrl?: string } }
  | { type: 'world'; world: WorldChoice; shape?: Shape };

export interface Stats {
  renderer: 'solid' | 'flat';
  /** Pictures per second over the last moving second or two. 0 when nothing moves. */
  fps: number;
  /** Share of the screen's own resolution being drawn: 1 is full, lower is softer. */
  scale: number;
  width: number;
  height: number;
  triangles: number;
  rooms: number;
  islands: number;
  /** True once nothing is flying, growing or changing over. */
  still: boolean;
  view: View['at'];
}

/** Pixels of the canvas that the screen's own panels cover. */
export interface Inset {
  left: number;
  bottom: number;
  /** Where words standing in the sky end. A narrow canvas with no `bottom` assumes the middle. */
  top?: number;
}

export interface WorldOptions {
  onPick(pick: Pick): void;
  /** The pointer moved onto something, or off everything (`null`). */
  onHover?(pick: Pick | null): void;
  /** The places changed: keep them and pass them back next time. */
  onPlan?(plan: HousePlan): void;
  /** Stills instead of films. Follows the system setting when left out. */
  reducedMotion?: boolean;
  /** Never draw in three dimensions. */
  flat?: boolean;
  /** Permit CPU-rendered 3D for offline pictures. It can block the page for seconds per frame. */
  allowSoftware3D?: boolean;
  panel?: Inset;
  /** Words painted on the two fixed things in the cellar. Defaults: Keys, Toolbox. */
  labels?: { keys?: string; tools?: string };
}

export interface World {
  setHouse(house: HouseSpec): void;
  look(view: View): void;
  /** Gold frames round these rooms. With `dimOthers`, the rest go quiet. */
  highlight(ids: string[], options?: { dimOthers?: boolean }): void;
  setPanel(panel: Inset): void;
  setReducedMotion(reduced: boolean): void;
  /** An image data URL (PNG or SVG) or an ImageBitmap. */
  thumbnail(thumb: ThumbSpec, width: number, height: number): Promise<ImageBitmap | string>;
  plan(): HousePlan;
  stats(): Stats;
  /** A still of the house as it stands, without names. */
  picture(width: number, height: number): Promise<ImageBitmap | string>;
  /** A room flies over to another island. Resolves when it has landed. */
  send(roomId: string, islandId: string): Promise<void>;
  /** Fly to another island and stop over it. The caller then sets that computer's house. */
  travel(islandId: string): Promise<void>;
  /** Lanterns go up over the house, once. */
  celebrate(): void;
  dispose(): void;
}

import type {Preferences} from './preferences'
// Wire model for revisioned Atlas documents. IDs are opaque and stable across edits.
export type View = 'plan' | 'connect' | 'systems'
export type NodeKind = 'sector' | 'domain' | 'capability' | 'app'
export interface Tile {
  id: string; parent: string; name: string; kind: NodeKind; description?: string;
  color?: string; order?: number; archived?: boolean; aliases?: string[]; notes?: string;
  source?: string; locked?: boolean; generatedText?: string; generatedBy?: string; outcome?: string; excludes?: string; ref?: string; weight?: number; tags?: string[];
}
export interface SystemItem {
  id: string; name: string; kind: string; description?: string; url?: string;
  source: string; revision?: string; dependencies: string[]; planned?: boolean;
  manifest?: string; hasUi?: boolean; scanned?: boolean; missing?: boolean; warnings?: string[];
  imports?: string[]; declared?: string[]; tags?: string[];
  edges?: {to: string; kind: string; evidence?: string[]; required?: boolean; description?: string}[];
}
export interface Connection {
  id: string; target: string; system: string; relation: string; status: string;
  rationale: string; revision?: string; evidence?: string[]; [key: string]: unknown;
}
export interface Document {kind: string; id: string; data: unknown; revision?: number}
export type Change = Document & {remove?: boolean}
export interface World {id: string; name: string; revision: number; description?: string; documentCount?: number; sourceWorldId?: string; sourceRevision?: number; updatedAt?: string}
export type Metric = 'count'|'links'|'tam'|'earn'|'paid'|'pressure'|'time'|'gaps'|'contradictions'|'stale'|'importance'|'uncertainty'|'research'|'formal'
export interface Measure {value: number | null; label: string; detail?: string; color?: string}
export interface Place {view?: View; target?: string; system?: string; panel?: string; focus?: string; world?: string}
export interface Atlas {
  prefs: Preferences; updatePrefs: (patch: Partial<Preferences>) => void;
  world: World; worlds: World[]; docs: Document[]; tiles: Tile[]; systems: SystemItem[]; links: Connection[];
  warnings?: string[]; inventoryOpening?: boolean; sourceRevision?: string; observedAt?: string; source: string; refreshSource: () => Promise<void>;
  view: View; target: string; system: string; panel: string; focus: string;
  go: (place: Place, replace?: boolean) => void; back: () => void; forward: () => void;
  open: (panel: string, focus?: string) => void; close: () => void;
  commit: (message: string, changes: Change[]) => Promise<void>;
  canBack: boolean; canForward: boolean;
  undo: () => Promise<void>; redo: () => Promise<void>; canUndo: boolean; canRedo: boolean;
  refresh: () => Promise<void>; busy: boolean; notify: (text: string) => void; metric: Metric; setMetric: (metric: Metric) => void;
  measure: (id: string, metric?: Metric) => Measure;
  pinned: string[]; pin: (id:string) => void;
}
export const uid = () => crypto.randomUUID()

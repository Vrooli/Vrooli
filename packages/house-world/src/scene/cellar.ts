/** What stands in the cellar: keys, the toolbox, then engines, or one bay for each job once there are more than six. */
import { jobs } from '../catalog.js';
import { hash, pickOf } from '../hash.js';
import type { JobId, PartSpec } from '../types.js';

export interface CellarItem {
  /** A part id, a job id for a bay, or `~keys` / `~tools`. */
  id: string;
  machine: JobId | 'keys' | 'tools';
  label: string;
  colour: string;
  /** The parts standing in this place. */
  parts: PartSpec[];
  x: number;
}

export const KEYS = '~keys';
export const TOOLS = '~tools';
const ONE_EACH = 6;
const COLOURS = ['#6FB7D6', '#E8694F', '#E4AE45', '#57AD7F', '#E29A94', '#C9BCE6'];
const BAY_COLOURS: Record<JobId, string> = { store: '#E4AE45', think: '#C9BCE6', speech: '#6FB7D6', make: '#E8694F', read: '#57AD7F', link: '#E29A94', whole: '#8DB59B' };

export function cellarItems(parts: readonly PartSpec[], width: number, labels: { keys?: string; tools?: string } = {}): CellarItem[] {
  const items: Omit<CellarItem, 'x'>[] = [
    { id: KEYS, machine: 'keys', label: labels.keys ?? 'Keys', colour: '#C94F38', parts: [] },
    { id: TOOLS, machine: 'tools', label: labels.tools ?? 'Toolbox', colour: '#C94F38', parts: [] },
  ];
  if (parts.length <= ONE_EACH) {
    for (const p of parts) items.push({ id: p.id, machine: p.job, label: p.name, colour: pickOfHash(p.id), parts: [p] });
  } else {
    for (const job of jobs) {
      const here = parts.filter((p) => p.job === job.id);
      if (here.length) items.push({ id: job.id, machine: job.id, label: job.short, colour: BAY_COLOURS[job.id], parts: here });
    }
  }
  const gap = Math.min(110, (Math.min(width, 700) - 62) / Math.max(items.length - 1, 5));
  return items.map((item, i) => ({ ...item, x: 14 + i * gap }));
}

const pickOfHash = (id: string): string => pickOf(() => (hash(id) % COLOURS.length) / COLOURS.length, COLOURS);

/** The parts a cellar view is about: one part by its id, or a whole bay by its job. */
export function pipedParts(parts: readonly PartSpec[], id: string | undefined): PartSpec[] {
  if (id === undefined) return [];
  const one = parts.filter((p) => p.id === id);
  return one.length ? one : parts.filter((p) => p.job === id);
}

/** Where the pipe of a part starts. */
export const partX = (items: readonly CellarItem[], part: string): number =>
  (items.find((i) => i.id === part || i.parts.some((p) => p.id === part))?.x ?? 40) + 24;

/** Lit when something in it is working. Keys and toolbox always are. */
export const itemAwake = (item: CellarItem): boolean => !item.parts.length || item.parts.some((p) => p.glow === 'awake');
export const itemTrouble = (item: CellarItem): boolean => item.parts.some((p) => p.glow === 'trouble');

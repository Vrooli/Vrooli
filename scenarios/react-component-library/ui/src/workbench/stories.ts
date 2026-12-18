import type { ComponentStory } from "../api/components";

/**
 * A declared story, flattened out of a story-contract row. The harness selects
 * stories by their declared id (`primary`, `empty`, …), never by the contract
 * row's UUID. Keeping that distinction here is what makes the fixture iframe
 * resolve instead of 404.
 */
export interface WorkbenchStory {
  key: string;
  id: string;
  name: string;
  role: string;
  args: Record<string, unknown>;
  fieldsJson: string;
  version: string;
  sourcePath: string;
  contractId: string;
  description?: string;
  axis?: string;
  covers?: Record<string, unknown[]>;
  /** The read model's fingerprint of what this frame renders. */
  renderKey?: string;
  /** The story id this frame duplicates; absent when it is its own survivor. */
  duplicateOf?: string;
  specimen?: { module: string; export: string };
  /** Raw composition roles, used to distinguish harness/frame stories. */
  composition?: Record<string, unknown>;
  geometry?: {
    archetype?: string;
    width?: string;
    height?: string;
    minHeight?: string;
  };
  environment?: Record<string, string>;
  states?: string[];
}

function storyRecord(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined;
}

function storyString(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() ? value : undefined;
}

function storyGeometry(value: unknown): WorkbenchStory["geometry"] {
  const record = storyRecord(value);
  if (!record) return undefined;
  const geometry = {
    archetype: storyString(record.archetype),
    width: storyString(record.width),
    height: storyString(record.height),
    minHeight: storyString(record.minHeight),
  };
  return Object.values(geometry).some(Boolean) ? geometry : undefined;
}

function storySpecimen(value: unknown): WorkbenchStory["specimen"] {
  const record = storyRecord(value);
  if (!record) return undefined;
  const module = storyString(record.module);
  const exportName = storyString(record.export);
  return module && exportName ? { module, export: exportName } : undefined;
}

function storyCovers(value: unknown): Record<string, unknown[]> | undefined {
  const record = storyRecord(value);
  if (!record) return undefined;
  const covers: Record<string, unknown[]> = {};
  for (const [key, entry] of Object.entries(record)) {
    if (Array.isArray(entry)) covers[key] = entry;
  }
  return Object.keys(covers).length > 0 ? covers : undefined;
}

function storyEnvironment(value: unknown): Record<string, string> | undefined {
  const record = storyRecord(value);
  if (!record) return undefined;
  const environment: Record<string, string> = {};
  for (const [key, entry] of Object.entries(record)) {
    if (typeof entry === "string") environment[key] = entry;
  }
  return Object.keys(environment).length > 0 ? environment : undefined;
}

/** The stories one version declares, flattened across its contract rows. */
export function parseStories(
  rows: ComponentStory[],
  latestVersion: string,
  requestedVersion?: string,
): WorkbenchStory[] {
  const preferred = rows.filter((row) => row.version === (requestedVersion || latestVersion));
  const source =
    preferred.length > 0
      ? preferred
      : requestedVersion
        ? []
        : [...rows].sort((left, right) => right.version.localeCompare(left.version));
  const seen = new Set<string>();
  const stories: WorkbenchStory[] = [];
  for (const row of source) {
    let parsed: unknown;
    try {
      parsed = JSON.parse(row.storiesJson);
    } catch {
      continue;
    }
    if (!Array.isArray(parsed)) continue;
    for (const entry of parsed) {
      if (!entry || typeof entry !== "object") continue;
      const record = entry as Record<string, unknown>;
      const id = typeof record.id === "string" ? record.id : "";
      if (!id || seen.has(id)) continue;
      seen.add(id);
      const composition = storyRecord(record.composition);
      stories.push({
        key: `${row.version}:${id}`,
        id,
        name: typeof record.name === "string" && record.name ? record.name : id,
        role: typeof record.role === "string" ? record.role : "story",
        args:
          record.args && typeof record.args === "object" && !Array.isArray(record.args)
            ? (record.args as Record<string, unknown>)
            : {},
        fieldsJson: row.argsJson,
        version: row.version,
        sourcePath: row.sourcePath,
        contractId: row.id,
        description: storyString(record.description),
        axis: storyString(record.axis),
        covers: storyCovers(record.covers),
        renderKey: storyString(record.renderKey),
        duplicateOf: storyString(record.duplicateOf),
        specimen: storySpecimen(composition?.specimen),
        composition,
        geometry: storyGeometry(record.geometry),
        environment: storyEnvironment(record.environment),
        states: Array.isArray(record.states)
          ? record.states.filter((state): state is string => typeof state === "string")
          : undefined,
      });
    }
  }
  return stories;
}

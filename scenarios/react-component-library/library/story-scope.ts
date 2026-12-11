/**
 * Which versions the live story spec covers: the latest release and the open
 * draft of each asset, the versions a failure can still be fixed in. An earlier
 * release is immutable, so failing it is noise. This is the scope the story
 * gates use (`isAuthoredVersion` in api/internal/gates/version_helpers.go); both
 * are tested against one table, library/authored-version-cases.json. An asset
 * with no manifest (a support module) counts every version as authored.
 */
export interface ReleasePointers {
  latest?: string;
  draft?: string;
}

/** The manifest path and version folder of a `.../<asset>/versions/<version>/...` path. */
export function versionLocation(
  path: string,
): { manifest: string; version: string } | undefined {
  const match = /^(.*)\/versions\/([^/]+)\//.exec(path);
  if (!match) return undefined;
  const [, root, version] = match;
  if (root === undefined || version === undefined) return undefined;
  return { manifest: `${root}/component.json`, version };
}

export function isAuthoredVersion(
  path: string,
  manifests: Readonly<Record<string, ReleasePointers>>,
): boolean {
  const location = versionLocation(path);
  if (!location) return true;
  const pointers = manifests[location.manifest];
  if (!pointers) return true;
  // Compared exactly, as the gates do: a pointer with stray space names no folder.
  return [pointers.latest, pointers.draft].some(
    (version) =>
      typeof version === "string" &&
      version !== "" &&
      version === location.version,
  );
}

/**
 * Declarations about individual stories (this story is verified in a browser,
 * this one emits an advisory on purpose), keyed by version folder. Each carries
 * a reason, and none may outlive what it excuses.
 */
export type StoryDeclarations = Record<
  string,
  { reason: string; stories: string[] }
>;

const contractKeyOf = (contractPath: string) =>
  contractPath.replace(/^\.\//, "").replace(/\/story\.json$/, "");

export function isDeclared(
  declarations: StoryDeclarations,
  contractPath: string,
  storyId: unknown,
): boolean {
  return (
    declarations[contractKeyOf(contractPath)]?.stories.includes(
      String(storyId),
    ) ?? false
  );
}

/**
 * What is wrong with a declarations file: an entry for a version that is no
 * longer authored (delete it), a story that no longer exists, a missing reason.
 */
export function staleDeclarations(
  declarations: StoryDeclarations,
  contracts: Readonly<Record<string, { stories?: Array<{ id?: unknown }> }>>,
): string[] {
  return Object.entries(declarations).flatMap(([key, entry]) => {
    const contract = contracts[`./${key}/story.json`];
    if (!contract)
      return [`${key}: no longer an authored version, delete the entry`];
    const ids = (contract.stories ?? []).map((story) => story.id);
    return [
      ...(entry.reason.length > 40 ? [] : [`${key}: needs a reason`]),
      ...entry.stories
        .filter((id) => !ids.includes(id))
        .map((id) => `${key}: has no story ${id}`),
    ];
  });
}

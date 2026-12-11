// Path helpers for filesystem paths that arrive from the API.
//
// These paths are produced by the server in its *native* form, so the browser
// may receive either POSIX (`/home/me/docs`) or Windows (`C:\Users\me\docs`,
// `\\server\share\docs`) separators depending on where web-console runs. The
// UI therefore cannot assume "/" — every helper here detects the flavour from
// the path itself rather than from the client platform, which would be the
// wrong machine to ask.

/** Whether a path uses Windows separators or a drive/UNC prefix. */
export function isWindowsPath(path: string): boolean {
  if (path.startsWith("\\\\")) return true; // UNC share
  if (/^[A-Za-z]:[\\/]/.test(path)) return true; // drive letter
  return path.includes("\\") && !path.includes("/");
}

/** The separator that matches the path's own flavour. */
export function separatorFor(path: string): string {
  return isWindowsPath(path) ? "\\" : "/";
}

/**
 * Joins a child name onto a directory path, using the parent's separator and
 * without doubling one that is already there (e.g. at a root like "/" or
 * "C:\").
 */
export function joinPath(dir: string, name: string): string {
  if (!dir) return name;
  const sep = separatorFor(dir);
  return /[\\/]$/.test(dir) ? `${dir}${name}` : `${dir}${sep}${name}`;
}

/** The final segment of a path, or the path itself when it has no separator. */
export function basename(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, "");
  if (!trimmed) return path;
  const parts = trimmed.split(/[\\/]/);
  return parts[parts.length - 1] || trimmed;
}

/**
 * The parent directory of a path, or null when the path is a root (or relative
 * with no addressable ancestor). Built from pathCrumbs so it honours the path's
 * own POSIX/Windows/UNC flavour rather than assuming a separator.
 */
export function dirname(path: string): string | null {
  const crumbs = pathCrumbs(path);
  if (crumbs.length < 2) return null;
  return crumbs[crumbs.length - 2]?.path ?? null;
}

/** One clickable ancestor in a breadcrumb: what to show, and where it goes. */
export interface PathCrumb {
  label: string;
  path: string;
}

/**
 * A path split for a one-line display that keeps the file name visible.
 *
 * A long absolute path cannot be shown whole in a dock header. Truncating its
 * tail hides the file name (the part a person is actually looking for), and a
 * browser ellipsis in the middle is unavailable without measurement. This
 * returns the root, the last `depth` parent segments, and the name, so the
 * caller can render `prefix + parent + name` with only the parent allowed to
 * truncate. Anything above `depth` becomes a leading ellipsis.
 */
export interface PathTrail {
  /** Root plus an ellipsis when ancestors were dropped ("/…", "C:\\…"). */
  prefix: string;
  /** The retained parent segments, already joined with the path's separator. */
  parent: string;
  /** The final segment (file or folder name). */
  name: string;
}

export function pathTrail(path: string, depth = 2): PathTrail {
  const crumbs = pathCrumbs(path);
  if (crumbs.length === 0) return { prefix: "", parent: "", name: "" };
  const sep = separatorFor(path);
  const root = crumbs[0]?.label ?? "";
  // A relative path has one crumb whose label is the path itself.
  if (crumbs.length === 1) return { prefix: "", parent: "", name: crumbs[0]?.label ?? path };
  const segments = crumbs.slice(1).map((crumb) => crumb.label);
  const name = segments.at(-1) ?? path;
  const parents = segments.slice(0, -1);
  const rootPrefix = root.endsWith(sep) ? root : `${root}${sep}`;
  if (parents.length === 0) return { prefix: rootPrefix, parent: "", name };
  const kept = parents.slice(-Math.max(1, depth));
  const prefix = parents.length > kept.length ? `${rootPrefix}…${sep}` : rootPrefix;
  return { prefix, parent: kept.join(sep), name };
}

/**
 * Splits an absolute path into breadcrumb segments, each carrying the absolute
 * path it navigates to. The first crumb is the root ("/", "C:\", or the UNC
 * share); the last is the path itself.
 *
 * Returns a single crumb for a relative or empty path, since there is no
 * ancestor chain that can be addressed unambiguously.
 */
export function pathCrumbs(path: string): PathCrumb[] {
  if (!path) return [];

  const windows = isWindowsPath(path);
  const sep = windows ? "\\" : "/";

  if (windows) {
    if (path.startsWith("\\\\")) {
      // UNC: \\server\share\a\b — the share is the smallest addressable root.
      const rest = path.slice(2).split(/[\\/]+/).filter(Boolean);
      const [server, share, ...segments] = rest;
      if (!server || !share) return [{ label: path, path }];
      const root = `\\\\${server}\\${share}`;
      return accumulate(root, `\\\\${server}\\${share}`, segments, sep);
    }
    const match = /^([A-Za-z]:)[\\/]?(.*)$/.exec(path);
    if (!match) return [{ label: path, path }];
    const [, drive = "", rest = ""] = match;
    const segments = rest.split(/[\\/]+/).filter(Boolean);
    return accumulate(`${drive}\\`, `${drive}\\`, segments, sep);
  }

  if (!path.startsWith("/")) return [{ label: path, path }];
  const segments = path.split("/").filter(Boolean);
  return accumulate("/", "/", segments, sep);
}

// accumulate builds crumbs from a root plus the segments below it, keeping
// each crumb's path absolute so any of them can be navigated to directly.
function accumulate(rootLabel: string, rootPath: string, segments: string[], sep: string): PathCrumb[] {
  const crumbs: PathCrumb[] = [{ label: rootLabel, path: rootPath }];
  let current = rootPath;
  for (const segment of segments) {
    current = /[\\/]$/.test(current) ? `${current}${segment}` : `${current}${sep}${segment}`;
    crumbs.push({ label: segment, path: current });
  }
  return crumbs;
}

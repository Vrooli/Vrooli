import { photoLibraryClient as library } from "../api/photoLibrary";
import { explainError } from "../app/problems";
import { readLibrary } from "./data";

export type Entry = "folder" | "phone" | "takeout" | "immich";
export interface SourceRun {
  id: string;
  status: string;
  imported: number;
  skipped: number;
  excluded?: number;
  failed: number;
  pending?: number;
}
export interface Progress {
  done: number;
  total: number;
  skipped: number;
  failed: number;
}
type Planned = { file: File; relative: string; album: string; date: number };
type Failure = { item: Planned; error: unknown };
export type Upload = { folder: string; files: Planned[] };
export type Outcome = Progress & { missed: Failure[]; remaining: Upload };

function path(file: File) {
  return file.webkitRelativePath || file.name;
}

interface Sidecar {
  title?: string;
  photoTakenTime?: { timestamp: string };
  creationTime?: { timestamp: string };
}

async function sidecar(file?: File): Promise<Sidecar | undefined> {
  if (file && file.size < 2_000_000) {
    try {
      return JSON.parse(await file.text()) as Sidecar;
    } catch {
      // A broken sidecar still leaves the original and its embedded date.
    }
  }
}

// Takeout keys are full paths. A name may appear under several album titles.
// Each worker reads one file at a time and all pictures in a folder share its title.
export async function planFiles(input: File[], takeout: boolean, signal?: AbortSignal) {
  signal?.throwIfAborted();
  const metadata = new Map<string, File>();
  const albums = new Map<string, Promise<string>>();
  if (takeout) {
    for (const file of input) {
      if (/\.json$/i.test(file.name)) {
        const relative = path(file);
        metadata.set(relative.replace(/\.json$/i, ""), file);
      }
    }
  }
  function albumTitle(dir: string) {
    const parent = dir.split("/").pop() || "";
    const fallback = /^(Photos from \d{4}|Google Photos|Takeout)$/i.test(parent) ? "" : parent;
    const title =
      albums.get(dir) ??
      sidecar(metadata.get(dir + "/metadata")).then(
        (meta) => (typeof meta?.title === "string" && meta.title.trim()) || fallback,
      );
    albums.set(dir, title);
    return title;
  }
  const photos = input.filter(
    (f) =>
      /^(image|video)\//.test(f.type) ||
      /\.(jpe?g|heic|heif|avif|webp|png|tiff?|gif|bmp|mp4|webm|mov|dng|cr[23]|arw|nef)$/i.test(f.name),
  );
  const files: Planned[] = [];
  for (let i = 0; i < photos.length; i += 8) {
    signal?.throwIfAborted();
    const batch = await Promise.all(
      photos.slice(i, i + 8).map(async (file) => {
        const relative = path(file);
        const dir = relative.slice(0, Math.max(0, relative.lastIndexOf("/")));
        const album = takeout && dir ? await albumTitle(dir) : "";
        const meta = await sidecar(metadata.get(relative + ".supplemental-metadata") || metadata.get(relative));
        const seconds = Number(meta?.photoTakenTime?.timestamp ?? meta?.creationTime?.timestamp);
        const date = Number.isSafeInteger(seconds) && seconds > 0 && seconds < 253402300800 ? seconds * 1000 : 0;
        return { file, relative, album, date };
      }),
    );
    files.push(...batch);
  }
  signal?.throwIfAborted();
  return files.sort((a, b) => (b.date || b.file.lastModified) - (a.date || a.file.lastModified));
}

export async function prepareUpload(id: string, input: File[], entry: Entry, signal: AbortSignal): Promise<Upload> {
  const files = await planFiles(input, entry === "takeout", signal);
  if (!files.length) throw new Error("No photos or clips found in this selection.");
  const label = files[0]?.relative.split("/").slice(0, -1)[0] || "From this device";
  const existing = (await library.listFolders(id, "active", signal)).folders.find((f) => f.label === label);
  signal.throwIfAborted();
  const folder =
    existing ||
    (await library.saveSourceFolder(
      id,
      label,
      {
        recursive: true,
        max_depth: 0,
        preserve_hierarchy: true,
        suggest_categories_on_import: false,
        metadata_policy: "basic",
      },
      signal,
    ));
  return { folder: folder.id, files };
}

async function sendFile(id: string, folder: string, row: Planned, signal: AbortSignal) {
  if (row.file.size > 64 * 1024 ** 2) throw new Error("Choose a file of 64 MiB or less.");
  const form = new FormData();
  form.set("file", row.file, row.file.name);
  form.set("relative_path", row.relative);
  form.set("source_folder_id", folder);
  if (Number.isFinite(+new Date(row.file.lastModified)))
    form.set("source_modified_at", new Date(row.file.lastModified).toISOString());
  if (row.album) form.set("album", row.album);
  if (row.date) form.set("capture_time_utc", new Date(row.date).toISOString());
  const receipt = await readLibrary<{ duplicate: boolean } | null>(id, "/import", "POST", form, signal);
  if (typeof receipt?.duplicate !== "boolean") throw new Error("The library did not confirm this file.");
  return receipt.duplicate;
}

export async function uploadFiles(
  id: string,
  { folder, files }: Upload,
  update: (p: Progress) => void,
  signal: AbortSignal,
): Promise<Outcome> {
  // Keep only counts in progress events. Copying a growing list of failures
  // into every render makes a large, disconnected import quadratic.
  const state: Progress = { done: 0, total: files.length, skipped: 0, failed: 0 };
  const missed: Failure[] = [];
  const interrupted: Planned[] = [];
  let next = 0;
  let paused = false;
  const active = () => !signal.aborted && !paused;
  update({ ...state });
  async function run() {
    while (next < files.length && active()) {
      const item = files[next++];
      if (!item) break;
      try {
        if (await sendFile(id, folder, item, signal)) state.skipped++;
      } catch (error) {
        if (signal.aborted) {
          interrupted.push(item);
          return;
        }
        missed.push({ item, error });
        state.failed++;
        // A network outage or expired session affects every file in the batch.
        // Stop issuing requests. One unusable file still lets its neighbours through.
        if (
          ["connection", "access", "refused", "busy", "unavailable", "space", "timeout"].includes(
            explainError(error).kind,
          )
        )
          paused = true;
      }
      state.done++;
      if (state.done < 6 || state.done === state.total || state.done % 10 === 0) update({ ...state });
    }
  }
  await Promise.all([run(), run(), run()]);
  return {
    ...state,
    missed,
    remaining: { folder, files: [...missed.map((m) => m.item), ...interrupted, ...files.slice(next)] },
  };
}

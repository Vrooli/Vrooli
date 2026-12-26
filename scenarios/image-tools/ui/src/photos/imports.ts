import { photoLibraryClient as library } from "../api/photoLibrary";
import { readLibrary } from "./data";

export type Entry = "folder" | "phone" | "takeout" | "immich";
export interface SourceRun {
  id: string;
  status: string;
  imported: number;
  skipped: number;
  failed: number;
  error?: string;
}
export interface Progress {
  done: number;
  total: number;
  missed: string[];
  skipped: number;
}

function path(file: File) {
  return file.webkitRelativePath || file.name;
}

// Match Takeout metadata by full path. Two albums can contain a file of
// the same name, and the date on an unpacked archive is not the shot date.
export async function planFiles(input: File[], takeout: boolean, signal?: AbortSignal) {
  signal?.throwIfAborted();
  const metadata = new Map<string, File>();
  if (takeout)
    for (const file of input) {
      if (/\.json$/i.test(file.name))
        metadata.set(path(file).replace(/(?:\.supplemental-metadata)?\.json$/i, ""), file);
    }
  const photos = input.filter(
    (f) =>
      /^(image|video)\//.test(f.type) ||
      /\.(jpe?g|heic|heif|avif|webp|png|tiff?|gif|mp4|webm|mov|dng|cr[23]|arw|nef)$/i.test(f.name),
  );
  const files = [];
  // Each sidecar can be up to 2 MB. Bound both memory and open handles.
  for (let i = 0; i < photos.length; i += 8) {
    signal?.throwIfAborted();
    const batch = await Promise.all(
      photos.slice(i, i + 8).map(async (file) => {
        const relative = path(file);
        const parent = relative.split("/").slice(-2, -1)[0];
        const album =
          takeout && parent && !/^(Photos from \d{4}|Google Photos|Takeout)$/i.test(parent) ? parent : "";
        const meta = metadata.get(relative);
        let date = 0;
        if (meta && meta.size < 2_000_000) {
          try {
            const { photoTakenTime, creationTime } = JSON.parse(await meta.text()) as {
              photoTakenTime?: { timestamp: string };
              creationTime?: { timestamp: string };
            };
            const ms = Number(photoTakenTime?.timestamp ?? creationTime?.timestamp) * 1000;
            if (Number.isFinite(new Date(ms).getTime())) date = ms;
          } catch {
            /* The photo still has its own EXIF date. */
          }
        }
        return { file, relative, album, date };
      }),
    );
    files.push(...batch);
  }
  signal?.throwIfAborted();
  return files.sort((a, b) => (b.date || b.file.lastModified) - (a.date || a.file.lastModified));
}

export async function importFiles(
  id: string,
  input: File[],
  entry: Entry,
  update: (p: Progress) => void,
  signal: AbortSignal,
) {
  const files = await planFiles(input, entry === "takeout", signal);
  if (!files.length) throw new Error("No photos or clips found in this selection.");
  const label = files[0]?.relative.split("/").slice(0, -1)[0] || "From this device";
  const existing = (await library.listFolders(id)).folders.find((f) => f.label === label);
  signal.throwIfAborted();
  const folder =
    existing ||
    (await library.saveSourceFolder(id, label, {
      recursive: true,
      max_depth: 0,
      preserve_hierarchy: true,
      suggest_categories_on_import: false,
      metadata_policy: "basic",
    }));
  const state: Progress = { done: 0, total: files.length, missed: [], skipped: 0 };
  let next = 0;
  async function run() {
    while (next < files.length && !signal.aborted) {
      const row = files[next++];
      if (!row) break;
      const form = new FormData();
      form.set("file", row.file, row.file.name);
      form.set("relative_path", row.relative);
      form.set("source_folder_id", folder.id);
      form.set("source_modified_at", new Date(row.file.lastModified).toISOString());
      if (row.album) form.set("album", row.album);
      if (row.date) form.set("capture_time_utc", new Date(row.date).toISOString());
      try {
        const response = await readLibrary<{ duplicate: boolean }>(id, "/import", "POST", form, signal);
        if (response.duplicate) state.skipped++;
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") return;
        state.missed.push(row.relative + " — " + String(err));
      }
      state.done++;
      if (state.done < 6 || state.done === state.total || state.done % 10 === 0)
        update({ ...state, missed: [...state.missed] });
    }
  }
  await Promise.all([run(), run(), run()]);
  return state;
}

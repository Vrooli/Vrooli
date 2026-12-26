import { DICTATE_NOTES_KEY, usePersistentText } from "./studioState";

const legacyNotes = "audio-tools.studio.dictate.notes.v1";
const legacyPending = legacyNotes + ".pending";
type Draft = { notes: string; pending: string };

function parse(raw: string | null | undefined): Draft {
  if (!raw) return { notes: "", pending: "" };
  const value = JSON.parse(raw);
  if (typeof value?.notes !== "string" || typeof value.pending !== "string") throw new Error("Unreadable draft");
  return value;
}

function readDraft(raw: string | null) {
  if (raw !== null) {
    // Let the snapshot treat corrupt data as unavailable instead of overwriting it.
    if (!raw) throw new Error("Empty draft record");
    parse(raw);
    return raw;
  }
  const notes = localStorage.getItem(legacyNotes) ?? "";
  const pending = localStorage.getItem(legacyPending) ?? "";
  return notes || pending ? JSON.stringify({ notes, pending }) : null;
}

/** Commit insertion and removal of the pending transcript in one storage write. */
export function useDictationDraft() {
  const [raw, save, current, storage] = usePersistentText(DICTATE_NOTES_KEY, readDraft);
  const saved = parse(storage.saved);
  const draft = parse(raw);

  function commit(next: Draft | ((previous: Draft) => Draft), consume = false) {
    if (consume && storage.conflict) return false;
    const change = typeof next === "function"
      ? (previous: string) => JSON.stringify(next(parse(previous)))
      : JSON.stringify(next);
    const ok = save(change, consume && !!saved.pending);
    // Even an empty pair is authoritative after migration. Failed cleanup
    // must never cause the old pending text to be offered again.
    if (ok) {
      try {
        if (localStorage.getItem(DICTATE_NOTES_KEY) !== null) {
          if (localStorage.getItem(legacyNotes) !== null) localStorage.removeItem(legacyNotes);
          if (localStorage.getItem(legacyPending) !== null) localStorage.removeItem(legacyPending);
        }
      } catch { /* The next explicit edit retries cleanup. */ }
    }
    return ok;
  }

  return {
    ...draft, current, temporary: storage.temporary,
    saveNotes: (notes: string, consume = false) =>
      commit({ notes, pending: consume ? "" : draft.pending }, consume),
    setPending: (change: string | ((previous: string) => string)) =>
      typeof change === "function"
        ? commit(previous => ({ ...previous, pending: change(previous.pending) }))
        : commit({ ...draft, pending: change }),
  };
}

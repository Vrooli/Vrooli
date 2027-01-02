import { parseSpeakerPolicyCause, type RevisionWarnings } from "@vrooli/audio-capture-browser";
import { mergeWarnings, type SpeakerWarnings } from "../dictation-studio/speakerWarnings";
import { DICTATE_NOTES_KEY, usePersistentText } from "./studioState";

const legacyNotes = "audio-tools.studio.dictate.notes.v1";
const legacyPending = legacyNotes + ".pending";
export type ReviewWarnings = SpeakerWarnings & RevisionWarnings & { amplified?: true };
type Draft = { notes: string; pending: string } & ReviewWarnings;

const warningKeys = ["amplified", "unverified", "excluded", "changedNegation", "changedNumber"] as const;

// Only present flags are copied. Combining drafts must never erase a warning.
function warnings(draft: Draft): ReviewWarnings {
  const flags: ReviewWarnings = {};
  for (const key of warningKeys) {
    if (draft[key]) flags[key] = true;
  }
  if (draft.speakerCause) flags.speakerCause = draft.speakerCause;
  return flags;
}

function parse(raw: string | null | undefined): Draft {
  if (!raw) return { notes: "", pending: "" };
  const value: unknown = JSON.parse(raw);
  if (!value || typeof value !== "object" || !("notes" in value) || !("pending" in value)) throw new Error("Unreadable draft");
  if (typeof value.notes !== "string" || typeof value.pending !== "string") throw new Error("Unreadable draft");
  const draft: Draft = { notes: value.notes, pending: value.pending };
  for (const key of warningKeys) {
    if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
    if (Reflect.get(value, key) !== true) throw new Error("Unreadable review flag");
    draft[key] = true;
  }
  if (draft.excluded !== draft.unverified && "speakerCause" in value) {
    const cause = parseSpeakerPolicyCause(value.speakerCause);
    if (cause) draft.speakerCause = cause;
  }
  return draft;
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

// Only retire legacy text after the combined snapshot is durable.
function retireLegacyDraft() {
  try {
    if (localStorage.getItem(legacyNotes) !== null) localStorage.removeItem(legacyNotes);
    if (localStorage.getItem(legacyPending) !== null) localStorage.removeItem(legacyPending);
  } catch { /* The next successful write retries cleanup. */ }
}

/** Move a transcript between review and notes in one storage write. */
export function useDictationDraft() {
  const [raw, save, current, storage] = usePersistentText(DICTATE_NOTES_KEY, readDraft, retireLegacyDraft);
  const saved = parse(storage.saved);
  const draft = parse(raw);

  function commit(next: Draft | ((previous: Draft) => Draft), transfer = false) {
    if (transfer && storage.conflict) return false;
    const change = typeof next === "function"
      ? (previous: string) => JSON.stringify(next(parse(previous)))
      : JSON.stringify(next);
    // Moving a persisted transcript in either direction must survive reload.
    // A temporary correction may still have a saved original underneath.
    return save(change, transfer && (!!saved.pending || storage.saved === raw));
  }

  const flags = warnings(draft);
  return {
    notes: draft.notes, pending: draft.pending, flags, current, temporary: storage.temporary,
    saveNotes: (notes: string, pending = draft.pending, retained = flags) =>
      commit({ notes, pending, ...(pending || pending === draft.pending ? retained : {}) }, pending !== draft.pending),
    setPending: (change: string | ((previous: string) => string), added: ReviewWarnings = {}) =>
      typeof change === "function"
        ? commit(previous => ({
            notes: previous.notes, pending: change(previous.pending),
            ...mergeWarnings(previous.pending ? warnings(previous) : {}, added),
          }))
        : commit({ notes: draft.notes, pending: change, ...added }),
  };
}

import { applyDictationEdit, dictionaryPrompt, type DictationEdit } from "@vrooli/audio-capture-browser";
import { useCallback, useState } from "react";
import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";
import { dictionaryLimit, dictionaryTerms, mergeDictionary } from "./dictionary";

export const DICTIONARY_KEY = "audio-tools.dictation.dictionary.v1";
interface SavedDictionary { value: string; enabled: boolean }

function parse(raw: string | null | undefined): SavedDictionary | null {
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || !("value" in parsed) || !("enabled" in parsed)) return null;
    const { value, enabled } = parsed;
    if (typeof value !== "string" || typeof enabled !== "boolean" ||
        value.length > dictionaryLimit || /[^\P{Cc}\t\r\n]/u.test(value) || !dictionaryTerms(value).length) return null;
    return { value, enabled };
  } catch { return null; }
}

export function useDictationDictionary(storageKey = DICTIONARY_KEY) {
  const { raw, write, read } = useLocalSnapshot(storageKey);
  const saved = parse(raw);
  const [draft, setDraft] = useState<SavedDictionary | null>(null);
  const [failed, setFailed] = useState(false);
  const [source, setSource] = useState({ raw, storageKey });
  // Never reapply an older draft when a saved list changes in another tab.
  if (source.raw !== raw || source.storageKey !== storageKey) {
    setSource({ raw, storageKey });
    setDraft(null);
    setFailed(false);
  }
  const { value, enabled } = draft ?? saved ?? { value: "", enabled: true };
  const invalid = raw !== null && !saved;
  const change = useCallback((text: string) => setDraft({ value: text, enabled }), [enabled]);

  // Bind the read to the selected draft. A storage event may arrive after
  // the file has finished loading, so also compare storage before applying it.
  const importFile = useCallback(async (file: File, signal: AbortSignal) => {
    const merged = await mergeDictionary(value, file);
    if (signal.aborted) return;
    if (read() !== raw) {
      setFailed(true);
      return;
    }
    change(merged);
  }, [change, raw, read, value]);

  function persist(next: SavedDictionary | null, temporary: SavedDictionary | null = null) {
    try {
      const encoded = next && JSON.stringify(next);
      if (encoded && !parse(encoded)) throw new Error("invalid");
      write(encoded);
      setSource({ raw: encoded, storageKey });
      setDraft(temporary);
      setFailed(false);
      return true;
    } catch {
      setFailed(true);
      // A failed removal must not leave hints active on the next manual turn.
      if (next === null) setDraft({ value, enabled: false });
      return false;
    }
  }

  function activeTerms() {
    return enabled && read() === raw ? dictionaryTerms(value) : [];
  }

  return {
    value, enabled, change, activeTerms, importFile, storageKey,
    stored: Boolean(saved),
    dirty: saved ? saved.value !== value || saved.enabled !== enabled : !!value,
    unavailable: invalid,
    failed,
    save: () => { persist({ value, enabled }); },
    revert: () => { setDraft(null); setFailed(false); },
    // A single approval cannot persist other drafts or resurrect deleted
    // terms. Validate the new pair against both lists before offering it.
    spellingSaver(edit: DictationEdit) {
      if (invalid || !enabled || saved?.enabled === false || edit.rule !== "dictionary") return null;
      if (applyDictationEdit(edit.source, edit, dictionaryTerms(saved?.value ?? "")) !== null) return null;
      const pair = edit.before + " → " + edit.after;
      const append = (text: string) => dictionaryTerms(text).includes(pair) ? text : [text, pair].filter(Boolean).join("\n");
      const stored = append(saved?.value ?? "");
      const visible = append(value);
      for (const text of new Set([stored, visible])) {
        if (text.length > dictionaryLimit || !applyDictationEdit(edit.source, edit, dictionaryTerms(text))) return null;
      }
      return () => persist({ value: stored, enabled }, { value: visible, enabled });
    },
    canClear: Boolean(value) || typeof raw === "string",
    clear() {
      // Malformed storage is still a saved copy. Only an explicit clear may
      // remove it, using the same snapshot check as a normal write.
      if (typeof raw === "string") { persist(null); return; }
      setDraft(null);
      setFailed(false);
    },
    toggle(next: boolean) {
      const edited = { value, enabled: next };
      if (saved && persist({ ...saved, enabled: next }, edited)) return;
      setDraft(edited);
    },
    prompt(reviewPaths = false) {
      return dictionaryPrompt(activeTerms(), reviewPaths);
    },
  };
}

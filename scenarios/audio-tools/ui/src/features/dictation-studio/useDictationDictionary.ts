import { useCallback, useState } from "react";
import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";
import { dictionaryLimit, dictionaryTerms } from "./dictionary";

export const DICTIONARY_KEY = "audio-tools.dictation.dictionary.v1";
interface SavedDictionary { value: string; enabled: boolean }

function parse(raw: string | null | undefined): SavedDictionary | null {
  if (!raw) return null;
  try {
    const { value, enabled } = JSON.parse(raw);
    if (typeof value !== "string" || typeof enabled !== "boolean" ||
        value.length > dictionaryLimit || /[^\P{Cc}\t\r\n]/u.test(value) || !dictionaryTerms(value).length) return null;
    return { value, enabled };
  } catch { return null; }
}

export function useDictationDictionary() {
  const { raw, write, read } = useLocalSnapshot(DICTIONARY_KEY);
  const saved = parse(raw);
  const [draft, setDraft] = useState<SavedDictionary | null>(null);
  const [failed, setFailed] = useState(false);
  const [source, setSource] = useState(raw);
  // Never reapply an older draft when a saved list changes in another tab.
  if (source !== raw) {
    setSource(raw);
    setDraft(null);
    setFailed(false);
  }
  const { value, enabled } = draft ?? saved ?? { value: "", enabled: true };
  const invalid = raw !== null && !saved;
  const change = useCallback((text: string) => setDraft({ value: text, enabled }), [enabled]);

  function persist(next: SavedDictionary | null, temporary: SavedDictionary | null = null) {
    try {
      const encoded = next && JSON.stringify(next);
      if (encoded && !parse(encoded)) throw new Error("invalid");
      write(encoded);
      setSource(encoded);
      setDraft(temporary);
      setFailed(false);
    } catch {
      setFailed(true);
      if (temporary) setDraft(temporary);
    }
  }

  function activeTerms() {
    return enabled && read() === raw ? dictionaryTerms(value) : [];
  }

  return {
    value, enabled, change, activeTerms,
    stored: Boolean(saved),
    dirty: saved?.value !== value || saved.enabled !== enabled,
    unavailable: invalid,
    failed,
    save: () => persist({ value, enabled }),
    clear: () => saved ? persist(null) : setDraft(null),
    toggle(next: boolean) {
      const edited = { value, enabled: next };
      if (saved) persist({ ...saved, enabled: next }, edited);
      else setDraft(edited);
    },
    prompt() {
      const terms = activeTerms();
      return terms.length ? terms.join(", ") + "." : undefined;
    },
  };
}

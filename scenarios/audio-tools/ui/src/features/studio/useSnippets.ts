import { useEffect, useMemo, useRef, useState } from "react";
import { resolveSnippet, validateSnippets, type DictationSnippet } from "@vrooli/audio-capture-browser";
import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";

export const SNIPPETS_KEY = "audio-tools.studio.dictate.snippets.v1";

export function useSnippets() {
  const { raw, read, write } = useLocalSnapshot(SNIPPETS_KEY);
  const entries = useMemo(() => {
    try { return raw === undefined ? null : validateSnippets(raw === null ? [] : JSON.parse(raw)); }
    catch { return null; }
  }, [raw]);
  const [armed, setArmed] = useState(false);
  const turn = useRef<string | null>(null);
  useEffect(() => {
    turn.current = null;
    setArmed(false);
  }, [raw]);

  function save(next: readonly DictationSnippet[]) {
    if (!entries) throw new Error("storage");
    const clean = validateSnippets(next);
    write(clean.length ? JSON.stringify(clean) : null);
    turn.current = null;
    setArmed(false);
  }

  return {
    entries: entries ?? [], save, armed, setArmed, available: entries !== null,
    begin(wake: boolean) {
      turn.current = !wake && armed && entries ? raw ?? null : null;
      setArmed(false);
    },
    expand(text: string) {
      const expected = turn.current;
      turn.current = null;
      if (!entries || expected === null || read() !== expected || raw !== expected) return null;
      const expanded = resolveSnippet(text, entries, "expand");
      return expanded === text ? null : expanded;
    },
    cancel() { turn.current = null; },
  };
}

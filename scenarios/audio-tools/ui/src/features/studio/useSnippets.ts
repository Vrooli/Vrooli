import { useEffect, useMemo, useRef, useState } from "react";
import { resolveSnippet, validateSnippets, type DictationSnippet } from "@vrooli/audio-capture-browser";
import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";

export const SNIPPETS_KEY = "audio-tools.studio.dictate.snippets.v1";

function parse(raw: string | null | undefined) {
  try { return raw === undefined ? null : validateSnippets(raw === null ? [] : JSON.parse(raw)); }
  catch { return null; }
}

function matches(row: DictationSnippet, original: DictationSnippet) {
  return row.phrase === original.phrase && row.text === original.text;
}

export function useSnippets(storageKey = SNIPPETS_KEY) {
  const { raw, read, write } = useLocalSnapshot(storageKey);
  const entries = useMemo(() => parse(raw), [raw]);
  const [armed, setArmed] = useState(false);
  const turn = useRef<string | null>(null);
  useEffect(() => {
    turn.current = null;
    setArmed(false);
  }, [raw, storageKey]);

  // Apply the change to the latest library, never a captured array from render.
  async function save(additions: readonly DictationSnippet[], original: DictationSnippet | null = null) {
    if (!entries) throw new Error("storage");
    const commit = () => write(snapshot => {
      const latest = parse(snapshot);
      if (!latest) throw new Error("storage");
      const index = original ? latest.findIndex(row => matches(row, original)) : latest.length;
      if (index < 0) throw new Error("storage");
      const next = [...latest];
      next.splice(index, original ? 1 : 0, ...additions);
      const clean = validateSnippets(next);
      return clean.length ? JSON.stringify(clean) : null;
    });
    turn.current = null;
    setArmed(false);
    if (!("locks" in navigator)) return commit();

    // Navigation can discard a queued write before the lock is granted.
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    try {
      await navigator.locks.request(storageKey, commit);
    } finally {
      window.removeEventListener("beforeunload", warn);
    }
  }

  return {
    contains: (original: DictationSnippet) => read() === raw && !!entries?.some(row => matches(row, original)),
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

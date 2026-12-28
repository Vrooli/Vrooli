import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { applyDictationEdit, suggestDictationEdit, canRememberSpelling, createDraftSpellingMemory } from "@vrooli/audio-capture-browser";

// Each instance belongs only to this mounted editor. No identity is inferred
// from speech and nothing joins separate tabs or visits.
export const editorScope = { profile: "local", project: "dictate" } as const;
export type SessionMemory = ReturnType<typeof createDraftSpellingMemory>;

// A manually changed name is a candidate for explicit dictionary review,
// never a vote in the session's capitalization and spacing model.
function correctedName(source: string, corrected: string) {
  if (!corrected || source === corrected || corrected.length > 4096) return null;
  // Compare whole words at the first changed boundary. The dictionary
  // replay below must explain the entire change, including punctuation.
  let offset = 0;
  while (offset < source.length && source[offset] === corrected[offset]) offset++;
  while (offset > 0 && !/\s/.test(source.charAt(offset - 1))) offset--;
  const word = /^([\p{L}\p{M}’'-]{2,40})(?=[.,!?;:]?(?:\s|$))/u;
  const before = word.exec(source.slice(offset))?.[1];
  const after = word.exec(corrected.slice(offset))?.[1];
  if (!after) return null;
  const renamed = before && /^\p{Lu}/u.test(before) && /^\p{Lu}/u.test(after) &&
    before.toLowerCase() !== after.toLowerCase();
  const technical = /[a-z][A-Z]/.test(after) ? suggestDictationEdit(source, [after]) : null;
  const heard = technical?.rule === "dictionary" && technical.start === offset &&
    technical.before.replace(/ /g, "").toLowerCase() === after.toLowerCase()
    ? technical.before : renamed ? before : null;
  if (!heard) return null;
  const terms = [heard + " → " + after];
  const edit = suggestDictationEdit(source, terms);
  return edit?.rule === "dictionary" && applyDictationEdit(source, edit, terms) === corrected ? edit : null;
}

export function useSessionSpelling(notes: string, current: () => boolean) {
  const [memory, setMemory] = useState<SessionMemory | null>(null);
  const [example, setExample] = useState<{ text: string; turn: string; left: string; right: string } | null>(null);
  const sequence = useRef(0);
  const toggle = useCallback((enabled: boolean) => {
    memory?.close();
    setExample(null);
    setMemory(enabled ? createDraftSpellingMemory(editorScope) : null);
  }, [memory]);

  // A page in the back-forward cache can leave without unmounting React.
  // Revoke synchronously so even a pending approval becomes unusable.
  useLayoutEffect(() => {
    if (!memory) return;
    const leave = () => toggle(false);
    window.addEventListener("pagehide", leave);
    return () => {
      window.removeEventListener("pagehide", leave);
      memory.close();
    };
  }, [memory, toggle]);

  // Only the confirmed phrase enters memory. Both sides of the inserted
  // range must still match, including any spacing added by the editor.
  const corrected = example && notes.startsWith(example.left) && notes.endsWith(example.right)
    ? notes.slice(example.left.length, notes.length - example.right.length)
    : "";

  return {
    memory,
    nameEdit: memory && example ? correctedName(example.text, corrected) : null,
    saveName(save: () => boolean) {
      if (!memory || !example || !current() || !save()) return false;
      setExample(null);
      return true;
    },
    reset: useCallback(() => setExample(null), []),
    capture(text: string, { value, caret }: { value: string; caret: number }) {
      const start = caret - text.length;
      if (start < 0 || value.slice(start, caret) !== text || text.length > 4096) return;
      setExample({ text, turn: String(++sequence.current), left: value.slice(0, start), right: value.slice(caret) });
    },
    toggle,
    remember: memory && example && example.text !== corrected && canRememberSpelling(example.text, corrected) ? () => {
      if (!current()) return;
      if (memory.record({
        ...editorScope, turn: example.turn, source: "explicit-spelling",
        permitted: true, sensitive: false, before: example.text, after: corrected,
      })) setExample(null);
    } : null,
  };
}

import { useLayoutEffect, useRef, useState } from "react";
import { suggestDictationEdit, tidyHesitation, proposeSelectionEdit, type SelectionProposal, structureDictation, type DictationLayout, applyDictationEdit, type DictationEdit, insertTranscript, joinTranscriptText, type TranscriptTarget } from "@vrooli/audio-capture-browser";
import { useDictationDraft } from "./useDictationDraft";

export type RecordingMode = DictationLayout | "command";

type RecordingProposal = {
  target: TranscriptTarget;
  spoken: string;
  before: string;
  after: string;
  rule: "recording";
  edit: DictationEdit;
};

export function useDictationNotes(activeTerms: () => readonly string[] = () => []) {
  const { notes, pending, saveNotes, setPending, current, temporary } = useDictationDraft();
  // Selecting everything and deleting it is a normal intermediate edit.
  const [editingPending, setEditingPending] = useState(false);
  const discard = () => {
    setProposal(null);
    setEditingPending(false);
    setPending("");
  };
  const field = useRef<HTMLTextAreaElement>(null);
  const visited = useRef(false);
  const [candidate, setProposal] = useState<SelectionProposal | RecordingProposal | null>(null);
  // Only the original transcript persists. A changed dictionary invalidates
  // approval without losing the speech or silently choosing a new spelling.
  const proposal = candidate?.rule === "recording" && (pending !== candidate.spoken ||
    applyDictationEdit(pending, candidate.edit, activeTerms()) !== candidate.after) ? null : candidate;
  const turn = useRef<{ where: TranscriptTarget; mode: RecordingMode; terms: readonly string[] | null } | null>(null);
  const selection = useRef<[number, number] | null>(null);
  const [beforeFormat, setBeforeFormat] = useState<TranscriptTarget | null>(null);
  const [undo, setUndo] = useState<TranscriptTarget | null>(null);

  const expected = useRef(notes);
  function setNotes(text: string, consumePending = false) {
    if (!saveNotes(text, consumePending)) return false;
    expected.current = text;
    return true;
  }

  // A peer edit invalidates both the recording anchor and our undo history.
  useLayoutEffect(() => {
    if (expected.current === notes) return;
    expected.current = notes;
    turn.current = null;
    selection.current = null;
    setBeforeFormat(null);
    setUndo(null);
    setProposal(null);
  }, [notes]);

  const target = (append = false): TranscriptTarget => {
    const input = field.current;
    if (append || !input || !visited.current) return { value: notes, start: notes.length, end: notes.length };
    return { value: input.value, start: input.selectionStart, end: input.selectionEnd };
  };

  useLayoutEffect(() => {
    if (!selection.current || !field.current) return;
    field.current.setSelectionRange(...selection.current);
    visited.current = true;
    selection.current = null;
  }, [notes, undo, beforeFormat]);

  const insert = (where: TranscriptTarget, original: string, {
    tidy = false, literal = null, layout = "plain", consumePending = false,
  }: { tidy?: boolean; literal?: string | null; layout?: DictationLayout; consumePending?: boolean } = {}) => {
    const spoken = tidy ? original.slice(tidyHesitation(original)?.end ?? 0) : original;
    const text = literal ?? structureDictation(spoken, layout)?.after ?? spoken;
    const edit = insertTranscript(where, field.current?.value ?? notes, text, literal === null ? "dictation" : "literal");
    if (!edit || !setNotes(edit.value, consumePending)) return false;
    setProposal(null);
    selection.current = [edit.caret, edit.caret];
    const raw = literal !== null || text === original ? null : insertTranscript(where, where.value, original);
    setBeforeFormat(raw ? { value: raw.value, start: raw.caret, end: raw.caret } : null);
    setUndo(where);
    return true;
  };

  // Never consume a saved recording for a destination held only in memory.
  // If saving fails, leave the source and captured target intact for retry.
  function acceptRecording(where: TranscriptTarget, text: string) {
    if (!insert(where, text, { consumePending: true })) return false;
    setEditingPending(false);
    field.current?.focus({ preventScroll: true });
    return true;
  }

  return {
    notes, pending, proposal, temporary,
    cancelProposal: () => setProposal(null),
    applyProposal() {
      if (!proposal) return false;
      if (proposal.rule === "recording") {
        const checked = applyDictationEdit(pending, proposal.edit, activeTerms());
        return checked === proposal.after && acceptRecording(proposal.target, checked);
      }
      if (!insert(proposal.target, proposal.after, { literal: proposal.after })) return false;
      field.current?.focus({ preventScroll: true });
      return true;
    },
    keepOriginal() {
      return proposal?.rule === "recording" && acceptRecording(proposal.target, pending);
    },
    reviewOpen: proposal?.rule !== "recording" && (editingPending || pending.length > 0),
    editPending(text: string) {
      setProposal(null);
      setEditingPending(true);
      setPending(text);
    },
    fieldProps: {
      ref: field,
      onFocus: () => { visited.current = true; },
      onSelect: () => { visited.current = true; },
    },
    format(edit: DictationEdit, terms?: readonly string[]) {
      const where = target();
      const next = applyDictationEdit(where.value, edit, terms);
      if (next === null || !setNotes(next)) return false;
      const move = (offset: number) => offset <= edit.start ? offset
        : offset < edit.end ? edit.start + edit.after.length
        : offset + edit.after.length - edit.before.length;
      turn.current = null;
      selection.current = [move(where.start), move(where.end)];
      setBeforeFormat(previous => previous ?? where);
      field.current?.focus({ preventScroll: true });
      setProposal(null);
      return true;
    },
    replace(text: string) {
      setProposal(null);
      setBeforeFormat(null);
      turn.current = null;
      setUndo(null);
      setNotes(text);
    },
    begin(wake: boolean, mode: RecordingMode = "plain") {
      // Hands-free activation cannot authorize replacing a selected passage.
      setProposal(null);
      turn.current = { where: target(wake), mode: wake ? "plain" : mode, terms: wake ? null : activeTerms() };
    },
    insertSnippet(text: string) {
      turn.current = null;
      if (insert(target(), text, { literal: text })) field.current?.focus({ preventScroll: true });
    },
    deliver(text: string, tidy = false, snippet: string | null = null) {
      const active = current() ? turn.current : null;
      turn.current = null;
      if (!text.trim()) return;
      if (active?.mode === "command") {
        const edit = proposeSelectionEdit(active.where, text);
        if (edit && edit.target.value === (field.current?.value ?? notes)) {
          setProposal(edit);
          return;
        }
      } else if (active) {
        if (tidy && active.mode === "plain" && active.terms && snippet === null &&
            !pending && !editingPending && active.where.value === (field.current?.value ?? notes)) {
          const layout = structureDictation(text, "layout");
          const edit = layout?.rule === "en-list" ? layout : suggestDictationEdit(text, active.terms);
          const after = edit && applyDictationEdit(text, edit, activeTerms());
          if (edit && after && setPending(text)) {
            setProposal({ rule: "recording", target: active.where, spoken: text, before: text, after, edit });
            return;
          }
        }
        if (insert(active.where, text, { tidy, literal: snippet, layout: active.mode })) return;
      }
      setPending(previous => joinTranscriptText(previous, text));
    },
    review(text: string) {
      setProposal(null);
      turn.current = null;
      setPending(previous => joinTranscriptText(previous, text));
    },
    recover() {
      if (pending.trim()) acceptRecording(target(), pending);
    },
    discard,
    undoFormat: Boolean(beforeFormat),
    undo: (beforeFormat ?? undo) && (() => {
      const restore = beforeFormat ?? undo;
      if (!restore || !setNotes(restore.value)) return;
      field.current?.focus({ preventScroll: true });
      selection.current = [restore.start, restore.end];
      setProposal(null);
      turn.current = null;
      if (beforeFormat) setBeforeFormat(null);
      else setUndo(null);
    }),
  };
}

import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { dictatedPathChoices, isDirectDictatedPath, suggestDictationEdit, tidyHesitation, proposeSelectionEdit, type SelectionProposal, structureDictation, type DictationLayout, applyDictationEdit, type DictationEdit, insertTranscript, type TranscriptTarget } from "@vrooli/audio-capture-browser";
import { mergeWarnings } from "../dictation-studio/speakerWarnings";
import { useSessionSpelling, type SessionMemory } from "./useSessionSpelling";
import { useDictationDraft, type ReviewWarnings } from "./useDictationDraft";

export type RecordingMode = DictationLayout | "command" | "literal";

// This is a reason to review the complete transcript, never to delete a span.
function endsInCancellation(text: string) {
  // Recognition can join the cue to the previous word ("index.jscratch that").
  // Keep the end anchor so a following word or closing quote disambiguates it.
  return /scratch\s+that[.!?…]*$/i.test(text.trimEnd());
}

type ReviewSnapshot = { text: string; flags: ReviewWarnings };

type RecordingProposal = {
  target: TranscriptTarget;
  spoken: string;
  before: string;
  after: string;
  rule: "recording";
  edit: DictationEdit;
  choices: string[];
  learned?: SessionMemory;
};

// Only permit a direct dictionary entry that independently reproduces the
// edit. Arrow substitutions and single-word homophones still need review.
function automaticEdit(edit: DictationEdit, original: readonly string[], current: readonly string[]) {
  if (edit.rule === "en-list") return true;
  if (edit.rule !== "dictionary" || !original.includes(edit.after) || !current.includes(edit.after)) return false;
  const phrase = edit.after.includes(" ") && edit.before.toLowerCase() === edit.after.toLowerCase();
  return (phrase || isDirectDictatedPath(edit, original) && isDirectDictatedPath(edit, current)) && applyDictationEdit(edit.source, edit, [edit.after]) !== null;
}

export function useDictationNotes(activeTerms: () => readonly string[] = () => [], autoFormat = false, project = "", locale = "en") {
  const english = locale === "en" || locale.startsWith("en-");
  const { notes, pending, flags, saveNotes, setPending, current, temporary } = useDictationDraft();
  const spelling = useSessionSpelling(notes, current, project);
  const { reset: resetExample, toggle: toggleSpelling } = spelling;
  // Selecting everything and deleting it is a normal intermediate edit.
  const [editingPending, setEditingPending] = useState(false);
  // Keep one recovery snapshot in this editor only. A new review or take
  // retires it, so restoring never merges speech from unrelated recordings.
  const [discarded, setDiscarded] = useState<ReviewSnapshot | null>(null);
  useLayoutEffect(() => {
    if (pending) setDiscarded(null);
  }, [pending]);
  const discard = () => {
    if (!setPending("")) return;
    setDiscarded(pending.trim() ? { text: pending, flags } : null);
    setProposal(null);
    setEditingPending(false);
  };
  const field = useRef<HTMLTextAreaElement>(null);
  const visited = useRef(false);
  const [candidate, setProposal] = useState<SelectionProposal | RecordingProposal | null>(null);
  // Only the original transcript persists. A changed dictionary invalidates
  // approval without losing the speech or silently choosing a new spelling.
  function validRecording(recording: RecordingProposal) {
    // A peer can replace a transcript with identical words from a flagged turn.
    // Only review shows the speaker and amplification warnings.
    if (pending !== recording.spoken || Object.keys(flags).length) return false;
    const terms = activeTerms();
    if (recording.learned) {
      return recording.learned === spelling.memory &&
        recording.learned.approve(spelling.scope, pending, recording.edit, terms) === recording.after;
    }
    if (applyDictationEdit(pending, recording.edit, terms, locale, recording.target) !== recording.after) return false;
    const choices = dictatedPathChoices(recording.edit, terms);
    return choices.length === recording.choices.length && choices.every((choice, i) => choice === recording.choices[i]);
  }
  const proposal = candidate?.rule === "recording" && !validRecording(candidate) ? null : candidate;
  useLayoutEffect(() => {
    // Once withdrawn, an approval must not revive when a later snapshot matches.
    if (candidate && !proposal) setProposal(null);
  }, [candidate, proposal]);
  const turn = useRef<{ where: TranscriptTarget; memory: SessionMemory | null; mode: RecordingMode; tidy: boolean; automatic: boolean; terms: readonly string[] | null } | null>(null);
  useLayoutEffect(() => {
    if (!autoFormat && turn.current) turn.current.automatic = false;
  }, [autoFormat]);
  const selection = useRef<[number, number] | null>(null);
  // Review has its own undo target. Never rewind a later capture or a manual edit.
  const [reviewFormat, setReviewFormat] = useState<{ original: string; formatted: string } | null>(null);
  useLayoutEffect(() => {
    if (reviewFormat && pending !== reviewFormat.formatted) setReviewFormat(null);
  }, [pending, reviewFormat]);
  const [beforeFormat, setBeforeFormat] = useState<TranscriptTarget | null>(null);
  const [undo, setUndo] = useState<{ target: TranscriptTarget; recording?: ReviewSnapshot; original?: TranscriptTarget } | null>(null);

  // A project or language change revokes in-flight approval and examples.
  // The draft itself stays open, and late speech goes to review.
  const previous = useRef({ project, locale });
  useLayoutEffect(() => {
    if (project === previous.current.project && locale === previous.current.locale) return;
    previous.current = { project, locale };
    turn.current = null;
    setProposal(null);
    toggleSpelling(false);
  }, [project, locale, toggleSpelling]);

  const expected = useRef(notes);
  function setNotes(text: string, nextPending = pending, warning = flags) {
    if (!saveNotes(text, nextPending, warning)) return false;
    expected.current = text;
    return true;
  }

  // A peer edit invalidates both the recording anchor and our undo history.
  useLayoutEffect(() => {
    if (expected.current === notes) return;
    expected.current = notes;
    setDiscarded(null);
    resetExample();
    turn.current = null;
    selection.current = null;
    setBeforeFormat(null);
    setUndo(null);
    setProposal(null);
  }, [notes, resetExample]);

  const target = useCallback((append = false): TranscriptTarget => {
    const input = field.current;
    if (append || !input || !visited.current) return { value: notes, start: notes.length, end: notes.length };
    return { value: input.value, start: input.selectionStart, end: input.selectionEnd };
  }, [notes]);

  useLayoutEffect(() => {
    if (!selection.current || !field.current) return;
    field.current.setSelectionRange(...selection.current);
    visited.current = true;
    selection.current = null;
  }, [notes, undo, beforeFormat]);

  const reviewOpen = proposal?.rule !== "recording" && (editingPending || pending.length > 0);
  const [destination, setDestination] = useState<TranscriptTarget | null>(null);
  const syncDestination = useCallback(() => {
    const next = reviewOpen ? target() : null;
    setDestination(old => old?.start === next?.start && old?.end === next?.end && old?.value === next?.value ? old : next);
  }, [reviewOpen, target]);
  // Read selection after controlled value updates and undo restore the caret.
  useLayoutEffect(syncDestination, [syncDestination, undo, beforeFormat]);
  // React synthesizes onSelect from user input and can miss setSelectionRange.
  useLayoutEffect(() => {
    const input = field.current;
    if (!input || !reviewOpen) return;
    input.addEventListener("select", syncDestination);
    return () => input.removeEventListener("select", syncDestination);
  }, [reviewOpen, syncDestination]);
  const preview = reviewOpen && destination && notes ? reviewPreview(destination, notes, pending) : null;
  function visit() {
    visited.current = true;
    if (reviewOpen) syncDestination();
  }

  const insert = (where: TranscriptTarget, original: string, {
    tidy = false, literal = null, layout = "plain", source, formatted,
  }: { formatted?: string; tidy?: boolean; literal?: string | null; layout?: DictationLayout; source?: "review" | "proposal" } = {}) => {
    const spoken = tidy ? original.slice(tidyHesitation(original)?.end ?? 0) : original;
    const text = literal ?? formatted ?? structureDictation(spoken, layout)?.after ?? spoken;
    const edit = insertTranscript(where, field.current?.value ?? notes, text, literal !== null ? "literal" : source ? "review" : "dictation");
    if (!edit || !setNotes(edit.value, source ? "" : pending)) return false;
    setProposal(null);
    selection.current = [edit.caret, edit.caret];
    const words = source === "proposal" ? pending : source === "review" ? reviewFormat?.original ?? pending : original;
    const raw = text !== words && insertTranscript(where, where.value, words, source ? "review" : "dictation");
    const unformatted = raw ? { value: raw.value, start: raw.caret, end: raw.caret } : undefined;
    // Approved suggestions and spoken snippets retain a separate way to
    // recover the words. Their ordinary Undo still removes the insertion.
    const approved = source || literal !== null;
    setBeforeFormat(approved ? null : unformatted ?? null);
    setUndo({ target: where, original: approved ? unformatted : undefined,
      recording: source === "review" ? { text: pending, flags } : undefined });
    return { ...edit, text };
  };

  // Never consume a saved recording for a destination held only in memory.
  // If saving fails, leave the source and captured target intact for retry.
  function acceptRecording(where: TranscriptTarget, text: string, source: "review" | "proposal") {
    if (!insert(where, text, { source })) return false;
    setEditingPending(false);
    field.current?.focus({ preventScroll: true });
    return true;
  }

  function appendForReview(text: string, warnings?: ReviewWarnings) {
    // Rebase on the most recent draft, including whitespace the writer typed.
    setPending(value => {
      const end = value.length;
      return insertTranscript({ value, start: end, end }, value, text)?.value ?? value;
    }, warnings);
  }

  function restoreSelection(restore: TranscriptTarget, recording?: ReviewSnapshot) {
    const next = recording ? (pending ? recording.text + "\n" + pending : recording.text) : pending;
    if (!setNotes(restore.value, next, mergeWarnings(flags, recording?.flags ?? {}))) return false;
    resetExample();
    field.current?.focus({ preventScroll: true });
    selection.current = [restore.start, restore.end];
    setProposal(null);
    turn.current = null;
    return true;
  }

  return {
    notes, pending, flags, proposal, temporary, spelling,
    choosePath(text: string) {
      if (proposal?.rule !== "recording" || !proposal.choices.includes(text)) return false;
      return validRecording(proposal) && acceptRecording(proposal.target, text, "proposal");
    },
    cancellationReview: reviewOpen && endsInCancellation(pending),
    cancelProposal: () => setProposal(null),
    applyProposal: () => {
      if (!proposal) return false;
      if (proposal.rule === "recording") {
        if (proposal.choices.length) return false;
        return validRecording(proposal) && acceptRecording(proposal.target, proposal.after, "proposal");
      }
      if (!insert(proposal.target, proposal.after, { literal: proposal.after })) return false;
      field.current?.focus({ preventScroll: true });
      return true;
    },
    saveSpelling(save: () => boolean) {
      if (proposal?.rule !== "recording" || !proposal.learned || !current() || !validRecording(proposal)) return false;
      if (!save()) return false;
      // The saved dictionary now owns this suggestion. Insertion still
      // needs approval and revalidates the entry against the active list.
      setProposal({ ...proposal, learned: undefined });
      return true;
    },
    keepOriginal: () => {
      return proposal?.rule === "recording" && acceptRecording(proposal.target, pending, "proposal");
    },
    reviewOpen, preview,
    suggestCorrection() {
      const terms = activeTerms();
      if (!reviewOpen) return suggestDictationEdit(notes, terms, locale);
      return suggestDictationEdit(pending, terms, locale) ?? spelling.memory?.preview(spelling.scope, pending, terms);
    },
    formatReview(edit: DictationEdit) {
      if (!reviewOpen || !current()) return;
      const terms = activeTerms();
      const formatted = applyDictationEdit(pending, edit, terms, locale)
        ?? spelling.memory?.approve(spelling.scope, pending, edit, terms) ?? null;
      if (formatted !== null && setPending(formatted, flags)) {
        setReviewFormat({ original: reviewFormat?.original ?? pending, formatted });
      }
    },
    undoReviewFormat: reviewFormat && (() => {
      if (current() && pending === reviewFormat.formatted && setPending(reviewFormat.original, flags)) {
        setReviewFormat(null);
      }
    }),
    editPending(text: string) {
      setProposal(null);
      setEditingPending(true);
      setPending(text, flags);
    },
    fieldProps: {
      ref: field,
      onFocus: visit,
      onSelect: visit,
    },
    format(edit: DictationEdit, terms?: readonly string[]) {
      const where = target();
      const next = applyDictationEdit(where.value, edit, terms, locale);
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
      if (!text) resetExample();
      setProposal(null);
      setBeforeFormat(null);
      turn.current = null;
      setUndo(null);
      setNotes(text);
    },
    begin(wake: boolean, mode: RecordingMode = "plain", tidy = true) {
      setDiscarded(null);
      // Hands-free activation cannot authorize replacing a selected passage.
      setProposal(null);
      resetExample();
      turn.current = { memory: spelling.memory, where: target(wake), tidy, automatic: autoFormat, mode: wake ? "plain" : mode, terms: wake ? null : [...activeTerms()] };
    },
    insertSnippet: (text: string) => {
      resetExample();
      turn.current = null;
      if (insert(target(), text, { literal: text })) field.current?.focus({ preventScroll: true });
    },
    deliver(text: string, cleanup = false, snippet: string | null = null, currentSettings = true) {
      const active = current() ? turn.current : null;
      turn.current = null;
      if (!text.trim()) return;
      if (active?.mode === "literal") {
        if (insert(active.where, text)) return;
      } else if (active?.mode === "command") {
        const edit = proposeSelectionEdit(active.where, text);
        if (edit && edit.target.value === (field.current?.value ?? notes)) {
          setProposal(edit);
          return;
        }
      } else if (active) {
        const tidy = cleanup && active.tidy;
        let captureExample = false;
        if (tidy && active.terms && snippet === null && endsInCancellation(text)) {
          appendForReview(text);
          return;
        }
        if (active.mode === "message" && (pending || editingPending || endsInCancellation(text))) {
          appendForReview(text);
          return;
        }
        if ((active.mode === "message" || (tidy && active.mode === "plain")) && active.terms && snippet === null &&
            !pending && !editingPending && active.where.value === (field.current?.value ?? notes)) {
          const layout = english ? structureDictation(text, active.mode === "message" ? "message" : "layout") : null;
          const standard = layout?.rule === "en-list" || layout?.rule === "en-message" ? layout
            : tidy ? suggestDictationEdit(text, active.terms, locale, active.mode === "plain" ? active.where : undefined) : null;
          const terms = activeTerms();
          const session = active.memory === spelling.memory ? active.memory : null;
          // Explicitly confirmed examples take priority over nearby text.
          const example = (!standard || standard.rule === "context") && session?.preview(spelling.scope, text, active.terms);
          const edit = example || standard;
          const learned = example ? session ?? undefined : undefined;
          const after = edit && (learned ? learned.approve(spelling.scope, text, edit, terms) : applyDictationEdit(text, edit, terms, locale, active.where));
          if (currentSettings && !learned && active.automatic && edit && after && automaticEdit(edit, active.terms, terms) &&
              insert(active.where, text, { formatted: after })) return;
          if (edit && after && setPending(text)) {
            const choices = dictatedPathChoices(edit, active.terms);
            setProposal({ rule: "recording", target: active.where, spoken: text, before: text, after, edit, choices, learned });
            return;
          }
          captureExample = !!session && !edit && !tidyHesitation(text);
        }
        // Message punctuation always requires a preview. A failed preview
        // must never fall through to the automatic layout path.
        const inserted = insert(active.where, text, { tidy: english && tidy, literal: snippet, layout: active.mode === "message" ? "plain" : active.mode });
        if (inserted) {
          const structured = active.mode === "email" || active.mode === "layout";
          if (captureExample || (structured && tidy && active.terms && active.memory &&
              active.memory === spelling.memory && snippet === null && !pending && !editingPending)) {
            spelling.capture(inserted.text.trim(), inserted);
          }
          return;
        }
      }
      appendForReview(text);
    },
    review(text: string, warnings?: ReviewWarnings) {
      resetExample();
      setProposal(null);
      turn.current = null;
      appendForReview(text, warnings);
    },
    recover: () => {
      const where = target();
      if (destination && (destination.value !== where.value || destination.start !== where.start || destination.end !== where.end)) {
        syncDestination();
        return;
      }
      if (pending.trim()) acceptRecording(where, pending, "review");
    },
    discard,
    undoDiscard: discarded && !reviewOpen && !proposal ? () => {
      if (current() && setPending(discarded.text, discarded.flags)) setDiscarded(null);
    } : null,
    restoreWords: !beforeFormat && undo?.original ? () => {
      if (undo.original && restoreSelection(undo.original)) setUndo({ ...undo, original: undefined });
    } : null,
    undoFormat: Boolean(beforeFormat),
    undo: (beforeFormat ?? undo) && (() => {
      if (beforeFormat) {
        if (restoreSelection(beforeFormat)) setBeforeFormat(null);
      } else if (undo && restoreSelection(undo.target, undo.recording)) setUndo(null);
    }),
  };
}

// Use the exact delivery operation so punctuation and supplied spaces agree.
function reviewPreview(where: TranscriptTarget, notes: string, pending: string) {
  const edit = insertTranscript(where, notes, pending, "review");
  if (!edit) return null;
  const { start, end } = where;
  const left = Math.max(0, start - 70);
  const right = Math.min(notes.length, end + 70);
  return {
    left: (left ? "…" : "") + notes.slice(left, start),
    removed: notes.slice(start, end),
    inserted: edit.value.slice(start, edit.value.length - (notes.length - end)),
    right: notes.slice(end, right) + (right < notes.length ? "…" : ""),
  };
}

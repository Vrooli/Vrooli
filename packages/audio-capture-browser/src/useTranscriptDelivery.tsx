import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { insertTranscript, type TranscriptTarget } from "./transcriptBuffer";

interface Composer {
  field(): HTMLTextAreaElement | null;
  read(): string;
  write(value: string, caret: number): void;
  scope?: string | null;
  disabled?: boolean;
}

interface Anchor extends TranscriptTarget {
  field: HTMLTextAreaElement;
  direction: HTMLTextAreaElement["selectionDirection"];
}
interface Receipt {
  anchor: Anchor;
  expected: string;
  caret: number;
  transcript: string;
}
type Recovery = { text: string; uncertain: boolean };

function available(field: HTMLTextAreaElement | null): field is HTMLTextAreaElement {
  return !!field?.isConnected && !field.ownerDocument.hidden && !field.matches(":disabled") &&
    !field.readOnly && !field.closest('[hidden],[inert],[aria-hidden="true"]') &&
    (field.checkVisibility?.({ checkVisibilityCSS: true }) ?? true);
}

/** One volatile receipt per mounted draft. Only commit after a whole-turn
 * result. A failed readback can expose the transcript but can never replay it. */
export function useTranscriptDelivery(composer: Composer) {
  const current = useRef(composer);
  const visited = useRef<HTMLTextAreaElement | null>(null);
  const pending = useRef<Anchor | null | undefined>(undefined);
  const owned = useRef<Receipt>();
  const verifying = useRef<Receipt>();
  const restore = useRef<Receipt>();
  const [partial, setPartial] = useState("");
  const [recovery, setRecovery] = useState<Recovery>();
  const [canUndo, setCanUndo] = useState(false);

  const endTurn = useCallback(() => {
    pending.current = undefined;
    setPartial("");
  }, []);

  const forget = useCallback(() => {
    owned.current = undefined;
    setCanUndo(false);
  }, []);

  useLayoutEffect(() => {
    current.current = composer;
    const { field, read, disabled } = composer;
    const matches = (target: HTMLTextAreaElement, expected: string) =>
      !disabled && field() === target && available(target) && target.value === expected && read() === expected;
    const draft = pending.current;
    if (draft && !matches(draft.field, draft.value)) pending.current = null;
    const receipt = verifying.current;
    if (receipt) {
      verifying.current = undefined;
      if (matches(receipt.anchor.field, receipt.expected)) {
        receipt.anchor.field.setSelectionRange(receipt.caret, receipt.caret);
        owned.current = receipt;
        setRecovery(undefined);
        setCanUndo(true);
      } else {
        setRecovery({ text: receipt.transcript, uncertain: true });
      }
    }
    const previous = restore.current;
    restore.current = undefined;
    if (previous) {
      const { anchor } = previous;
      if (matches(anchor.field, anchor.value)) {
        anchor.field.setSelectionRange(anchor.start, anchor.end, anchor.direction);
      } else {
        setRecovery({ text: previous.transcript, uncertain: true });
      }
    }
    if (owned.current && !matches(owned.current.anchor.field, owned.current.expected)) forget();
  });

  useLayoutEffect(() => {
    endTurn();
    visited.current = null;
    forget();
    setRecovery(undefined);
    const edited = (event: Event) => {
      if (pending.current?.field === event.target) pending.current = null;
      if (owned.current?.anchor.field === event.target) forget();
    };
    const changed = (event: Event) => {
      if (event.target === current.current.field()) visited.current = current.current.field();
      if (!pending.current) return;
      const other = event.target instanceof Element && event.target !== pending.current.field &&
        event.target.matches('textarea,input,[contenteditable="true"],[role="textbox"]');
      if (other || document.hidden) pending.current = null;
    };
    document.addEventListener("input", edited, true);
    document.addEventListener("focusin", changed, true);
    document.addEventListener("visibilitychange", changed);
    return () => {
      pending.current = undefined;
      verifying.current = undefined;
      restore.current = undefined;
      document.removeEventListener("input", edited, true);
      document.removeEventListener("focusin", changed, true);
      document.removeEventListener("visibilitychange", changed);
    };
  }, [composer.scope, endTurn, forget]);

  const start = useCallback(() => {
    const { field, read, disabled } = current.current;
    const el = field();
    setPartial("");
    pending.current = null;
    if (disabled || !available(el) || read() !== el.value) return;
    // Browsers can report a zero caret for a restored, never-focused draft.
    const append = el.selectionEnd === 0 && visited.current !== el && el.ownerDocument.activeElement !== el;
    const start = append ? el.value.length : el.selectionStart;
    const end = append ? start : el.selectionEnd;
    pending.current = { field: el, value: el.value, start, end, direction: el.selectionDirection };
  }, []);

  const finish = useCallback((text: string, mode: "review" | "dictation" = "dictation") => {
    const target = pending.current;
    endTurn();
    if (target === undefined || !text.trim()) return false;
    const { field, read, write, disabled } = current.current;
    const edit = target && !disabled && target.field === field() && available(target.field) &&
      target.field.value === target.value && insertTranscript(target, read(), text, mode);
    if (!target || !edit || (target.field.maxLength >= 0 && edit.value.length > target.field.maxLength)) {
      setRecovery({ text, uncertain: false });
      return false;
    }
    if (edit.value === target.value) return true;
    forget();
    const receipt = { anchor: target, transcript: text, expected: edit.value, caret: edit.caret };
    verifying.current = receipt;
    // Mark the attempt before handing it to either a controlled or an
    // imperative owner. Layout readback, not callback return, confirms it.
    setRecovery({ text, uncertain: true });
    try { write(edit.value, edit.caret); } catch { /* The field may already contain the edit. */ }
    return true;
  }, [endTurn, forget]);

  const undo = useCallback(() => {
    const receipt = owned.current;
    if (!receipt) return;
    forget();
    const { field, read, write, disabled } = current.current;
    const { anchor, expected } = receipt;
    if (disabled || field() !== anchor.field || !available(anchor.field) ||
        anchor.field.value !== expected || read() !== expected) return;
    restore.current = receipt;
    try { write(anchor.value, anchor.end); } catch { /* Verify the field, even after an interrupted undo. */ }
  }, [forget]);

  const anchor = pending.current;
  const edit = anchor && partial && insertTranscript(anchor, anchor.value, partial);
  const preview = anchor && edit ? {
    anchor,
    middle: edit.value.slice(anchor.start, edit.value.length - (anchor.value.length - anchor.end)),
  } : null;

  return { start, finish, endTurn, preview, setPartial, undo, canUndo,
    recovery, dismiss: () => setRecovery(undefined) };
}

export function TranscriptDeliveryStatus({ delivery, labels }: {
  delivery: ReturnType<typeof useTranscriptDelivery>;
  labels: { undo: string; changed: string; uncertain: string; dismiss: string };
}) {
  const { recovery, canUndo, undo, dismiss } = delivery;
  if (recovery) return (
    <div role="status" className="space-y-1 p-2 text-sm">
      <span>{recovery.uncertain ? labels.uncertain : labels.changed}</span>
      <pre dir="auto" className="max-h-32 select-text overflow-auto whitespace-pre-wrap break-words">{recovery.text}</pre>
      <button type="button" className="underline" onClick={dismiss}>{labels.dismiss}</button>
    </div>
  );
  return canUndo ? <button type="button" className="p-2 text-sm underline" onClick={undo}>{labels.undo}</button> : null;
}

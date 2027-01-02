import { ArrowUp, FileText, Paperclip, RotateCw, SquareDashedMousePointer, X } from "lucide-react";
import { forwardRef, useEffect, useId, useImperativeHandle, useLayoutEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";

import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

import { StudioRequestError, uploadAttachment, type Finding, type FindingInput, type QualityConfig } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useCreateFinding } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { formatBytes } from "../../lib/bookFormat";
import { ratingAspects } from "./aspects";
import type { Leaf } from "./leaves";
import { MarkThumb } from "./MarkThumb";
import { dataUrlToBlob } from "./marks";
import { RatingsPanel } from "./RatingsPanel";
import type { ReferenceRating } from "./reference";
import { useReviewSession } from "./session";

export interface ComposerHandle { focus: () => void }

interface ComposerProps {
  config: QualityConfig;
  leaves: readonly Leaf[];
  /** "The Very Best Puddle v0.1.0": where the message will be saved. */
  savedTo: string;
  /** What each aspect scored on the earlier version, shown on the rating sliders. */
  reference?: Readonly<Record<string, ReferenceRating>>;
  onSent?: (finding: Finding) => void;
}

function coarsePointer(): boolean {
  return typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;
}

/**
 * Feedback is a text box. A verdict, ratings, marks on the book and files
 * can ride along on the same message, and any one of them is enough to send.
 * What is attached shows above the box; nothing else is asked for.
 */
export const Composer = forwardRef<ComposerHandle, ComposerProps>(function Composer({ config, leaves, savedTo, reference, onSent }, ref) {
  const { t } = useTranslation();
  const session = useReviewSession();
  const { draft } = session;
  const create = useCreateFinding();
  const form = useRef<HTMLFormElement>(null);
  const text = useRef<HTMLTextAreaElement>(null);
  const picker = useRef<HTMLInputElement>(null);
  const ratingsId = useId();
  const [ratingsOpen, setRatingsOpen] = useState(false);
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState<{ reason: string } | null>(null);
  const [sent, setSent] = useState<Finding | null>(null);
  const [dropping, setDropping] = useState(false);

  useImperativeHandle(ref, () => ({ focus: () => { text.current?.focus(); } }), []);

  useLayoutEffect(() => {
    const element = text.current;
    if (!element) return;
    element.style.height = "auto";
    element.style.height = `${String(element.scrollHeight)}px`;
  }, [draft.text]);

  const aspects = ratingAspects(config, t(strings.feedback.overall));
  const ratedCount = Object.keys(draft.ratings).length;
  const verdict = config.decisions.find((item) => item.id === draft.decision);
  const flagDecisions = config.auto_flag?.flag_decisions ?? [];
  const spreads = Boolean(config.auto_flag?.enabled) && draft.decision !== null && flagDecisions.includes(draft.decision);
  const canSend = session.hasContent && !session.uploading && !sending;

  async function send() {
    if (!canSend) return;
    setSending(true);
    setFailure(null);
    setSent(null);
    try {
      // Each mark's picture goes up first so the stored message can show what was marked. A failed picture never blocks the words.
      const crops = await Promise.all(draft.marks.map(async (item, index) => {
        if (item.cropId) return item.cropId;
        const blob = item.thumb ? dataUrlToBlob(item.thumb) : null;
        if (!blob) return null;
        try {
          const stored = await uploadAttachment(session.editionId, blob, `mark-${String(index + 1)}.jpg`);
          session.setMarkCrop(item.key, stored.id);
          return stored.id;
        } catch {
          return null;
        }
      }));
      const statement = draft.text.trim();
      const attachments = draft.files.flatMap((file) => (file.status === "ready" && file.attachment ? [file.attachment.id] : []));
      const input: FindingInput = {
        edition_id: session.editionId,
        ...(statement ? { statement } : {}),
        ...(draft.decision ? { decision: draft.decision } : {}),
        ...(ratedCount > 0 ? { ratings: draft.ratings } : {}),
        ...(draft.marks.length > 0 ? { marks: draft.marks.map((item, index) => ({ ...item.mark, ...(crops[index] ? { crop_attachment_id: crops[index] } : {}) })) } : {}),
        ...(attachments.length > 0 ? { attachments } : {}),
      };
      const finding = await create.mutateAsync(input);
      session.reset();
      session.setMarking(false);
      setRatingsOpen(false);
      setSent(finding);
      onSent?.(finding);
    } catch (error) {
      setFailure({ reason: error instanceof StudioRequestError ? error.reason : "" });
    } finally {
      setSending(false);
    }
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
    // With a keyboard, Enter sends and Shift+Enter breaks the line. On a touch keyboard Enter breaks the line and the button sends.
    const modified = event.metaKey || event.ctrlKey;
    if (event.shiftKey || event.altKey || (coarsePointer() && !modified)) return;
    event.preventDefault();
    void send();
  }
  function onPaste(event: ClipboardEvent<HTMLTextAreaElement>) {
    if (event.clipboardData.files.length === 0) return;
    event.preventDefault();
    session.addFiles(Array.from(event.clipboardData.files));
  }

  // Files dropped anywhere on the composer are attached. The listeners are native because the form itself is not a control.
  const { addFiles } = session;
  useEffect(() => {
    const element = form.current;
    if (!element) return undefined;
    const carriesFiles = (event: DragEvent) => Array.from(event.dataTransfer?.types ?? []).includes("Files");
    const onDragOver = (event: DragEvent) => { if (carriesFiles(event)) { event.preventDefault(); setDropping(true); } };
    const onDragLeave = (event: DragEvent) => { if (!(event.relatedTarget instanceof Node) || !element.contains(event.relatedTarget)) setDropping(false); };
    const onDrop = (event: DragEvent) => {
      if (!event.dataTransfer || event.dataTransfer.files.length === 0) return;
      event.preventDefault();
      setDropping(false);
      addFiles(Array.from(event.dataTransfer.files));
    };
    element.addEventListener("dragover", onDragOver);
    element.addEventListener("dragleave", onDragLeave);
    element.addEventListener("drop", onDrop);
    return () => {
      element.removeEventListener("dragover", onDragOver);
      element.removeEventListener("dragleave", onDragLeave);
      element.removeEventListener("drop", onDrop);
    };
  }, [addFiles]);

  const hasTray = draft.marks.length > 0 || draft.files.length > 0;

  return (
    <form
      ref={form}
      className="composer"
      data-dropping={dropping}
      aria-label={t(strings.feedback.composerLabel)}
      data-testid={selectors.feedback.composer}
      onSubmit={(event) => { event.preventDefault(); void send(); }}
    >
      {ratingsOpen && (
        <RatingsPanel
          id={ratingsId}
          aspects={aspects}
          ratings={draft.ratings}
          reference={reference}
          onRate={session.setRating}
          onClear={session.clearRatings}
          onClose={() => { setRatingsOpen(false); }}
        />
      )}

      {hasTray && (
        <ul className="composer-tray" aria-label={t(strings.feedback.trayLabel)} data-testid={selectors.feedback.tray}>
          {draft.marks.map((item, index) => {
            const leaf = leaves.find((candidate) => candidate.id === item.leafId);
            return (
              <li key={item.key} className="tray-item" data-kind="mark" data-testid={selectors.feedback.trayMark}>
                <MarkThumb
                  mark={item.mark}
                  leaf={leaf}
                  src={item.thumb}
                  number={index + 1}
                  onOpen={() => { session.showMark(item.leafId, null); }}
                />
                <button type="button" className="tray-remove" aria-label={t(strings.feedback.removeMark, { number: index + 1 })} onClick={() => { session.removeMark(item.key); }}>
                  <X aria-hidden="true" />
                </button>
              </li>
            );
          })}
          {draft.files.map((file) => (
            <li key={file.key} className="tray-item" data-kind="file" data-status={file.status}>
              <span className="tray-file">
                <FileText aria-hidden="true" />
                <span className="tray-file-name">{file.name}</span>
                <span className="tray-file-meta">
                  {file.status === "uploading" ? t(strings.feedback.fileUploading) : file.status === "error" ? t(strings.feedback.fileFailed) : formatBytes(file.size)}
                </span>
              </span>
              {file.status === "error" && (
                <button type="button" className="tray-remove" aria-label={t(strings.feedback.retryFile, { name: file.name })} onClick={() => { session.retryFile(file.key); }}>
                  <RotateCw aria-hidden="true" />
                </button>
              )}
              <button type="button" className="tray-remove" aria-label={t(strings.feedback.removeFile, { name: file.name })} onClick={() => { session.removeFile(file.key); }}>
                <X aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="composer-box">
        <Textarea
          ref={text}
          className="composer-text"
          rows={1}
          aria-label={t(strings.feedback.statementLabel)}
          placeholder={t(strings.feedback.statementPlaceholder)}
          value={draft.text}
          maxLength={6000}
          onChange={(event) => { session.setText(event.target.value); if (sent) setSent(null); }}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          data-testid={selectors.feedback.text}
        />
        <div className="composer-tools">
          <IconButton
            surface="ghost"
            size="sm"
            aria-label={t(session.marking ? strings.feedback.markDone : strings.feedback.markStart)}
            aria-pressed={session.marking}
            disabled={leaves.length === 0}
            onClick={() => { if (!session.marking) session.revealReader(); session.setMarking(!session.marking); }}
            data-testid={selectors.feedback.composerMark}
          >
            <SquareDashedMousePointer aria-hidden="true" />
          </IconButton>
          <IconButton surface="ghost" size="sm" aria-label={t(strings.feedback.attachFiles)} onClick={() => { picker.current?.click(); }}>
            <Paperclip aria-hidden="true" />
          </IconButton>
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            data-testid={selectors.feedback.filePicker}
            onChange={(event) => {
              if (event.target.files?.length) session.addFiles(Array.from(event.target.files));
              event.target.value = "";
            }}
          />
          {/* A native picker: one press on a phone, and the footer says what the chosen verdict does. */}
          <Select
            className="composer-verdict"
            variant="toolbar"
            aria-label={t(strings.feedback.verdict)}
            data-set={verdict !== undefined}
            data-verdict={draft.decision ?? undefined}
            data-testid={selectors.feedback.verdict}
            value={draft.decision ?? ""}
            onValueChange={(value) => { session.setDecision(value || null); }}
            options={[{ value: "", label: t(strings.feedback.verdict) }, ...config.decisions.map((item) => ({ value: item.id, label: item.short_label ?? item.label }))]}
          />
          <button
            type="button"
            className="composer-option"
            data-set={ratedCount > 0}
            aria-expanded={ratingsOpen}
            aria-controls={ratingsId}
            onClick={() => { setRatingsOpen((open) => !open); }}
            data-testid={selectors.feedback.ratingsToggle}
          >
            {ratedCount > 0 ? t(strings.feedback.ratingsCount, { count: ratedCount }) : t(strings.feedback.ratings)}
          </button>
          <span className="composer-spacer" />
          <IconButton
            type="submit"
            surface="solid"
            shape="circle"
            size="sm"
            aria-label={t(strings.feedback.send)}
            disabled={!canSend}
            pending={sending}
            data-testid={selectors.feedback.send}
          >
            <ArrowUp aria-hidden="true" />
          </IconButton>
        </div>
      </div>

      <p className="composer-foot" role="status" data-testid={selectors.feedback.status}>
        {failure
          ? <span className="composer-foot-error">{t(strings.feedback.sendError)}{failure.reason ? ` ${failure.reason}` : ""}</span>
          : sent
            ? ((sent.auto_flags_created ?? 0) > 0 ? t(strings.feedback.sentWithFlags, { count: sent.auto_flags_created ?? 0 }) : t(strings.feedback.sent))
            : verdict?.description
              ? verdict.description
              : spreads
                ? t(strings.feedback.willSpread)
                : t(strings.feedback.savedTo, { target: savedTo })}
      </p>
    </form>
  );
});

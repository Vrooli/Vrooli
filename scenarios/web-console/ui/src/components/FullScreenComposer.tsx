import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { BookmarkPlus, CornerDownLeft, History, Library, Loader2, Paperclip, SendHorizontal, Square } from "lucide-react";
import { useTranslation } from "react-i18next";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { AttachmentPreviewTray, type ComposerAttachment } from "./composer/AttachmentPreviewTray";
import AttachSourceMenu from "./composer/AttachSourceMenu";
import InterimTranscriptOverlay from "./composer/InterimTranscriptOverlay";
import { strings } from "../consts/strings";
import { cn } from "../lib/classnames";
import { composeComposerPayload } from "../lib/composerPayload";
import { ENTER_KEY } from "../consts/toolbar-keys";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import type { ComposerDraft } from "../hooks/useComposerDraft";
import type { HostAttachmentPick } from "../hooks/useComposerAttachments";
import type { GateResult, InputIntent } from "./terminal/inputGate";
import type { InputSettlementCallback } from "../hooks/terminal/useStdinStream";
import { SnippetPicker } from "./snippets/SnippetPicker";
import { SnippetSaveSheet } from "./snippets/SnippetSaveSheet";
import { SentHistorySheet } from "./composer/SentHistorySheet";
import { useConversationStore } from "../stores/useConversationStore";
import { useCommandHistory } from "../hooks/useCommandHistory";

type ComposerSendStatus = "idle" | "uploading" | "sending" | "queued" | "failed";

interface FullScreenComposerProps {
  editorRef?: React.RefObject<HTMLTextAreaElement>;
  deliveryStatus?: ReactNode;
  goalOption?: ReactNode;
  goalTask?: { title: string; placeholder: string; label: string; submit: (payload: string) => Promise<void> };
  /** Whether the composer overlay is open. */
  open: boolean;
  /** Minimize the composer WITHOUT losing the draft (Escape/backdrop/close/send). */
  onClose: () => void;
  /** Shared per-session draft (single source of truth for the text). */
  draft: ComposerDraft;
  /** Inject the composed payload into the active terminal via the input gate. */
  onInput: (data: string, intent: Exclude<InputIntent, "control">) => GateResult;
  /** Subscribe to per-send settlement so we only clear+minimize on ok. */
  subscribeInputSettled?: (cb: (offset: number, ok: boolean, reason?: string) => void) => () => void;
  /** Await settlement for the exact byte offset returned by onInput. */
  awaitOffset?: (offset: number, cb: InputSettlementCallback) => () => void;
  /** Move focus to the active terminal (e.g. after a successful send). */
  onFocusTerminal?: () => void;

  /** Mic control (VoiceMicButton) rendered by the parent so voice stays unmodified. */
  mic?: ReactNode;
  /**
   * Live, unsettled dictation text. Previewed under the caret with a dotted
   * underline until the segment commits, at which point it arrives through the
   * draft like any other text.
   */
  interimTranscript?: string;
  agentVoiceActive?: boolean;
  agentVoicePreparing?: boolean;
  onEndAgentVoice?: () => void;
  interimTranscriptRole?: "user" | "assistant" | null;

  /** Staged attachments. */
  attachments?: ComposerAttachment[];
  /**
   * Stage newly picked files (previews only — never uploaded here). Returns the
   * names of files rejected by policy so the composer can surface them.
   */
  onAttachFiles?: (files: File[]) => string[] | undefined;
  /**
   * Session whose machine the attach menu's host source browses. With
   * onAttachHostPaths it offers attaching host files by path.
   */
  hostSessionId?: string;
  /** Stage host files/folders by path (nothing is uploaded). */
  onAttachHostPaths?: (picks: HostAttachmentPick[]) => void;
  /** Remove a single staged attachment. */
  onRemoveAttachment?: (id: string) => void;
  /**
   * Resolve every staged attachment to its terminal path, in attachment order:
   * uploads are uploaded, host attachments already are a path. Called on send;
   * rejects to keep the attachments + text intact.
   */
  resolveAttachmentPaths?: () => Promise<string[]>;
  /** Clear the staged attachments after a successful send. */
  onClearAttachments?: () => void;
  /** Default colour when capturing the current draft as a snippet. */
  headerColor?: string;
}

/**
 * FullScreenComposer — a portaled DrawerShell overlay for authoring long,
 * mixed text+image messages. It is an OVERLAY, not a pane replacement: the
 * xterm terminal stays mounted underneath and never reflows.
 *
 * The textarea is uncontrolled and bound to the shared `draft`, so the
 * collapsed toolbar input and this composer read/write one value that cannot
 * diverge. Terminal keys/modifiers are intentionally absent — this is a message
 * composer, not a terminal-key surface.
 */
export default function FullScreenComposer({
  editorRef,
  deliveryStatus,
  goalOption,
  goalTask,
  open,
  onClose,
  draft,
  onInput,
  subscribeInputSettled,
  awaitOffset,
  onFocusTerminal,
  mic,
  interimTranscript = "",
  interimTranscriptRole = null,
  agentVoiceActive = false,
  agentVoicePreparing = false,
  onEndAgentVoice,
  attachments = [],
  onAttachFiles,
  hostSessionId,
  onAttachHostPaths,
  onRemoveAttachment,
  resolveAttachmentPaths,
  onClearAttachments,
  headerColor,
}: FullScreenComposerProps) {
  const { t } = useTranslation();
  const localRef = useRef<HTMLTextAreaElement>(null);
  const textareaRef = editorRef ?? localRef;
  // The attach menu opens at the button's own position rather than anchored to
  // it: an anchored desktop ContextMenu is placed below its anchor with no
  // viewport clamp, and this button sits on the bottom edge. A position is
  // clamped into view, the same way the toolbar opens this menu.
  const [attachMenuPosition, setAttachMenuPosition] = useState<{ x: number; y: number } | null>(null);
  const [attachError, setAttachError] = useState<string | null>(null);
  const [status, setStatus] = useState<ComposerSendStatus>("idle");
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [showDiscardPrompt, setShowDiscardPrompt] = useState(false);
  const [showSnippetPicker, setShowSnippetPicker] = useState(false);
  const [showSnippetSave, setShowSnippetSave] = useState(false);
  const [showHistory, setShowHistory] = useState(false);
  // This device's sends (localStorage, never synced), shared with the toolbar.
  const { entries: historyEntries, push: pushHistory, clear: clearHistory } = useCommandHistory();
  const settlementUnsubRef = useRef<(() => void) | null>(null);

  // Bind the uncontrolled textarea to the shared draft: reseed on peer changes
  // (voice, session reload, collapsed-input edits) without clobbering our caret.
  useEffect(() => {
    if (!open) return;
    return draft.subscribe((change) => {
      const el = textareaRef.current;
      const isOwnTyping = change.reason === "input" && el != null && document.activeElement === el;
      if (el && !isOwnTyping && el.value !== change.value) {
        el.value = change.value;
        if (change.caret != null) {
          try {
            el.setSelectionRange(change.caret, change.caret);
          } catch {
            /* detached during teardown */
          }
        }
      }
    });
  }, [draft, open, textareaRef]);

  // Auto-focus the textarea on open and restore focus to the opener on close.
  const openerRef = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!open) return;
    openerRef.current = (document.activeElement as HTMLElement) ?? null;
    setStatus("idle");
    setErrorMsg(null);
    setShowDiscardPrompt(false);
    const raf = requestAnimationFrame(() => {
      const el = textareaRef.current;
      if (el) {
        el.value = draft.getValue();
        el.focus();
        const end = el.value.length;
        try {
          el.setSelectionRange(end, end);
        } catch {
          /* ignore */
        }
      }
    });
    return () => {
      cancelAnimationFrame(raf);
      const opener = openerRef.current;
      if (opener && typeof opener.focus === "function") opener.focus();
    };
  }, [open, draft, textareaRef]);

  // Never leave the attach menu hanging open behind a closed composer.
  useEffect(() => {
    if (!open) setAttachMenuPosition(null);
  }, [open]);

  // Cancel any dangling settlement subscription on unmount.
  useEffect(() => {
    return () => {
      settlementUnsubRef.current?.();
      settlementUnsubRef.current = null;
    };
  }, []);

  const handleChange = useCallback(
    (e: React.ChangeEvent<HTMLTextAreaElement>) => {
      draft.handleChange(e.currentTarget);
    },
    [draft],
  );

  const hasAttachments = attachments.length > 0;

  // Minimizing with staged (never-sent) images would silently strand them, so
  // intercept close and prompt to discard first. Send/clear paths call onClose
  // directly (after clearing), so they never hit this prompt.
  const requestClose = useCallback(() => {
    if (goalTask && (status === "sending" || status === "uploading")) return;
    if (hasAttachments) {
      setShowDiscardPrompt(true);
      return;
    }
    onClose();
  }, [goalTask, status, hasAttachments, onClose]);

  const confirmDiscard = useCallback(() => {
    onClearAttachments?.();
    setShowDiscardPrompt(false);
    onClose();
  }, [onClearAttachments, onClose]);

  const stageFiles = useCallback(
    (files: File[]) => {
      if (files.length === 0) return;
      const rejected = onAttachFiles?.(files) ?? [];
      setAttachError(
        rejected.length > 0 ? t(strings.composer.filesRejected, { names: rejected.join(", ") }) : null,
      );
    },
    [onAttachFiles, t],
  );

  const handleSend = useCallback(async (pressEnter = false) => {
    if (agentVoiceActive || status === "sending" || status === "uploading") return;
    const text = draft.getValue();
    const goalSession = draft.getSessionId();
    if (goalTask && !text.trim()) {
      setStatus("failed");
      setErrorMsg("Add an objective or guidance before sending.");
      return;
    }
    if (text.length === 0 && !hasAttachments) return;
    setErrorMsg(null);

    // Upload staged files first so a failure never clears text/attachments.
    let paths: string[] = [];
    if (hasAttachments && resolveAttachmentPaths) {
      setStatus("uploading");
      try {
        paths = await resolveAttachmentPaths();
      } catch {
        setStatus("failed");
        setErrorMsg(t(strings.composer.uploadFailed));
        return;
      }
    }

    const payload = composeComposerPayload(text, paths);
    if (goalTask) {
      if (paths.length !== attachments.length) {
        setStatus("failed");
        setErrorMsg(t(strings.composer.uploadFailed));
        return;
      }
      setStatus("sending");
      try {
        // Restore the terminal viewport before checking the harness prompt.
        textareaRef.current?.blur();
        await goalTask.submit(payload);
        pushHistory(payload);
        if (draft.getSessionId() === goalSession) {
          if (draft.getValue() === text) draft.reset(goalSession);
          onClearAttachments?.();
          setAttachError(null);
          onClose();
        }
        setStatus("idle");
      } catch (error) {
        setStatus("failed");
        setErrorMsg(error instanceof Error ? error.message : "Goal request failed");
      }
      return;
    }
    // The ack may arrive after the user changes sessions.
    const sentFrom = draft.getSessionId();
    const result = onInput(payload, "bulk_text");

    if (result.status === "rejected") {
      // "disposed" — pane torn down. Keep the draft/attachments; go idle.
      setStatus("idle");
      return;
    }
    if (result.status === "queued") {
      // Not sent immediately (connection lost / gate paused). Per the send
      // contract we only clear+minimize on an ok settlement, so keep the draft
      // and attachments and surface the queued state.
      setStatus("queued");
      return;
    }

    setStatus("sending");
    const finalizeSuccess = () => {
      draft.reset(sentFrom);
      // Send-and-Enter submits the message; a plain send leaves it staged at
      // the agent's prompt. Either way Messages shows it until the harness
      // records it, and this device keeps it in history.
      if (pressEnter) onInput(ENTER_KEY.input, "typing");
      if (sentFrom) {
        const agentBusy = useSessionActivityStore.getState().activities[sentFrom]?.state === "working";
        // Store the user's text and the full payload separately so detection
        // never hunts for an attachment path the agent renders as a chip.
        useConversationStore.getState().addEcho(sentFrom, { text, payload, attachmentCount: paths.length, submitted: pressEnter, agentBusy });
      }
      pushHistory(payload);
      setAttachError(null);
      onClearAttachments?.();
      setStatus("idle");
      onClose();
      onFocusTerminal?.();
    };
    const finalizeFailure = () => {
      setStatus("failed");
      setErrorMsg(t(strings.composer.sendFailed));
    };

    if (awaitOffset) {
      settlementUnsubRef.current?.();
      settlementUnsubRef.current = awaitOffset(result.offset, (ok) => {
        settlementUnsubRef.current = null;
        if (ok) finalizeSuccess();
        else finalizeFailure();
      });
    } else {
      finalizeSuccess();
    }
  }, [
    agentVoiceActive,
    goalTask,
    pushHistory,
    status,
    draft,
    hasAttachments,
    attachments.length,
    resolveAttachmentPaths,
    onInput,
    awaitOffset,
    onClearAttachments,
    onClose,
    onFocusTerminal,
    textareaRef,
    t,
  ]);

  const isBusy = status === "sending" || status === "uploading";
  const canSend = true; // empty+no-attachments is guarded inside handleSend
  const expandedHeaderActions = (
    <div className="composer-expanded-header-actions flex items-center gap-1">
      <IconButton
        type="button"
        data-testid="composer-open-snippets-expanded"
        surface="soft"
        size="sm"
        aria-label={t(strings.snippets.picker.title)}
        title={t(strings.snippets.picker.title)}
        onClick={() => setShowSnippetPicker(true)}
      >
        <Library />
      </IconButton>
      <IconButton
        type="button"
        data-testid="composer-save-snippet-expanded"
        surface="soft"
        size="sm"
        aria-label={t(strings.messageActions.saveAsSnippet)}
        title={t(strings.messageActions.saveAsSnippet)}
        onClick={() => setShowSnippetSave(true)}
      >
        <BookmarkPlus />
      </IconButton>
      <IconButton
        type="button"
        data-testid="composer-open-history-expanded"
        surface="soft"
        size="sm"
        aria-label={t(strings.sentHistory.control)}
        title={t(strings.sentHistory.control)}
        onClick={() => { setShowHistory(true); }}
      >
        <History />
      </IconButton>
    </div>
  );

  return (
    <FullPageDrawer
      open={open}
      onClose={requestClose}
      closeLabel={t(strings.composer.closeAriaLabel)}
      title={goalTask?.title ?? t(strings.composer.title)}
      headerActions={expandedHeaderActions}
      testId="full-screen-composer"
      avoidKeyboard
    >
      <style>{`
        [data-rcl-full-page-drawer][data-expanded="false"] .composer-expanded-header-actions { display: none; }
        [data-rcl-full-page-drawer][data-expanded="true"] .composer-normal-actions { display: none; }
        [data-rcl-full-page-drawer][data-expanded="true"] [data-testid="composer-attachment-tray"] button[data-testid^="composer-attachment-preview-"] { width: 3.5rem; height: 3.5rem; }
      `}</style>
      <div className="relative flex h-full flex-col">
        <div data-goal-tools={!!goalOption} className="composer-normal-actions flex min-h-11 items-center gap-1 border-b border-wc-default px-3">
          <button type="button" data-testid="composer-open-snippets" onClick={() => setShowSnippetPicker(true)} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg px-3 text-xs text-wc-text-secondary hover:bg-wc-surface-input hover:text-wc-text-primary"><Library className="h-4 w-4" />{t(strings.snippets.picker.title)}</button>
          <button type="button" aria-label={t(strings.messageActions.saveAsSnippet)} data-testid="composer-save-snippet" onClick={() => setShowSnippetSave(true)} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg px-3 text-xs text-wc-text-secondary hover:bg-wc-surface-input hover:text-wc-text-primary"><BookmarkPlus className="h-4 w-4" />{t(strings.messageActions.saveAsSnippet)}</button>
          <button type="button" data-testid="composer-open-history" onClick={() => { setShowHistory(true); }} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg px-3 text-xs text-wc-text-secondary hover:bg-wc-surface-input hover:text-wc-text-primary"><History className="h-4 w-4" />{t(strings.sentHistory.control)}</button>
          {goalOption}
        </div>
        {deliveryStatus}
        {/* The overlay is absolutely positioned against this box, so its
            metrics must match the textarea's exactly — same padding, same
            type scale, same leading. */}
        <div className="relative flex min-h-0 flex-1 flex-col">
          <InterimTranscriptOverlay
            draft={draft}
            interim={interimTranscript}
            speakerRole={interimTranscriptRole}
            liveAgent={agentVoiceActive}
            connecting={agentVoicePreparing}
            textareaRef={textareaRef}
            className="px-4 py-3 text-base text-wc-text-primary"
            testId="composer-interim-overlay"
          />
          <textarea
            ref={textareaRef}
            data-testid="composer-input"
            defaultValue={draft.getValue()}
            onChange={handleChange}
            onFocus={(e) => draft.trackSelection(e.currentTarget)}
            onSelect={(e) => draft.trackSelection(e.currentTarget)}
            onBlur={(e) => draft.trackSelection(e.currentTarget)}
            inputMode="text"
            autoComplete="off"
            autoCorrect="on"
            spellCheck
            aria-label={(goalTask?.placeholder ?? t(strings.composer.placeholder))}
            readOnly={agentVoiceActive}
            tabIndex={agentVoiceActive ? -1 : undefined}
            aria-hidden={agentVoiceActive || undefined}
            placeholder={agentVoiceActive || interimTranscript ? "" : (goalTask?.placeholder ?? t(strings.composer.placeholder))}
            className={cn(
              "relative z-10 min-h-0 flex-1 resize-none bg-transparent px-4 py-3 text-base caret-wc-text-primary placeholder:text-wc-text-muted outline-none",
              // Hand the glyphs to the mirror while a hypothesis is on screen,
              // so settled and unsettled text are drawn by one element and
              // cannot double up. The caret keeps its own colour.
              agentVoiceActive ? "pointer-events-none opacity-0" : interimTranscript ? "text-transparent" : "text-wc-text-primary",
            )}
          />
        </div>

        {(status === "queued" || status === "failed") && errorMsg !== null && (
          <div
            data-testid="composer-error"
            className={cn(
              "px-4 py-1 text-xs",
              status === "failed" ? "text-red-400" : "text-yellow-400",
            )}
          >
            {errorMsg}
          </div>
        )}
        {status === "queued" && errorMsg === null && (
          <div data-testid="composer-status-queued" className="px-4 py-1 text-xs text-yellow-400">
            {t(strings.mobileToolbar.statusQueued)}
          </div>
        )}

        {attachError && (
          <div data-testid="composer-attach-error" className="px-4 py-1 text-xs text-yellow-400">
            {attachError}
          </div>
        )}

        {onRemoveAttachment && (
          <div className="px-4">
            <AttachmentPreviewTray
              attachments={attachments}
              onRemove={onRemoveAttachment}
              removeAriaLabel={t(strings.composer.removeAttachmentAriaLabel)}
              viewAriaLabel={(name) => t(strings.composer.viewAttachmentAriaLabel, { name })}
              previewTitle={t(strings.composer.attachmentPreviewTitle)}
              closePreviewLabel={t(strings.composer.attachmentPreviewClose)}
              hostBadgeLabel={t(strings.composer.hostAttachmentBadge)}
            />
          </div>
        )}

        {/* items-stretch so the attach + mic buttons take the send button's
            height automatically (the send button is the tallest child) — no
            hard-coded heights to drift out of sync. The drawer's scroll
            region already reserves the home indicator below this row. */}
        <div className="flex items-stretch gap-2 border-t border-wc-default px-3 py-2">
          {onAttachFiles && (
            <>
              <button
                type="button"
                data-testid="composer-attach"
                onClick={(event) => { const rect = event.currentTarget.getBoundingClientRect(); setAttachMenuPosition({ x: rect.left, y: rect.top }); }}
                disabled={isBusy}
                className="flex shrink-0 items-center justify-center rounded border border-wc-default bg-wc-surface-input p-2 text-wc-text-secondary transition hover:text-wc-text-primary disabled:opacity-50"
                title={t(strings.composer.attachTitle)}
                aria-label={t(strings.composer.attachTitle)}
              >
                <Paperclip className="h-4 w-4" />
              </button>
              <AttachSourceMenu
                open={attachMenuPosition !== null}
                onOpenChange={(next) => { if (!next) setAttachMenuPosition(null); }}
                position={attachMenuPosition ?? undefined}
                onFilesPicked={stageFiles}
                hostSessionId={hostSessionId}
                onHostPathsPicked={(picks) => { setAttachError(null); onAttachHostPaths?.(picks); }}
                active={open}
              />
            </>
          )}
          {mic}
          <div className="min-w-0 flex-1" />
          {!goalTask && !agentVoiceActive && (
            <button
              type="button"
              data-testid="composer-send-and-enter"
              onClick={() => { void handleSend(true); }}
              disabled={isBusy}
              className="inline-flex shrink-0 items-center justify-center rounded border border-wc-default px-3 py-2 text-sm text-wc-text-secondary transition hover:text-wc-text-primary disabled:opacity-60"
              title={t(strings.sendMenu.sendAndEnter)}
              aria-label={t(strings.sendMenu.sendAndEnter)}
            >
              <CornerDownLeft className="h-4 w-4" />
            </button>
          )}
          <button
            type="button"
            data-testid="composer-send"
            onClick={agentVoiceActive ? onEndAgentVoice : () => { void handleSend(false); }}
            disabled={agentVoiceActive ? !onEndAgentVoice : !canSend || isBusy}
            className="inline-flex shrink-0 items-center gap-1.5 rounded border border-wc-accent bg-wc-accent/20 px-4 py-2 text-sm font-medium text-wc-text-primary transition active:bg-wc-accent-active disabled:opacity-60"
            title={agentVoiceActive ? t(strings.agentVoice.end) : isBusy ? t(strings.composer.sendingTitle) : goalTask?.label ?? t(strings.composer.sendTitle)}
          >
            {agentVoiceActive ? <Square className="h-4 w-4" /> : isBusy ? (
              <Loader2 data-testid="composer-sending" className="h-4 w-4 animate-spin" />
            ) : (
              <SendHorizontal className="h-4 w-4" />
            )}
            <span>{agentVoiceActive ? t(strings.agentVoice.end) : goalTask?.label ?? t(strings.composer.sendTitle)}</span>
          </button>
        </div>

        <AlertDialog
          open={showDiscardPrompt}
          title={t(strings.composer.discardTitle)}
          description={t(strings.composer.discardMessage, { count: attachments.length })}
          cancelLabel={t(strings.composer.discardCancel)}
          confirmLabel={t(strings.composer.discardConfirm)}
          destructive
          onCancel={() => setShowDiscardPrompt(false)}
          onConfirm={confirmDiscard}
          testIdPrefix="composer-discard"
        />
        <SentHistorySheet
          open={showHistory}
          entries={historyEntries}
          onClose={() => { setShowHistory(false); }}
          onInsert={(text) => { draft.appendAtCaret(text); }}
          onSend={(text) => {
            if (goalTask) { draft.appendAtCaret(text); return; }
            // Resend types the text through the same lane as Send (no Enter)
            // and, once acknowledged, shows its echo and records it again.
            const sentFrom = draft.getSessionId();
            const result = onInput(text, "bulk_text");
            if (result.status !== "sent") return;
            const record = (ok: boolean) => {
              if (!ok) return;
              if (sentFrom) useConversationStore.getState().addEcho(sentFrom, { text });
              pushHistory(text);
            };
            if (awaitOffset) awaitOffset(result.offset, record);
            else record(true);
          }}
          onClear={clearHistory}
        />
        {showSnippetPicker && <SnippetPicker
          open={showSnippetPicker}
          onClose={() => setShowSnippetPicker(false)}
          autoValues={{ session: draft.getSessionId() ?? "" }}
          onInsert={async (text) => { draft.appendAtCaret(text); }}
          onNew={() => { setShowSnippetPicker(false); setShowSnippetSave(true); }}
        />}
        {showSnippetSave && <SnippetSaveSheet
          open={showSnippetSave}
          onClose={() => setShowSnippetSave(false)}
          mode="create"
          initialBody={draft.getValue()}
          initialColor={headerColor}
          sourceLabel={t(strings.snippets.save.fromDraft)}
        />}
      </div>
    </FullPageDrawer>
  );
}

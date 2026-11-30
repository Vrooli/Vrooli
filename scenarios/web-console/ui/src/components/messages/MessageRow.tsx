import {
  memo,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { useTranslation } from "react-i18next";
import { Check, Loader2, MoreHorizontal } from "lucide-react";
import { CopyIconButton } from "@vrooli/react-component-library/CopyIconButton/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { strings } from "../../consts/strings";
import { cn } from "../../lib/classnames";
import { copyText } from "../../lib/clipboard";
import { MarkdownRenderer } from "@vrooli/file-viewer";
import { sessionPreviewSource } from "../../api/filePreview";
import {
  actionIcon,
  actionLabelKey,
  actionPlacement,
  type MessageActionContext,
} from "./messageActions";
import { MessageActionList, useMessageActions, type ActionsOrigin } from "./MessageActionList";
import { messageOutline, messagePreview } from "./outline";
import { eventTime, speakerKey, speakerMark, speakerParams, voiceReceiptKey } from "./speaker";
import { isHumanMessage } from "../../lib/conversationRows";

// DOC: docs/internal/MESSAGES-VIEW-PROJECTION-UX.md#the-row-and-action-reveal

/**
 * Rows are capped at this height before their first paint and end in the
 * reader footer when their content is taller. A row never grows inline, so its
 * height is known up front and the list never jumps when it is measured.
 */
export const COLLAPSE_THRESHOLD_PX = 400;
/** At most this many controls render inline, the overflow trigger included. */
const MAX_INLINE_CONTROLS = 3;

export interface PressHandlers {
  onPointerDown: (event: ReactPointerEvent<HTMLElement>) => void;
  onPointerCancel: () => void;
  onContextMenu: (event: ReactMouseEvent<HTMLElement>) => void;
}

interface MessageRowProps {
  imageSessionId?: string;
  actionContext: MessageActionContext;
  fontSize: number;
  isFocused: boolean;
  isSearchFocused: boolean;
  isDimmed: boolean;
  /** Export selection mode: the row toggles its checkbox instead of revealing actions. */
  selectionMode?: boolean;
  selected?: boolean;
  onToggleSelected?: (eventId: string, shiftKey: boolean) => void;
  /** Touch devices reveal actions by tap and open the full list by long-press; nothing reveals on hover. */
  coarsePointer: boolean;
  /** On touch, whether this is the one row the pane has revealed by tap. */
  tapRevealed: boolean;
  /** The pane owns which row's action list is open, so only one is. */
  actionsOpen: boolean;
  actionsOrigin: ActionsOrigin | null;
  onOpenActions: (eventId: string, origin: ActionsOrigin | null) => void;
  onCloseActions: () => void;
  getPressHandlers: (eventId: string) => PressHandlers;
  onLinkClick: (href: string, event: React.MouseEvent<HTMLAnchorElement>) => void;
  onFileReferenceClick: (path: string) => void;
  onMermaidOpen: (code: string) => void;
}

// A row owns its body gestures; nested controls keep native activation, link
// previews, selection and context menus, including presses on their SVG/text.
function isRowControl(target: EventTarget | null): boolean {
  return target instanceof Element
    && target.closest("a, button, input, textarea, select, summary, [role='button'], [contenteditable='true']") !== null;
}

function MessageRowImpl({
  imageSessionId,
  actionContext,
  fontSize,
  isFocused,
  isSearchFocused,
  isDimmed,
  selectionMode = false,
  selected = false,
  onToggleSelected,
  coarsePointer,
  tapRevealed,
  actionsOpen,
  actionsOrigin,
  onOpenActions,
  onCloseActions,
  getPressHandlers,
  onLinkClick,
  onFileReferenceClick,
  onMermaidOpen,
}: MessageRowProps) {
  const {
    event,
    isTtsSpeaking,
    activeSpeakingEventId,
    isAudioLoading,
    getSummarizeError,
    onClearSummarizeError,
    isPlaintext,
    onOpenReader,
  } = actionContext;
  const { t, i18n } = useTranslation();
  const [revealed, setRevealed] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const preview = useMemo(() => messagePreview(event.text), [event.text]);
  const isTall = preview.truncated || overflows;
  const rowRef = useRef<HTMLElement | null>(null);
  const moreButtonRef = useRef<HTMLButtonElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const node = contentRef.current;
    if (!node || preview.truncated) return;
    const measure = () => { setOverflows(node.scrollHeight > COLLAPSE_THRESHOLD_PX); };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => { measure(); });
    observer.observe(node);
    return () => { observer.disconnect(); };
  }, [event.text, isPlaintext, preview.truncated]);

  const isUser = event.role === "user";
  // Only the operator's own words sit in the "You" bubble; a peer's message
  // or a launch prompt arriving on the same channel reads as its writer's.
  const fromHuman = isHumanMessage(event);
  const agentMark = speakerMark(event);
  const voiceReceipt = voiceReceiptKey(event);
  const isSpeaking = !isUser && isTtsSpeaking && activeSpeakingEventId === event.id;
  const outline = useMemo(() => (isTall ? messageOutline(event.text) : null), [event.text, isTall]);
  const summarizeError = getSummarizeError(event.id);
  const eventClock = eventTime(event, new Date(), i18n.language);

  const { ctx: resolvedContext, actions, composites } = useMessageActions(actionContext, rowRef, isTall);
  const primary = actions.filter((action) => actionPlacement(action, resolvedContext) === "primary");
  const inline = primary.slice(0, MAX_INLINE_CONTROLS - 1);
  // Hover and focus reveal on a fine pointer; on touch, a tap does (the pane
  // keeps it to one row).
  const showCluster = !selectionMode && (coarsePointer ? tapRevealed : revealed) && !actionsOpen;
  const press = coarsePointer && !selectionMode ? getPressHandlers(event.id) : null;

  const openFromMoreButton = () => {
    const rect = moreButtonRef.current?.getBoundingClientRect();
    onOpenActions(event.id, rect ? { x: rect.right, y: rect.bottom } : null);
  };

  return (
    <article
      ref={rowRef}
      data-testid={`msg-card-${event.id}`}
      data-focused={isFocused || undefined}
      data-selected={selectionMode ? selected : undefined}
      data-speaking={isSpeaking || undefined}
      // Focusable by code only: the reader returns focus here on close.
      tabIndex={-1}
      className={cn(
        "relative px-3 py-2.5 transition-colors",
        isSpeaking && "border-l-2 border-l-wc-accent",
        isFocused && "bg-wc-accent/5",
        selectionMode && selected && "bg-wc-accent/10",
        selectionMode && "cursor-pointer",
        isSearchFocused && "rounded-r-lg ring-1 ring-wc-accent/50",
        isDimmed && "opacity-40",
      )}
      onClick={selectionMode ? (clickEvent) => {
        if (!isRowControl(clickEvent.target)) onToggleSelected?.(event.id, clickEvent.shiftKey);
      } : undefined}
      onMouseEnter={coarsePointer ? undefined : () => { setRevealed(true); }}
      onMouseLeave={coarsePointer ? undefined : () => { setRevealed(false); }}
      onFocus={coarsePointer ? undefined : () => { setRevealed(true); }}
      onBlur={coarsePointer ? undefined : (focusEvent) => {
        if (!focusEvent.currentTarget.contains(focusEvent.relatedTarget as Node | null)) setRevealed(false);
      }}
      onContextMenu={selectionMode ? (menuEvent) => {
        if (!isRowControl(menuEvent.target)) menuEvent.preventDefault();
      } : (menuEvent) => {
        if (isRowControl(menuEvent.target)) return;
        if (press) press.onContextMenu(menuEvent);
        else {
          menuEvent.preventDefault();
          onOpenActions(event.id, { x: menuEvent.clientX, y: menuEvent.clientY });
        }
      }}
      onPointerDown={press ? (pointerEvent) => {
        if (!isRowControl(pointerEvent.target)) press.onPointerDown(pointerEvent);
      } : undefined}
      onPointerCancel={press?.onPointerCancel}
    >
      {/* The header line is a fixed height, so revealing the actions in it
          never changes the row's height and never moves the list. The
          buttons' boxes and tap targets overhang it into the row padding. */}
      <div className="mb-1 flex h-6 min-w-0 items-center gap-2 text-xs text-wc-text-muted">
        {selectionMode && (
          <button
            type="button"
            role="checkbox"
            aria-checked={selected}
            aria-label={t(strings.messageExport.selectMessageAria, { sequence: event.sequence })}
            data-testid={`msg-select-${event.id}`}
            onClick={(clickEvent) => {
              clickEvent.stopPropagation();
              onToggleSelected?.(event.id, clickEvent.shiftKey);
            }}
            className={cn(
              "grid h-6 w-6 shrink-0 place-items-center rounded-md border transition",
              selected
                ? "border-wc-accent bg-wc-accent text-wc-accent-fg"
                : "border-wc-default bg-wc-surface-input/40 text-transparent hover:border-wc-accent/50",
            )}
          >
            <Check className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        )}
        {agentMark && (
          <span
            aria-hidden="true"
            data-testid={`msg-mark-${event.id}`}
            className="grid h-[22px] w-[22px] shrink-0 place-items-center rounded-[7px] border border-wc-default bg-wc-surface-input/40 text-[10px] font-bold text-wc-success"
          >
            {agentMark}
          </span>
        )}
        <b data-testid={`msg-speaker-${event.id}`} className="truncate text-[12.5px] font-semibold text-wc-text-secondary">
          {t(speakerKey(event) as never, speakerParams(event))}
        </b>
        {fromHuman && (
          <span className="shrink-0 rounded-full border border-wc-accent/30 bg-wc-accent/10 px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide text-wc-accent">
            {t("messagesPane.commandTag", { defaultValue: "Command" })}
          </span>
        )}
        <time
          data-testid={`msg-time-${event.id}`}
          dateTime={event.occurredAt || event.createdAt}
          title={`#${String(event.sequence)}`}
          className="shrink-0 font-mono text-[11px] text-wc-text-faint"
        >
          {eventClock.label ? `${eventClock.label} · ` : ""}{eventClock.timestamp}
        </time>
        {voiceReceipt && <span data-testid={`msg-voice-receipt-${event.id}`} className="truncate text-[11px] text-wc-accent">{t(voiceReceipt as never)}</span>}
        {showCluster && (
          <div data-testid="msg-actions-inline" className="flex shrink-0 items-center">
            {inline.map((action) => {
              const Icon = actionIcon(action, resolvedContext);
              const label = t(actionLabelKey(action, resolvedContext) as never);
              const loading = action.id === "read-from-here" && isAudioLoading;
              if (action.id === "copy") {
                // The library's copy button owns the write and its result; a
                // copy from the action list shows here through `copied`.
                return (
                  <CopyIconButton
                    key={action.id}
                    data-message-action-inline
                    data-testid={action.testId(resolvedContext)}
                    size="xs"
                    value={event.text}
                    writeText={copyText}
                    copied={actionContext.copied}
                    aria-label={label}
                    copiedLabel={t(strings.messageActions.copied)}
                    failedLabel={t(strings.messageActions.copyFailed)}
                  />
                );
              }
              return (
                <IconButton
                  key={action.id}
                  data-message-action-inline
                  data-testid={action.testId(resolvedContext)}
                  size="xs"
                  surface="ghost"
                  onClick={() => { action.run(resolvedContext); }}
                  disabled={action.disabled?.(resolvedContext)}
                  aria-pressed={action.pressed?.(resolvedContext)}
                  aria-label={label}
                >
                  {loading
                    ? <Loader2 data-testid={`msg-audio-loading-${event.id}`} className="animate-spin" />
                    : <Icon />}
                </IconButton>
              );
            })}
            {actions.length > inline.length && (
              <IconButton
                ref={moreButtonRef}
                data-message-action-inline
                data-testid={`msg-actions-more-${event.id}`}
                size="xs"
                surface="ghost"
                aria-label={t(strings.messageActions.more)}
                aria-haspopup="menu"
                onClick={openFromMoreButton}
              >
                <MoreHorizontal />
              </IconButton>
            )}
          </div>
        )}
      </div>

      <div
        className={cn(
          "relative max-h-[400px] overflow-hidden",
          fromHuman && "max-w-[72ch] rounded-e-[10px] border-s-2 border-wc-accent bg-wc-accent/10 px-3 py-2",
        )}
      >
        <div
          ref={contentRef}
          data-testid={`msg-markdown-${event.id}`}
          style={{ fontSize: `${String(fontSize)}px` }}
          className="max-w-[72ch] text-wc-text-primary"
        >
          {isPlaintext ? (
            <pre
              data-testid={`msg-plaintext-${event.id}`}
              className="whitespace-pre-wrap break-words [overflow-wrap:anywhere] font-mono"
            >
              {preview.source}
            </pre>
          ) : (
            <>
              <MarkdownRenderer content={preview.markdown} timeAnchor={event.createdAt} imageSource={imageSessionId ? sessionPreviewSource(imageSessionId) : undefined} onLinkClick={onLinkClick} onFileReferenceClick={onFileReferenceClick} onMermaidOpen={onMermaidOpen} />
              {preview.plainText && <pre className="whitespace-pre-wrap break-words [overflow-wrap:anywhere] font-mono">{preview.plainText}</pre>}
            </>
          )}
        </div>

        {isTall && outline && (
          <div className="absolute inset-x-0 bottom-0 flex items-end bg-gradient-to-t from-wc-surface-base via-wc-surface-base/90 to-transparent pt-16">
            <button
              type="button"
              data-testid={`msg-open-reader-${event.id}`}
              disabled={!onOpenReader}
              onClick={() => { onOpenReader?.(event.id); }}
              className="min-h-11 w-full text-start text-xs text-wc-accent transition hover:text-wc-accent/80 disabled:text-wc-text-faint"
            >
              {t(strings.messagesPane.readerFooter, {
                words: outline.words.toLocaleString(i18n.language),
                headings: outline.headings,
                codeBlocks: outline.codeBlocks,
              })}
            </button>
          </div>
        )}
      </div>

      {summarizeError && (
        <div
          role="alert"
          data-testid={`msg-summarize-error-${event.id}`}
          className="mt-2 flex items-center gap-2 rounded-lg bg-red-500/10 px-3 py-1 text-[11px] text-red-400"
        >
          <span className="min-w-0 flex-1">{summarizeError}</span>
          <button
            type="button"
            data-testid={`msg-clear-summarize-error-${event.id}`}
            onClick={() => { onClearSummarizeError(event.id); }}
            className="min-h-11 shrink-0 px-2 font-medium text-wc-text-muted hover:text-wc-text-primary"
          >
            {t(strings.messagesPane.dismissError)}
          </button>
        </div>
      )}

      {composites}

      {actionsOpen && (
        <MessageActionList
          actions={actions}
          ctx={resolvedContext}
          coarsePointer={coarsePointer}
          origin={actionsOrigin}
          anchorRef={rowRef}
          onClose={onCloseActions}
        />
      )}
    </article>
  );
}

/** Re-renders only when something it shows changed; handlers are stable by contract. */
export const MessageRow = memo(MessageRowImpl, (prev, next) => (
  Object.keys(prev.actionContext).length === Object.keys(next.actionContext).length &&
  Object.entries(prev.actionContext).every(([key, value]) => (
    value === (next.actionContext as unknown as Record<string, unknown>)[key]
  )) &&
  prev.fontSize === next.fontSize &&
  prev.isFocused === next.isFocused &&
  prev.isSearchFocused === next.isSearchFocused &&
  prev.isDimmed === next.isDimmed &&
  prev.selectionMode === next.selectionMode &&
  prev.selected === next.selected &&
  prev.onToggleSelected === next.onToggleSelected &&
  prev.coarsePointer === next.coarsePointer &&
  prev.tapRevealed === next.tapRevealed &&
  prev.actionsOpen === next.actionsOpen &&
  prev.actionsOrigin === next.actionsOrigin &&
  prev.onOpenActions === next.onOpenActions &&
  prev.onCloseActions === next.onCloseActions &&
  prev.getPressHandlers === next.getPressHandlers &&
  prev.onLinkClick === next.onLinkClick &&
  prev.onFileReferenceClick === next.onFileReferenceClick &&
  prev.onMermaidOpen === next.onMermaidOpen
));

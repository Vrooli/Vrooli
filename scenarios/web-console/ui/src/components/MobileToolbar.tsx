// DOC: docs/reference/configuration.md#mobile-toolbar-keys
// DOC: docs/internal/SEAMS.md#axis-2-toolbar-keys-key-combos-p0-007
import { useCallback, useDeferredValue, useMemo, useRef, useState, useEffect, forwardRef, useImperativeHandle } from "react";
import { CornerDownLeft, Loader2, Maximize2, SendHorizontal, Square } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { ContextMenu } from "@vrooli/react-component-library/ContextMenu/1";
import { usePressGesture } from "../hooks/usePressGesture";
import { InputGroup } from "@vrooli/react-component-library/InputGroup/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { useTranslation } from "react-i18next";
import { ENTER_KEY, type ToolbarKey, applyModifiers } from "../consts/toolbar-keys";
import { strings } from "../consts/strings";
import type { GateResult, InputIntent } from "./terminal/inputGate";
import type { InputSettlementCallback } from "../hooks/terminal/useStdinStream";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useConversationStore } from "../stores/useConversationStore";
import type { PaneViewMode } from "../stores/useMessagesViewStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { SentHistorySheet } from "./composer/SentHistorySheet";
import { useCommandHistory } from "../hooks/useCommandHistory";
import { cn } from "../lib/classnames";
import KeyComboPicker from "./KeyComboPicker";
import VoiceCommandSuggestion from "./VoiceCommandSuggestion";
import InterimTranscriptOverlay from "./composer/InterimTranscriptOverlay";
import AiSuggestBar from "./AiSuggestBar";
import type { StartRecordingOpts, VoiceActivitySnapshot } from "../audio-integration";
import type { CommandSuggestion } from "../audio-integration";
import { useComposerDraft, type ComposerDraft } from "../hooks/useComposerDraft";
import { decodeInputLabel } from "../lib/terminalKeyLabels";
import {
  TOOLBAR_CONTROLS,
  layoutToolbar,
  toolbarMetrics,
  type ToolbarControlId,
  type ToolbarControlSpec,
} from "../lib/toolbarLayout";
import { useElementWidth } from "../hooks/useElementWidth";
import ToolbarSurface from "./toolbar/ToolbarSurface";
import { ToolbarComposerGroup } from "./toolbar/ToolbarComposerGroup";
import { renderToolbarControl, type ToolbarControlContext } from "./toolbar/toolbarControls";
import { SnippetPicker } from "./snippets/SnippetPicker";

/**
 * Width assumed before the toolbar has been measured. In a browser the real
 * width lands in the same commit (ResizeObserver reports on observe), so this
 * only governs environments with no layout at all — SSR and jsdom — where a
 * mainstream phone width produces a representative toolbar instead of an empty
 * one.
 */
const INITIAL_TOOLBAR_WIDTH_PX = 390;

/** The More sheet always uses comfortable targets, whatever the toolbar does. */
const SHEET_METRICS = toolbarMetrics("large");

/**
 * Wraps AiSuggestBar and applies useDeferredValue to the draft text *here*
 * rather than in MobileToolbar. Hoisting the deferral into a child that only
 * mounts while the suggest bar is open means a normal keystroke no longer
 * triggers MobileToolbar's deferred (second) render pass when the bar is
 * closed — which is the common case and was adding latency to typing.
 */
function DeferredAiSuggestBar({
  inputText,
  onExecute,
  onClose,
}: {
  inputText: string;
  onExecute: (command: string) => void;
  onClose: () => void;
}) {
  const deferredInputText = useDeferredValue(inputText);
  return <AiSuggestBar inputText={deferredInputText} onExecute={onExecute} onClose={onClose} />;
}

// [REQ:P0-007a] Floating Toolbar Component
// [REQ:P0-007b] Terminal Key/Chord Mapping

/** Max visible lines before the textarea stops growing. */
const MAX_VISIBLE_LINES = 4;
/** Approximate line height in px for the textarea. */
const LINE_HEIGHT_PX = 20;
/** Vertical padding the input group applies to the control, both sides.
 *  Kept as a number here because the height ceiling below is arithmetic,
 *  not a style — a token string cannot be added to a line count. */
const COMPOSER_PAD_BLOCK_PX = 8;
/** The first height at which the composer genuinely needs a second row.
 *
 *  Deliberately two lines, not one. Comparing against a single line looks
 *  right and is wrong: the control's own `min-block-size` (the group's size
 *  rung, 44px) floors `scrollHeight` above one line's 36px, so a one-line
 *  composer measures 44 and would read as grown forever. */
const GROWN_TEXTAREA_HEIGHT_PX = LINE_HEIGHT_PX * 2 + COMPOSER_PAD_BLOCK_PX * 2;
/** Max textarea height: MAX_VISIBLE_LINES * line-height + vertical padding. */
const MAX_TEXTAREA_HEIGHT = MAX_VISIBLE_LINES * LINE_HEIGHT_PX + COMPOSER_PAD_BLOCK_PX * 2;

type SendStatus = "sent" | "queued" | "sending" | "failed" | "idle";

/** Snapshot of a single unsent payload used by the pending-input pill. */
export interface PendingInputSnapshot {
  data: string;
  addedAt: number;
  intent: "typing" | "bulk_text" | "named_key";
  held?: boolean;
}

export interface MobileToolbarHandle {
  /** Append text to the command input (used by voice transcription on mobile). */
  appendText: (text: string) => void;
  /** Focus the command textarea. Used after mic permission is granted so the
   *  user lands in a useful input target instead of nowhere. */
  focusInput: () => void;
  voiceEditor: () => HTMLTextAreaElement | null;
  sendVoiceMessage: (settled?: (ok: boolean) => void, selected?: HTMLTextAreaElement) => void;
  /** Clear the command textarea and its draft persistence. */
  clearInput: () => void;
}

export interface MobileToolbarVoiceProps {
  supported?: boolean;
  preparing?: boolean;
  recording?: boolean;
  persistentMode?: boolean;
  listening?: boolean;
  passive?: boolean;
  transcribing?: boolean;
  error?: string | null;
  level?: number;
  activity?: VoiceActivitySnapshot;
  partialTranscript?: string;
  partialTranscriptRole?: "user" | "assistant" | null;
  backend?: string;
  capabilityReason?: string;
  operatorCommand?: string;
  onStart?: (opts?: StartRecordingOpts) => void;
  onPrepare?: () => void;
  onRequestVoiceMode?: (anchor: HTMLElement) => void;
  onStop?: () => void;
  onExitPassive?: () => void;
  commandSuggestion?: CommandSuggestion | null;
  onCommandConfirm?: (suggestion: CommandSuggestion) => void;
  onCommandDismiss?: (suggestion: CommandSuggestion) => void;
}

interface MobileToolbarProps {
  /**
   * Callback to inject input into the active terminal via the input
   * gate. Returns a typed GateResult: `sent` (queued stdin_ack),
   * `queued` (session not ready, ws closed, or paused by xterm mode),
   * or `rejected` (empty or disposed). The toolbar uses the result
   * to surface queued/paused states as distinct pill variants.
   */
  onInput: (data: string, intent: Exclude<InputIntent, "control">) => GateResult;
  /**
   * Subscribe to per-send settlement callbacks from the active terminal
   * socket. The draft is preserved during "sending" state and only cleared
   * after `ok === true` arrives; on `ok === false` the toolbar surfaces
   * "Send failed — retry" and restores the draft for editing.
   */
  subscribeInputSettled?: (cb: (offset: number, ok: boolean, reason?: string) => void) => () => void;
  /** Await settlement for the exact byte offset returned by onInput. */
  awaitOffset?: (offset: number, cb: InputSettlementCallback) => () => void;
  /** Subscribe to pending-queue-changed notifications for the unsent pill. */
  subscribePendingInput?: (cb: () => void) => () => void;
  /** Snapshot the active terminal's pending (unsent) input queue. */
  getPendingInputSnapshot?: () => readonly PendingInputSnapshot[];
  discardPendingInput?: (index: number) => void;
  discardAllPendingInput?: () => void;
  flushPendingInputNow?: () => void;
  /** Move focus to the active terminal (e.g. after submitting a command). */
  onFocusTerminal?: () => void;
  /** Active session ID for per-tab draft persistence. */
  goalControl?: import("./KeyComboPicker").GoalControl;
  activeSessionId?: string | null;
  /**
   * Shared per-session draft. When provided (by Workspace), the collapsed input
   * and the full-screen composer read/write ONE value and cannot diverge. When
   * omitted (standalone/tests), the toolbar owns a private draft instead.
   */
  draft?: ComposerDraft;
  /**
   * Open the full-screen composer for the active session. When provided, a
   * low-emphasis corner expand icon is shown on the textarea (terminal mode).
   */
  onExpandComposer?: () => void;
  /** Whether the toolbar is visible. */
  visible?: boolean;
  /** Voice state and callbacks are grouped to keep the toolbar boundary small. */
  voice?: MobileToolbarVoiceProps;
  onUploadImage?: (position: { x: number; y: number }) => void;
  /** Open the AI Command modal. Moved here from the floating toolbar on
   *  mobile because it's more accessible in the persistent bottom bar. */
  onOpenAi?: () => void;
  /** Execute a suggestion generated from the local input draft. */
  onAiSuggestExecute?: (command: string) => void;
  /** Whether TTS is currently playing audio on the active pane. */
  isTtsSpeaking?: boolean;
  /** Stop TTS playback. */
  onTtsStop?: () => void;
  /** Current view mode of the active pane. Terminal-specific keys are hidden in messages mode. */
  viewMode?: PaneViewMode;
}

export default forwardRef<MobileToolbarHandle, MobileToolbarProps>(function MobileToolbar({
  onInput,
  subscribeInputSettled,
  awaitOffset,
  subscribePendingInput,
  getPendingInputSnapshot,
  discardPendingInput,
  discardAllPendingInput,
  flushPendingInputNow,
  onFocusTerminal,
  goalControl,
  activeSessionId,
  draft: draftProp,
  onExpandComposer,
  visible = true,
  voice,
  onUploadImage,
  onOpenAi,
  onAiSuggestExecute,
  isTtsSpeaking,
  onTtsStop,
  viewMode = "terminal",
}, ref) {
  const { t } = useTranslation();
  const aiSuggestActive = useWorkspaceStore((state) => state.aiSuggestActive);
  const keyboardOpen = useWorkspaceStore((state) => state.keyboardOpen);
  const {
    supported: voiceSupported,
    preparing: voicePreparing,
    recording: voiceRecording,
    persistentMode: voicePersistentMode,
    listening: voiceListening,
    passive: voicePassive,
    transcribing: voiceTranscribing,
    error: voiceError,
    level: voiceLevel,
    activity: voiceActivity,
    partialTranscript: voicePartialTranscript,
    partialTranscriptRole: voicePartialTranscriptRole,
    backend: voiceBackend,
    capabilityReason: voiceCapabilityReason,
    operatorCommand: voiceOperatorCommand,
    onStart: onVoiceStart,
    onPrepare: onVoicePrepare,
    onRequestVoiceMode,
    onStop: onVoiceStop,
    onExitPassive: onVoiceExitPassive,
    commandSuggestion: voiceCommandSuggestion,
    onCommandConfirm: onVoiceCommandConfirm,
    onCommandDismiss: onVoiceCommandDismiss,
  } = voice ?? {};
  // Single-source the draft. When Workspace passes a shared draft, the collapsed
  // input and the full-screen composer read/write the same value; the private
  // fallback keeps the toolbar usable standalone (and in unit tests). Both hooks
  // run unconditionally (hooks rule) but only the selected one is wired up.
  const fallbackDraft = useComposerDraft(activeSessionId);
  const draft = draftProp ?? fallbackDraft;
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const composerGroupRef = useRef<HTMLDivElement>(null);

  // Whether the input is empty flips rarely — only at the first and last
  // character — so mirroring just that one boolean into state lets the Send
  // button change what it shows without reinstating the per-keystroke re-render
  // the uncontrolled textarea exists to avoid (setState bails on an equal bool).
  const [draftEmpty, setDraftEmpty] = useState(() => draft.getValue().length === 0);
  useEffect(() => {
    setDraftEmpty(draft.getValue().length === 0);
    return draft.subscribe((change) => { setDraftEmpty(change.value.length === 0); });
  }, [draft]);
  // A staged (typed-but-unsubmitted) send is what an empty-box press submits;
  // the button says so. Re-renders only when this boolean flips.
  const hasStagedSend = useConversationStore((state) => {
    const list = activeSessionId ? state.echoes[activeSessionId] : undefined;
    return list != null && list.length > 0 && list[list.length - 1]?.state === "staged";
  });

  // The textarea is UNCONTROLLED: the DOM owns the live value and the shared
  // draft mirrors it. Typing therefore never calls setState, so a keystroke
  // doesn't re-render the toolbar — that controlled round-trip was the main
  // cause of mobile typing lag. (Backspace is likewise left entirely to the
  // browser, which natively handles tap-to-delete and hold-to-repeat in any
  // textarea.) React state is used only for things that must re-render: the
  // AI-suggest draft (below) and send status.

  // The AI-suggest bar needs the live draft to render suggestions, which means
  // re-rendering on each keystroke — but ONLY while it's open. We mirror the
  // draft into state guarded by an `aiSuggestActive` ref so normal typing (bar
  // closed, the common case) stays state-free and lag-free.
  const [aiInputText, setAiInputText] = useState(() => draft.getValue());
  const aiSuggestActiveRef = useRef(false);
  useEffect(() => {
    aiSuggestActiveRef.current = !!aiSuggestActive;
    if (aiSuggestActive) setAiInputText(draft.getValue());
  }, [aiSuggestActive, draft]);

  // Auto-resize the textarea to fit its content (up to MAX_TEXTAREA_HEIGHT).
  const liveAgent = voiceBackend === "agent" && Boolean(voicePreparing || voiceRecording || voiceListening);

  // Reset to "auto" first so scrollHeight reflects the natural content height,
  // then only write back when it actually changed to avoid a redundant layout.
  const resizeTextarea = useCallback(() => {
    const el = textareaRef.current;
    if (!el) return;
    el.style.height = "auto";
    const target = Math.min(el.scrollHeight, MAX_TEXTAREA_HEIGHT);
    const next = `${target}px`;
    if (el.style.height !== next) el.style.height = next;

    // Tell the field shell it has grown, so the send and expand actions leave
    // their fixed lane and take a row beneath the text. The group cannot work
    // this out for itself — only this component knows what one row means here.
    //
    // Written straight to the node rather than through state: this runs on
    // every keystroke, and a `useState` here would put back exactly the
    // per-keystroke render the composer was reworked to remove. React never
    // rendered this attribute, so it leaves it alone on subsequent renders.
    const group = composerGroupRef.current;
    if (!group) return;
    const grown = target >= GROWN_TEXTAREA_HEIGHT_PX;
    if (grown === (group.getAttribute("data-grown") === "true")) return;
    if (grown) group.setAttribute("data-grown", "true");
    else group.removeAttribute("data-grown");
  }, []);

  // Track the live value + caret as the user types. No setState in the common
  // path → no re-render per keystroke. The shared draft notifies peer surfaces.
  const handleTextareaChange = useCallback((e: React.ChangeEvent<HTMLTextAreaElement>) => {
    draft.handleChange(e.currentTarget);
    resizeTextarea();
  }, [draft, resizeTextarea]);

  // Size the textarea to its initial draft once on mount.
  useEffect(() => {
    resizeTextarea();
  }, [resizeTextarea]);

  // Reseed the textarea from the shared draft whenever ANOTHER surface changes
  // it (the composer typing, voice insertion, clear, session reload). We skip
  // reseeding during our own typing (reason "input" while this textarea is
  // focused) so we never clobber the live caret. The AI-suggest mirror follows
  // the draft here so it stays state-free until the bar is open.
  useEffect(() => {
    return draft.subscribe((change) => {
      const el = textareaRef.current;
      const isOwnTyping = change.reason === "input" && el != null && document.activeElement === el;
      if (el && !isOwnTyping) {
        if (el.value !== change.value) el.value = change.value;
        if (change.caret != null) {
          try {
            el.setSelectionRange(change.caret, change.caret);
          } catch {
            // The textarea may be detached during teardown; ignore.
          }
        }
        resizeTextarea();
      }
      if (aiSuggestActiveRef.current) setAiInputText(change.value);
    });
  }, [draft, resizeTextarea]);

  const [sendStatus, setSendStatus] = useState<SendStatus>("idle");
  const [snippetPickerOpen, setSnippetPickerOpen] = useState(false);
  /** Draft snapshot taken at submit time; restored on ack failure. */
  const pendingSendRef = useRef<{ draft: string } | null>(null);
  /** Unsubscribe for the current in-flight settlement subscription. */
  const settlementUnsubRef = useRef<(() => void) | null>(null);
  const [pendingInputEntries, setPendingInputEntries] = useState<readonly PendingInputSnapshot[]>([]);
  const [pillOpen, setPillOpen] = useState(false);
  const toolbarPrefs = useWorkspaceStore((s) => s.toolbarPrefs);
  const modifiers = useWorkspaceStore((s) => s.modifiers);
  const toggleModifier = useWorkspaceStore((s) => s.toggleModifier);
  const clearModifiers = useWorkspaceStore((s) => s.clearModifiers);
  const statusTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Clear status timer on unmount
  useEffect(() => {
    return () => {
      if (statusTimerRef.current !== null) clearTimeout(statusTimerRef.current);
      settlementUnsubRef.current?.();
      settlementUnsubRef.current = null;
    };
  }, []);

  // Keep the pending-input pill in sync with the active terminal's queue.
  useEffect(() => {
    if (!subscribePendingInput || !getPendingInputSnapshot) {
      setPendingInputEntries([]);
      return;
    }
    const sync = () => setPendingInputEntries(getPendingInputSnapshot());
    sync();
    const unsub = subscribePendingInput(sync);
    return () => {
      unsub();
    };
  }, [subscribePendingInput, getPendingInputSnapshot]);

  const showStatus = useCallback((status: SendStatus) => {
    setSendStatus(status);
    if (statusTimerRef.current !== null) clearTimeout(statusTimerRef.current);
    if (status !== "idle") {
      statusTimerRef.current = setTimeout(() => {
        statusTimerRef.current = null;
        setSendStatus("idle");
      }, 2500);
    }
  }, []);

  const handleKey = useCallback(
    (key: ToolbarKey) => {
      const mods = useWorkspaceStore.getState().modifiers;
      const { data, consumed } = applyModifiers(key.input, mods);
      onInput(data, "typing");
      if (consumed) clearModifiers();
      // Re-focus the terminal after sending the key. On mobile, rapid taps can
      // cause the browser to blur the terminal (moving activeElement to body),
      // which dismisses the virtual keyboard. Since the user is actively pressing
      // toolbar keys, they clearly want to interact with the terminal, so
      // restoring focus is always correct here. This does NOT focus the
      // MobileToolbar's textarea — it focuses the xterm.js terminal.
      onFocusTerminal?.();
    },
    [onInput, clearModifiers, onFocusTerminal],
  );

  /**
   * Subscribe to the next single settlement event from the terminal socket.
   * The subscription auto-unsubscribes after it fires once — subsequent
   * acks from other senders (e.g. xterm direct keystrokes) are ignored.
   */
  // This device's sends, for the History control (localStorage, never synced).
  const { entries: historyEntries, push: pushHistory, clear: clearHistory } = useCommandHistory();

  const sendDraft = useCallback((pressEnter: boolean, resendText?: string, settled?: (ok: boolean) => void) => {
    // When the text box is exactly empty (length 0, NOT whitespace-only),
    // act as an Enter key press. This lets mobile users tap Send twice to
    // type a command and then confirm it with Enter — a very common pattern
    // when using interactive CLI tools like Claude Code. Whitespace-only
    // input is intentionally NOT treated as empty so it can still be
    // submitted verbatim (some programs interpret whitespace input).
    // A resend from history types that text and leaves the draft alone.
    const fromDraft = resendText === undefined;
    const draftText = resendText ?? draft.getValue();
    if (draftText.length === 0) {
      // Empty box: a press is an Enter. If a staged send is sitting in the
      // terminal, submit it (queued when the agent is already working).
      const sentFrom = draft.getSessionId();
      onInput(ENTER_KEY.input, "typing");
      if (sentFrom) {
        const agentBusy = useSessionActivityStore.getState().activities[sentFrom]?.state === "working";
        useConversationStore.getState().markSubmitted(sentFrom, { agentBusy });
      }
      onFocusTerminal?.();
      return;
    }

    const mods = useWorkspaceStore.getState().modifiers;
    const hasModifier = mods.ctrl || mods.alt || mods.shift;
    let dataToSend: string;

    if (hasModifier) {
      // With modifiers active, apply them to the input text character by character
      // (useful for combos like Ctrl+C, Ctrl+Alt+2, etc.)
      const { data } = applyModifiers(draftText, mods);
      dataToSend = data;
      clearModifiers();
    } else {
      // Send exactly what the user typed — no appended newline.
      // The user can explicitly include a newline via the Enter toolbar key
      // if needed. Appending one automatically caused unwanted extra blank
      // lines in the terminal output.
      dataToSend = draftText;
    }

    // Snapshot the draft so we can restore it on ack failure. The draft
    // is kept visible during "sending" state; the ack resolution path
    // (below) decides whether to clear it.
    pendingSendRef.current = fromDraft ? { draft: draftText } : null;
    // Snapshot the session too: the ack can settle after the user switches
    // sessions, and the clear below must target the session we sent from.
    const sentFrom = draft.getSessionId();

    const result = onInput(dataToSend, "bulk_text");

    if (result.status === "rejected") {
      // "empty" cannot occur here (draft.length > 0 checked above);
      // "disposed" means the pane has torn down. In either case the
      // draft should stay visible and no status change is needed.
      pendingSendRef.current = null;
      settled?.(false);
      return;
    }

    // "Send and press Enter", the explicit long-press gesture: Enter follows
    // the text on the same ordered lane. A plain Send never presses Enter.
    const enter = pressEnter && (!settled || result.status === "sent") ? onInput(ENTER_KEY.input, "typing") : undefined;
    if (settled && enter?.status !== "sent") {
      pendingSendRef.current = null;
      showStatus("failed");
      settled(false);
      return;
    }

    if (result.status === "queued") {
      pendingSendRef.current = null;
      // The input was not sent immediately. Reason tells us why:
      //   - "not-ready"  — session_ready hasn't arrived; flushes later.
      //   - "ws-closed"  — socket is reconnecting; flushes on next open.
      //   - "paused"     — an explicit higher-level pause held it back.
      // Preserve the draft (user sees the pending-input pill).
      settled?.(false);
      showStatus("queued");
      onFocusTerminal?.();
      return;
    }

    // Frame was handed to the WS stack. Wait for stdin_ack before clearing.
    setSendStatus("sending");
    if (statusTimerRef.current !== null) {
      clearTimeout(statusTimerRef.current);
      statusTimerRef.current = null;
    }

    const finalizeSuccess = () => {
      pendingSendRef.current = null;
      if (fromDraft && (draft.getSessionId() !== sentFrom || draft.getValue() === draftText)) draft.reset(sentFrom);
      showStatus("sent");
      // Messages shows the send until the harness records it, and this device
      // keeps it in history. A modifier combo is a keystroke, not a message.
      if (!hasModifier) {
        if (sentFrom) {
          const agentBusy = useSessionActivityStore.getState().activities[sentFrom]?.state === "working";
          // Send-and-Enter submits immediately; a plain send stays staged.
          useConversationStore.getState().addEcho(sentFrom, { text: draftText, submitted: pressEnter, agentBusy });
        }
        pushHistory(draftText);
      }
    };

    const finalizeFailure = () => {
      pendingSendRef.current = null;
      // Draft is still in the textarea (we never cleared it); just surface
      // the failure so the user can retry by pressing Send again.
      showStatus("failed");
    };

    if (awaitOffset) {
      settlementUnsubRef.current?.();
      settlementUnsubRef.current = awaitOffset(settled && enter?.status === "sent" ? enter.offset : result.offset, (ok) => {
        settled?.(ok);
        settlementUnsubRef.current = null;
        if (ok) finalizeSuccess();
        else finalizeFailure();
      });
    } else {
      // No settlement seam available (legacy caller wiring) — fall back
      // to the optimistic behavior so we don't strand the draft.
      finalizeSuccess();
    }

    // The Portal editor session is revoked on blur. Preserve it across
    // acknowledged Messages sends, even if the terminal focus is deferred.
    if (!settled) onFocusTerminal?.();
  }, [onInput, draft, showStatus, onFocusTerminal, clearModifiers, awaitOffset, pushHistory]);

  useImperativeHandle(ref, () => ({
    appendText: (text: string) => {
      draft.appendAtCaret(text, "speech");
    },
    focusInput: () => {
      textareaRef.current?.focus();
    },
    voiceEditor: () => textareaRef.current,
    sendVoiceMessage: (settled, selected) => {
      const field = textareaRef.current;
      const mods = useWorkspaceStore.getState().modifiers;
      const voiceSelected = settled && selected && selected === field &&
        selected.dataset.portalVoice === "selected" && document.activeElement === document.body;
      if (!field || (!voiceSelected && field !== document.activeElement) || field.readOnly || viewMode !== "messages"
        || !activeSessionId || draft.getSessionId() !== activeSessionId || !draft.getValue().trim()
        || hasStagedSend || sendStatus === "sending" || pendingSendRef.current || pendingInputEntries.length
        || mods.ctrl || mods.alt || mods.shift || (settled && !awaitOffset)) {
        settled?.(false);
        return;
      }
      sendDraft(true, undefined, settled);
      if (!voiceSelected) field.focus();
    },
    clearInput: () => {
      draft.reset();
    },
  }), [draft, viewMode, activeSessionId, hasStagedSend, sendStatus, pendingInputEntries, sendDraft, awaitOffset]);

  const submitCommand = useCallback(() => { sendDraft(false); }, [sendDraft]);

  // Long-press (or right-click) on Send offers "Send and press Enter". A touch
  // tap sends through onTap and the click that follows it is dropped; mouse and
  // keyboard activation send through the click.
  const [sendMenuOpen, setSendMenuOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const sendButtonRef = useRef<HTMLButtonElement>(null);
  const openSendMenu = useCallback(() => { setSendMenuOpen(true); }, []);
  const sendPress = usePressGesture<"send">({ onTap: submitCommand, onLongPress: openSendMenu });
  const sendGesture = sendPress.getGestureHandlers("send");
  const { shouldSuppressClick: shouldSuppressSendClick } = sendPress;
  const handleSendClick = useCallback(() => {
    if (shouldSuppressSendClick("send")) return;
    submitCommand();
  }, [shouldSuppressSendClick, submitCommand]);

  // ── Toolbar composition ────────────────────────────────────────────────
  // The arrangement is computed, not written. `layoutToolbar` decides which
  // controls fit the user's row budget at the width we actually have; the same
  // call with a simulated width drives the settings preview.
  const [keysAreaRef, measuredWidth] = useElementWidth();

  const voiceAvailable = Boolean(onVoiceStart && onVoiceStop);

  /** Controls whose feature is not wired up this render claim no width. */
  const unavailable = useMemo<ToolbarControlId[]>(() => {
    const ids: ToolbarControlId[] = [];
    if (!onOpenAi) ids.push("ai");
    if (!onUploadImage) ids.push("image");
    if (!voiceAvailable) ids.push("mic");
    return ids;
  }, [onOpenAi, onUploadImage, voiceAvailable]);

  const layout = useMemo(
    () => layoutToolbar(toolbarPrefs, measuredWidth ?? INITIAL_TOOLBAR_WIDTH_PX, {
      view: viewMode,
      compactSpacing: keyboardOpen,
      unavailable,
    }),
    [toolbarPrefs, measuredWidth, viewMode, unavailable, keyboardOpen],
  );

  const controlLabels = useMemo<Record<string, string>>(() => ({
    more: t(strings.mobileToolbar.controls.more),
    modifiers: t(strings.mobileToolbar.controls.modifiers),
    special: t(strings.mobileToolbar.controls.special),
    arrows: t(strings.mobileToolbar.controls.arrows),
    mic: t(strings.mobileToolbar.controls.mic),
    image: t(strings.mobileToolbar.uploadImageTitle),
    ai: t(strings.mobileToolbar.aiCommandTitle),
    snippets: t(strings.snippets.picker.title),
    history: t(strings.sentHistory.control),
  }), [t]);

  const voiceProps = useMemo(() => (voiceAvailable && onVoiceStart && onVoiceStop ? {
    supported: voiceSupported ?? false,
    isPreparing: voicePreparing ?? false,
    isRecording: voiceRecording ?? false,
    persistentMode: voicePersistentMode ?? false,
    isListening: voiceListening ?? false,
    isPassive: voicePassive ?? false,
    isTranscribing: voiceTranscribing ?? false,
    error: voiceError ?? null,
    audioLevel: voiceLevel,
    voiceActivity: voiceActivity,
    backend: voiceBackend,
    capabilityReason: voiceCapabilityReason,
    operatorCommand: voiceOperatorCommand,
    onPrepare: onVoicePrepare,
    onRequestVoiceMode,
    onStart: onVoiceStart,
    onStop: onVoiceStop,
    onExitPassive: onVoiceExitPassive,
  } : undefined), [
    voiceAvailable, voicePreparing, voiceRecording, voicePersistentMode, voiceListening,
    voicePassive, voiceTranscribing, voiceError, voiceLevel, voiceActivity, voiceBackend,
    voiceCapabilityReason, voiceOperatorCommand,
    onVoicePrepare, onVoiceStart, onVoiceStop, onVoiceExitPassive, onRequestVoiceMode,
  ]);

  /**
   * Controls that are not on the surface — hidden by the user, or pushed out by
   * the budget. They are the reason More is pinned: this list is what would
   * otherwise be unreachable.
   */
  const offToolbarSpecs = useMemo<ToolbarControlSpec[]>(() => {
    const seated = new Set<ToolbarControlId>(layout.rows.flatMap((row) => row.slots.map((s) => s.id)));
    if (layout.dpad) seated.add("arrows");
    return TOOLBAR_CONTROLS.filter((spec) => (
      !spec.pinned
      && !unavailable.includes(spec.id)
      && !(viewMode === "messages" && spec.terminalOnly)
      && !seated.has(spec.id)
    ));
  }, [layout, unavailable, viewMode]);

  const baseControlContext = useMemo<Omit<ToolbarControlContext, "moreTrigger">>(() => ({
    onKey: handleKey,
    modifiers,
    toggleModifier,
    onOpenAi,
    aiSuggestActive,
    onUploadImage,
    onOpenSnippets: () => { setSnippetPickerOpen(true); },
    onOpenHistory: () => { setHistoryOpen(true); },
    voice: voiceProps,
    labels: controlLabels,
  }), [handleKey, modifiers, toggleModifier, onOpenAi, aiSuggestActive, onUploadImage, voiceProps, controlLabels]);

  // Rendered inside the More sheet at comfortable targets. Same renderer as the
  // toolbar, so a control behaves identically wherever it is reached from.
  const offToolbarControls = useMemo(() => offToolbarSpecs.map((spec) => ({
    id: String(spec.id),
    label: controlLabels[spec.id] ?? String(spec.id),
    node: renderToolbarControl(
      { id: spec.id, spec, width: SHEET_METRICS.unit, fill: false },
      // A control can be in the strip and the sheet at once; the prefix keeps
      // the two copies distinguishable.
      { ...baseControlContext, testIdPrefix: "more-" },
      SHEET_METRICS,
    ),
  })), [offToolbarSpecs, controlLabels, baseControlContext]);

  const controlContext = useMemo<ToolbarControlContext>(() => ({
    ...baseControlContext,
    moreTrigger: ({ className, style, label }) => (
      <KeyComboPicker
        onInput={onInput}
        onFocusTerminal={onFocusTerminal}
        triggerClassName={className}
        triggerStyle={style}
        triggerLabel={label}
        goalControl={goalControl}
        offToolbarControls={offToolbarControls}
        showKeyCombos={viewMode === "terminal"}
      />
    ),
  }), [baseControlContext, onInput, onFocusTerminal, offToolbarControls, goalControl, viewMode]);

  const snippetAutoValues = useMemo<Record<string, string>>(
    () => ({ session: activeSessionId ?? "" }),
    [activeSessionId],
  );
  if (!visible) return null;

  // What a Send press will do right now, so the button can show it rather than
  // leaving the two-stage "tap to type, tap to submit" behaviour invisible.
  //   send   — there is text; it goes to the terminal.
  //   submit — the box is empty and a staged send is waiting; Enter submits it.
  //   enter  — the box is empty with nothing staged; Enter still fires, muted.
  const sendMode: "voice" | "sending" | "send" | "submit" | "enter" =
    liveAgent ? "voice"
      : sendStatus === "sending" ? "sending"
        : !draftEmpty ? "send"
          : hasStagedSend ? "submit"
            : "enter";
  const sendLabel =
    sendMode === "voice" ? t(strings.agentVoice.end)
      : sendMode === "sending" ? t(strings.mobileToolbar.statusSending)
        : sendMode === "submit" ? t(strings.mobileToolbar.submitPendingTitle)
          : sendMode === "enter" ? t(strings.mobileToolbar.enterTitle)
            : t(strings.mobileToolbar.sendTitle);

  return (
    <div
      data-testid="mobile-toolbar"
      data-keyboard-open={keyboardOpen}
      // The toolbar is the app's bottom edge, so it alone reserves the home
      // indicator. --wc-safe-bottom is 0px whenever the app does not reach the
      // screen's bottom (keyboard up, or a viewport that stops short), so this
      // never stacks on a gap the platform already left.
      className="wc-chrome-surface-raised flex shrink-0 flex-col border-t border-wc-default touch-manipulation ps-[max(0.25rem,var(--wc-safe-left,0px))] pe-[max(0.25rem,var(--wc-safe-right,0px))] pb-[var(--wc-safe-bottom,0px)]"
    >
      {/* Pending-input pill — visible whenever the terminal's stdin queue is non-empty.
          Clicking it toggles a disclosure listing truncated payloads and oldest age. */}
      {pendingInputEntries.length > 0 && (
        <div
          data-testid="pending-input-pill"
          className="flex flex-col border-b border-wc-default bg-wc-surface-raised/80 px-2 py-1 text-[11px] text-yellow-300"
        >
          <button
            type="button"
            onPointerDown={(e) => e.preventDefault()}
            onClick={() => setPillOpen((v) => !v)}
            className="flex items-center justify-between gap-2 text-start"
            title={t(strings.mobileToolbar.showUnsentTitle)}
          >
            <span>
              ⏳ {t(strings.mobileToolbar.unsentCount, { count: pendingInputEntries.length })}
              {(() => {
                const oldest = pendingInputEntries.reduce(
                  (min, e) => (min === null || e.addedAt < min ? e.addedAt : min),
                  null as number | null,
                );
                if (oldest === null) return null;
                const ageSec = Math.max(0, Math.floor((Date.now() - oldest) / 1000));
                return <span className="ms-1 text-wc-text-muted">{t(strings.mobileToolbar.unsentOldest, { seconds: ageSec })}</span>;
              })()}
            </span>
            <span className="text-wc-text-muted">{pillOpen ? "▾" : "▸"}</span>
          </button>
          {pillOpen && (
            <div data-testid="pending-input-disclosure" className="mt-1 flex flex-col gap-1">
              <ul className="max-h-24 overflow-y-auto font-mono text-[10px] text-wc-text-secondary">
                {pendingInputEntries.map((entry, idx) => {
                  const truncated = entry.data.length > 60 ? entry.data.slice(0, 60) + "…" : entry.data;
                  const ageSec = Math.max(0, Math.floor((Date.now() - entry.addedAt) / 1000));
                  return (
                    <li key={idx} className="truncate">
                      <span className="text-wc-text-muted">[{ageSec}s]</span>{" "}
                      {entry.held && <span className="me-1 text-amber-300">held</span>}
                      {decodeInputLabel(truncated).map((label, labelIndex) => (
                        <span key={labelIndex} className={label.kind === "key" ? "me-1 rounded bg-wc-surface-input px-1" : ""}>
                          {label.kind === "text" ? `“${label.label}”` : label.label}
                        </span>
                      ))}
                      {discardPendingInput && <button type="button" className="ms-2 text-wc-text-muted hover:text-red-300" aria-label={`Discard pending input ${idx + 1}`} onClick={() => discardPendingInput(idx)}>×</button>}
                    </li>
                  );
                })}
              </ul>
              <div className="flex gap-2 text-[10px]">
                {discardAllPendingInput && <button type="button" className="rounded border border-wc-default px-1.5 py-0.5 hover:bg-wc-surface-input" aria-label="Discard all pending input" onClick={discardAllPendingInput}>Discard all</button>}
                {flushPendingInputNow && <button type="button" className="rounded border border-wc-default px-1.5 py-0.5 hover:bg-wc-surface-input" aria-label="Send pending input now" onClick={flushPendingInputNow}>Send now</button>}
              </div>
            </div>
          )}
        </div>
      )}
      {/* Voice command suggestion bar */}
      {voiceCommandSuggestion && onVoiceCommandConfirm && onVoiceCommandDismiss && (
        <VoiceCommandSuggestion
          suggestion={voiceCommandSuggestion}
          onConfirm={onVoiceCommandConfirm}
          onDismiss={onVoiceCommandDismiss}
        />
      )}
      {aiSuggestActive && onAiSuggestExecute && (
        <DeferredAiSuggestBar
          inputText={aiInputText}
          onExecute={onAiSuggestExecute}
          onClose={() => onOpenAi?.()}
        />
      )}
      {/* Command input row */}
      <div className={cn("flex items-end gap-0.5 px-1", keyboardOpen ? "py-0.5" : "py-1")}>
        <div className="flex min-w-0 flex-1 flex-col">
          {/* Uncontrolled: the DOM owns the value (mirrored into the shared
              draft), so typing and native backspace never re-render the toolbar. */}
          {/* One field, three parts. The group owns the border, the surface
              and the focus ring; the textarea, the expand affordance and the
              send action all live inside that single outline.
              `--rcl-group-pad` is the group's own seam for its inline gutter,
              so the mirror below and the textarea it draws for read their
              padding from one value instead of two hand-matched ones. */}
          <ToolbarComposerGroup ref={composerGroupRef} testId="mobile-command-group">
            <InputGroup.Field>
              {/* The mirror sits behind the textarea, so the textarea stays
                  transparent — an opaque one would paint over the very text
                  this is meant to reveal. */}
              <InterimTranscriptOverlay
                draft={draft}
                interim={voicePartialTranscript ?? ""}
                speakerRole={voicePartialTranscriptRole}
                liveAgent={liveAgent}
                connecting={voicePreparing}
                textareaRef={textareaRef}
                className="box-border px-[var(--rcl-group-pad)] py-[var(--space-2xs)] text-base leading-5 text-wc-text-primary"
                testId="mobile-interim-overlay"
              />
              <Textarea
                ref={textareaRef}
                data-testid="mobile-command-input"
                defaultValue={draft.getValue()}
                onChange={handleTextareaChange}
                onFocus={(e) => draft.trackSelection(e.currentTarget)}
                onSelect={(e) => draft.trackSelection(e.currentTarget)}
                onBlur={(e) => draft.trackSelection(e.currentTarget)}
                inputMode="text"
                autoComplete="off"
                autoCorrect="on"
                spellCheck={false}
                rows={1}
                aria-label={t(strings.mobileToolbar.placeholder)}
                readOnly={liveAgent}
                tabIndex={liveAgent ? -1 : undefined}
                aria-hidden={liveAgent || undefined}
                placeholder={liveAgent || voicePartialTranscript ? "" : t(strings.mobileToolbar.placeholder)}
                // Border, background, radius and padding are the group's now.
                // `text-base` stays: 16px is what stops iOS zooming the
                // viewport on focus, and the group deliberately leaves `font`
                // alone so this class still wins.
                className={cn(
                  "relative z-10 text-base caret-wc-text-primary",
                  liveAgent && "pointer-events-none opacity-0",
                  "overflow-y-auto overflow-x-hidden",
                  // Hand the glyphs to the mirror while a hypothesis is on
                  // screen so settled and unsettled text cannot double up.
                  voicePartialTranscript ? "text-transparent" : "text-wc-text-primary",
                )}
                style={{
                  color: voicePartialTranscript ? "transparent" : "rgb(var(--wc-text-primary))",
                  lineHeight: `${LINE_HEIGHT_PX}px`,
                  minHeight: liveAgent ? "4.75rem" : undefined,
                  maxHeight: `${MAX_TEXTAREA_HEIGHT}px`,
                }}
              />
            </InputGroup.Field>
            {/* Always-visible, low-emphasis corner affordance that expands the
                draft into the full-screen composer. It holds the top corner
                rather than the vertical centre because a growing field keeps
                its top edge still — `align="start"` is that decision, stated. */}
            {onExpandComposer && (
              <InputGroup.Action align="start" testId="expand-toggle-slot">
                <IconButton
                  type="button"
                  data-testid="expand-toggle"
                  aria-label={t(strings.mobileToolbar.expandComposerTitle)}
                  onPointerDown={(e) => e.preventDefault()}
                  onClick={onExpandComposer}
                  shape="rounded"
                  surface="ghost"
                  // `lg` renders a 24px glyph; this affordance has always been a
                  // 16px icon sitting inside the composer's trailing gutter.
                  size="sm"
                  title={t(strings.mobileToolbar.expandComposerTitle)}
                >
                  <Maximize2 aria-hidden className="h-4 w-4" />
                </IconButton>
              </InputGroup.Action>
            )}
            {/* Send lives inside the field rather than beside it, pinned to the
                bottom: on one line that is indistinguishable from centred, and
                at four lines it is the only anchor that stays next to the text
                and the thumb.

                It is filled unconditionally and never dimmed on an empty draft.
                The chat-app convention would be wrong here — an empty send is
                not a no-op, it sends Enter (see submitCommand), so dimming it
                would signal "nothing to do" about a control that does. */}
            <InputGroup.Action align="end" testId="mobile-command-submit-slot">
              <IconButton
                ref={sendButtonRef}
                type="button"
                data-testid="mobile-command-submit"
                data-send-mode={sendMode}
                aria-label={sendLabel}
                title={sendLabel}
                tabIndex={-1}
                shape="circle"
                surface="solid"
                size="sm"
                // Muted only in "enter": the box is empty and nothing is known
                // to be staged, so a press still fires Enter but makes no claim
                // that there is a message to submit.
                className={cn(sendMode === "enter" && "opacity-60")}
                onPointerDown={(e) => {
                  e.preventDefault();
                  if (!liveAgent) sendGesture.onPointerDown(e);
                }}
                onPointerCancel={sendGesture.onPointerCancel}
                onContextMenu={liveAgent ? (event) => { event.preventDefault(); } : sendGesture.onContextMenu}
                onClick={liveAgent ? onVoiceStop : handleSendClick}
              >
                {/* "sending" renders as an inline spinner in the button itself
                    rather than a label below the textarea — the label changed
                    the toolbar's height on every send, forcing a costly
                    terminal resize/reflow. */}
                {sendMode === "voice" ? <Square aria-hidden className="h-4 w-4" />
                  : sendMode === "sending" ? <Loader2 data-testid="send-status-sending" aria-hidden className="h-4 w-4 animate-spin" />
                    : sendMode === "send" ? <SendHorizontal aria-hidden className="h-4 w-4" />
                      : <CornerDownLeft data-testid="send-mode-enter" aria-hidden className="h-4 w-4" />}
              </IconButton>
            </InputGroup.Action>
          </ToolbarComposerGroup>
          <ContextMenu
            open={sendMenuOpen}
            onOpenChange={setSendMenuOpen}
            anchorRef={sendButtonRef}
            placement="bottom-end"
            title={t(strings.sendMenu.title)}
            closeLabel={t(strings.handoff.close)}
            testId="mobile-send-menu"
            items={[{
              id: "send-and-enter",
              label: t(strings.sendMenu.sendAndEnter),
              testId: "mobile-send-and-enter",
              onSelect: () => {
                setSendMenuOpen(false);
                sendDraft(true);
              },
            }]}
          />
          {sendStatus === "queued" && (
            <span data-testid="send-status-queued" className="px-1 text-[10px] text-yellow-400">
              {t(strings.mobileToolbar.statusQueued)}
            </span>
          )}
          {sendStatus === "failed" && (
            <span data-testid="send-status-failed" className="px-1 text-[10px] text-red-400">
              {t(strings.mobileToolbar.statusFailed)}
            </span>
          )}
        </div>
      </div>
      {/* Toolbar keys area.
         Focus-preservation strategy (multiple layers to handle browser inconsistencies):
         1. tabIndex={-1} on buttons: makes them non-focusable so they can't steal focus.
         2. onPointerDown preventDefault on buttons: prevents default pointer focus behavior.
         3. onMouseDown preventDefault on container: catches mobile compatibility mouse
            events that slip through the pointerdown handler on rapid double-taps.
         4. select-none: prevents double-tap text selection which can blur the terminal.
         5. handleKey calls onFocusTerminal: restores terminal focus as a safety net
            in case the browser still manages to blur the terminal despite layers 1-4. */}
      <div ref={keysAreaRef} className="relative min-w-0">
        <ToolbarSurface
          testId={viewMode === "messages" ? "messages-toolbar-actions" : "toolbar-keys-area"}
          layout={layout}
          ctx={controlContext}
          onMouseDown={(e) => e.preventDefault()}
        />
      </div>
      {snippetPickerOpen && <SnippetPicker open onClose={() => setSnippetPickerOpen(false)} autoValues={snippetAutoValues} onInsert={async (text) => { draft.appendAtCaret(text); }} />}
      <SentHistorySheet
        open={historyOpen}
        entries={historyEntries}
        onClose={() => { setHistoryOpen(false); }}
        onInsert={(text) => { draft.appendAtCaret(text); }}
        onSend={(text) => { sendDraft(false, text); }}
        onClear={clearHistory}
      />
    </div>
  );
});

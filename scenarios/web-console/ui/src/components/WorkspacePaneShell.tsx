import { CommandActions } from "./CommandActions";
import { lazy, memo, Profiler, Suspense, useCallback, useEffect, useRef, type CSSProperties, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { strings } from "../consts/strings";
import { BrowserAccessPrompt } from "../features/desktop/BrowserAccessPrompt";
import { PlanLimitContinuation } from "./continuation/PlanLimitContinuation";
import { useMessagesViewStore, type PaneViewMode } from "../stores/useMessagesViewStore";
import type { PaneMetadata } from "../stores/useWorkspaceStore";
import type { PlaybackFocusRequest, PlaybackVersion } from "../domains/tts-playback/types";
import type { ConversationEvent } from "../api/conversation";
import type { TerminalPaneHandle } from "./TerminalPane";
import { ENTER_KEY } from "../consts/toolbar-keys";
import { onProfilerRender } from "../lib/profiler";
import ErrorBoundary from "./AppErrorBoundary";
import TerminalPane from "./TerminalPane";
const MessagesPane = lazy(() => import("./MessagesPane").then((m) => { console.log("MP_MODULE_RESOLVED", typeof m.default); return m; }).catch((e) => { console.error("MP_MODULE_FAILED", e); throw e; }));
import type { PreviewSourceContext } from "@vrooli/file-viewer";
import type { SummarizationLevel } from "./tts/PlaybackModeControl";

interface WorkspacePaneShellProps {
  onRestarted?: (sessionId: string) => void;
  paneMeta: PaneMetadata;
  isActive: boolean;
  isVisible?: boolean;
  isTtsSpeaking: boolean;
  activeSpeakingEventId: string | null;
  loadingEventId: string | null;
  summarizeLevel: SummarizationLevel;
  summarizingEventId: string | null;
  getSummarizeError: (eventId: string) => string | null;
  onClearSummarizeError: (eventId: string) => void;
  onToggleSummarized: (sessionId: string, eventId: string, useSummarized: boolean) => void;
  onChangeLevel: (sessionId: string, eventId: string, level: SummarizationLevel) => void;
  selectedVersionForEvent: (sessionId: string, event: ConversationEvent) => PlaybackVersion;
  playbackFocusRequest: PlaybackFocusRequest | null;
  /** Open the handoff composer from this pane, with a payload. */
  onHandoff: (sessionId: string, payload: string) => void;
  /** Stage message text in the active live session's full-screen composer. */
  onSendToComposer?: (text: string) => void;
  onToggleView: (sessionId: string, viewMode: PaneViewMode) => void;
  /** Notifies when this pane is mid view-switch so the shared toolbar can show loading. */
  onViewSwitchPendingChange?: (sessionId: string, pending: boolean) => void;
  messagesToolbarTrailingAction?: ReactNode;
  onTerminalExit: (sessionId: string) => void;
  onTerminalRef: (sessionId: string, handle: TerminalPaneHandle | null) => void;
  onVoiceStart?: () => void;
  onVoiceStop?: () => void;
  onTtsSpeakingChange: (sessionId: string, speaking: boolean) => void;
  onTtsBackendReasonChange?: (sessionId: string, reason: string) => void;
  onSpeakingEventChange: (sessionId: string, eventId: string | null) => void;
  onConversationEventReceived: (
    sessionId: string,
    event: ConversationEvent,
    sendAck: (stage: string, message?: string, backend?: string) => void,
  ) => void;
  onNeedsUnlock: (payload: { sessionId: string; enable: () => Promise<boolean> } | null) => void;
  onPlayFromHere: (sessionId: string, eventId: string) => void;
  onPlayEvent: (sessionId: string, eventId: string) => void;
  onOpenFilePreview?: (sessionId: string, path: string, source: PreviewSourceContext) => void;
  onRunCommand?: (sessionId: string, command: string) => void;
}

function WorkspacePaneShell({
  onRestarted,
  paneMeta,
  isActive,
  isVisible = true,
  isTtsSpeaking,
  activeSpeakingEventId,
  loadingEventId,
  summarizeLevel,
  summarizingEventId,
  getSummarizeError,
  onClearSummarizeError,
  onToggleSummarized,
  onChangeLevel,
  selectedVersionForEvent,
  playbackFocusRequest,
  onHandoff,
  onSendToComposer,
  onToggleView,
  onViewSwitchPendingChange,
  messagesToolbarTrailingAction,
  onTerminalExit,
  onTerminalRef,
  onVoiceStart,
  onVoiceStop,
  onTtsSpeakingChange,
  onTtsBackendReasonChange,
  onSpeakingEventChange,
  onConversationEventReceived,
  onNeedsUnlock,
  onPlayFromHere,
  onPlayEvent,
  onOpenFilePreview,
  onRunCommand,
}: WorkspacePaneShellProps) {
  const { t } = useTranslation();
  const { sessionId, supportsMessagesView } = paneMeta;

  const viewMode = useMessagesViewStore(
    useCallback(
      (state) => {
        const stored = state.viewModes[sessionId] ?? "terminal";
        // Messages is only available for conversation-capable sessions.
        return stored === "messages" && !supportsMessagesView ? "terminal" : stored;
      },
      [sessionId, supportsMessagesView],
    ),
  );
  // This selector re-runs on every conversation-store write, for every mounted
  // pane. The store already maintains the count, so read that instead of
  // filtering the whole event list each time.
  useEffect(() => {
    onViewSwitchPendingChange?.(sessionId, false);
    return () => onViewSwitchPendingChange?.(sessionId, false);
  }, [sessionId, onViewSwitchPendingChange]);

  const wrapperStyle: CSSProperties = { visibility: isVisible ? "visible" : "hidden" };

  const handleToggleView = useCallback(() => {
    onToggleView(sessionId, viewMode);
  }, [onToggleView, sessionId, viewMode]);

  // For Messages' echo rows and the reader's pending pill: "Press Enter" goes
  // through this pane's typing lane, like the Enter key.
  const terminalHandleRef = useRef<TerminalPaneHandle | null>(null);
  const pressEnter = useCallback(() => {
    terminalHandleRef.current?.input.submit(ENTER_KEY.input, "typing");
  }, []);

  const handlePlayFromHere = useCallback((eventId: string) => {
    onPlayFromHere(sessionId, eventId);
  }, [onPlayFromHere, sessionId]);

  const handlePlayEvent = useCallback((eventId: string) => {
    onPlayEvent(sessionId, eventId);
  }, [onPlayEvent, sessionId]);

  const handleToggleSummarized = useCallback((eventId: string, useSummarized: boolean) => {
    onToggleSummarized(sessionId, eventId, useSummarized);
  }, [onToggleSummarized, sessionId]);

  const handleChangeLevel = useCallback((eventId: string, level: SummarizationLevel) => {
    onChangeLevel(sessionId, eventId, level);
  }, [onChangeLevel, sessionId]);

  const resolveSelectedVersion = useCallback((event: ConversationEvent) => {
    return selectedVersionForEvent(sessionId, event);
  }, [selectedVersionForEvent, sessionId]);

  return (
    <div
      key={sessionId}
      data-testid={`tab-pane-${sessionId}`}
      className="absolute inset-0 flex flex-col select-none"
      style={wrapperStyle}
    >
      {supportsMessagesView && isVisible && <BrowserAccessPrompt key={sessionId} sessionId={sessionId} />}
      {isActive && <PlanLimitContinuation sessionId={sessionId} onRestarted={onRestarted} />}
      <div data-testid="terminal-pane-container" data-session-id={sessionId} className="relative flex-1 min-h-0 overflow-hidden">
        <ErrorBoundary region="terminal">
          <Profiler id="TerminalPane" onRender={onProfilerRender}>
          <TerminalPane
            sessionId={sessionId}
            onExit={onTerminalExit}
            onVoiceStart={onVoiceStart}
            onVoiceStop={onVoiceStop}
            onTtsSpeakingChange={(speaking) => { onTtsSpeakingChange(sessionId, speaking); }}
            onTtsBackendReasonChange={(reason) => { onTtsBackendReasonChange?.(sessionId, reason); }}
            onSpeakingEventChange={(eventId) => { onSpeakingEventChange(sessionId, eventId); }}
            onConversationEventReceived={onConversationEventReceived}
            onNeedsUnlock={onNeedsUnlock}
			onOpenFilePreview={(path, source) => { onOpenFilePreview?.(sessionId, path, source); }}
			onRunCommand={onRunCommand ? (command) => { onRunCommand(sessionId, command); } : undefined}
			viewMode={viewMode}
			supportsMessagesView={supportsMessagesView}
            ref={(handle) => {
              terminalHandleRef.current = handle;
              onTerminalRef(sessionId, handle);
            }}
          />
          </Profiler>
        </ErrorBoundary>
        {supportsMessagesView && isVisible && viewMode === "messages" && (
          <div className="absolute inset-0">
            <Suspense fallback={<div role="status" className="grid h-full place-items-center text-sm text-wc-text-muted">{t(strings.messagesPane.state.loading)}</div>}>
            <Profiler id="MessagesPane" onRender={onProfilerRender}>
            <CommandActions sessionId={sessionId} onRun={onRunCommand}>
            <MessagesPane
              sessionId={sessionId}
              onHandoff={onHandoff}
              onSendToComposer={onSendToComposer}
              onPlayFromHere={handlePlayFromHere}
              onPlayEvent={handlePlayEvent}
              activeSpeakingEventId={activeSpeakingEventId}
              loadingEventId={loadingEventId}
              isTtsSpeaking={isTtsSpeaking}
              summarizeLevel={summarizeLevel}
              selectedVersionForEvent={resolveSelectedVersion}
              summarizingEventId={summarizingEventId}
              getSummarizeError={getSummarizeError}
              onClearSummarizeError={onClearSummarizeError}
              onToggleSummarized={handleToggleSummarized}
              onChangeLevel={handleChangeLevel}
              playbackFocusRequest={playbackFocusRequest}
              toolbarTrailingAction={messagesToolbarTrailingAction}
              onOpenTerminal={handleToggleView}
              onPressEnter={pressEnter}
              onOpenFilePreview={(path, source) => { onOpenFilePreview?.(sessionId, path, source); }}
            />
            </CommandActions>
            </Profiler>
            </Suspense>
          </div>
        )}
      </div>
    </div>
  );
}

export default memo(WorkspacePaneShell, (prev, next) => (
  prev.paneMeta === next.paneMeta
  && prev.isActive === next.isActive
  && prev.isVisible === next.isVisible
  && prev.isTtsSpeaking === next.isTtsSpeaking
  && prev.activeSpeakingEventId === next.activeSpeakingEventId
  && prev.loadingEventId === next.loadingEventId
  && prev.summarizeLevel === next.summarizeLevel
  && prev.summarizingEventId === next.summarizingEventId
  && prev.playbackFocusRequest === next.playbackFocusRequest
  // The return-to-terminal affordance is passed through the Messages toolbar.
  // It must participate in memo comparison: the Zustand
  // view-mode subscriber can re-render this shell before its parent supplies
  // the newly-created trailing action, otherwise the toolbar intermittently
  // retains the prior undefined prop.
  && prev.messagesToolbarTrailingAction === next.messagesToolbarTrailingAction
  && prev.onRestarted === next.onRestarted
));

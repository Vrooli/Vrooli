import { useMemo, useState, useCallback } from "react";
import { Bot, Loader2 } from "lucide-react";
import { MessageList, type MessageListItem } from "@vrooli/react-component-library/MessageList/1";
import { ErrorBoundary } from "../AppErrorBoundary";
import { ChatHeader } from "./ChatHeader";
import { MessageBubble } from "./MessageBubble";
import { ActiveToolCallsDisplay, PendingApprovalsDisplay, StreamingMessageDisplay } from "./StreamingMessage";
import type { MessagePayload } from "./MessageInput";
import { AsyncStatusBar } from "./AsyncStatusBar";
import { AsyncOperationDrawer } from "./AsyncOperationDrawer";
import { AgentEventList } from "./agent/AgentEventList";
import type { AsyncResultReference } from "./AsyncResultChip";
import type { ChatWithMessages, Model, Label, Message, ToolCallRecord } from "../../lib/api";
import type { ActiveToolCall, PendingApproval } from "../../hooks/useChats";
import type { AsyncStatusUpdate } from "../../hooks/useAsyncStatus";
import type { ViewMode } from "../settings/Settings";
import { computeVisibleMessages, getSiblingInfo } from "../../lib/messageTree";
import { DEFAULT_SIBLING_INFO, EMPTY_APPROVALS } from "./messageListTypes";
import { useAgentChatMode } from "./useAgentChatMode";
import { ChatViewFooter } from "./ChatViewFooter";

// Stable empty arrays for default prop values
const EMPTY_TOOL_CALLS: ActiveToolCall[] = [];
const EMPTY_IMAGES: string[] = [];
const EMPTY_ASYNC_OPS: AsyncStatusUpdate[] = [];
const EMPTY_MESSAGES: Message[] = [];
const EMPTY_TOOL_RECORDS: import("../../lib/api").ToolCallRecord[] = [];
const EMPTY_ASYNC_REFS: AsyncResultReference[] = [];

interface ChatViewProps {
  chatData: ChatWithMessages | null;
  models: Model[];
  labels: Label[];
  isLoading: boolean;
  isGenerating: boolean;
  streamingContent: string;
  activeToolCalls?: ActiveToolCall[];
  pendingApprovals?: PendingApproval[];
  awaitingApprovals?: boolean;
  onApproveTool?: (toolCallId: string) => void;
  onRejectTool?: (toolCallId: string, reason?: string) => void;
  generatedImages?: string[];
  scrollToMessageId?: string | null;
  onScrollComplete?: () => void;
  onSendMessage: (payload: MessagePayload) => void;
  onUpdateChat: (data: { name?: string; model?: string }) => void;
  onToggleRead: () => void;
  onToggleStar: () => void;
  onToggleArchive: () => void;
  onDeleteChat: () => void;
  onAssignLabel: (labelId: string) => void;
  onRemoveLabel: (labelId: string) => void;
  viewMode?: ViewMode;
  onRegenerateMessage?: (messageId: string) => void;
  onSelectBranch?: (messageId: string) => void;
  onForkConversation?: (messageId: string) => void;
  isRegenerating?: boolean;
  isForking?: boolean;
  editingMessage?: Message | null;
  onEditMessage?: (message: Message) => void;
  onCancelEdit?: () => void;
  onSubmitEdit?: (payload: MessagePayload) => void;
  asyncOperations?: AsyncStatusUpdate[];
  activeAsyncOperations?: AsyncStatusUpdate[];
  completedAsyncOperations?: AsyncStatusUpdate[];
  onCancelAsyncOperation?: (toolCallId: string) => Promise<void>;
  onRefreshAsyncOperation?: (toolCallId: string) => Promise<AsyncStatusUpdate>;
  onFetchAsyncHistory?: () => Promise<void>;
  hasMoreAsyncHistory?: boolean;
  asyncReferences?: AsyncResultReference[];
  onInsertAsyncReference?: (operation: AsyncStatusUpdate) => void;
  onRemoveAsyncReference?: (toolCallId: string) => void;
  onTemplateActivated?: (templateId: string) => Promise<void>;
  activeTemplateId?: string | null;
  onTemplateDeactivate?: () => void;
  onRefreshChat?: () => void;
  onOpenAgentSettings?: () => void;
  onBackToList?: () => void;
  isMobile?: boolean;
  onOpenSidebar?: () => void;
}

export function ChatView({
  chatData, models, labels, isLoading, isGenerating, streamingContent,
  activeToolCalls = EMPTY_TOOL_CALLS, pendingApprovals = EMPTY_APPROVALS, awaitingApprovals = false,
  onApproveTool, onRejectTool, generatedImages = EMPTY_IMAGES,
  scrollToMessageId, onScrollComplete, onSendMessage, onUpdateChat,
  onToggleRead, onToggleStar, onToggleArchive, onDeleteChat,
  onAssignLabel, onRemoveLabel, viewMode,
  onRegenerateMessage, onSelectBranch, onForkConversation,
  isRegenerating = false, isForking = false,
  editingMessage, onEditMessage, onCancelEdit, onSubmitEdit,
  asyncOperations = EMPTY_ASYNC_OPS,
  activeAsyncOperations = EMPTY_ASYNC_OPS,
  completedAsyncOperations = EMPTY_ASYNC_OPS,
  onCancelAsyncOperation, onRefreshAsyncOperation,
  onFetchAsyncHistory, hasMoreAsyncHistory = false,
  asyncReferences: _asyncReferences = EMPTY_ASYNC_REFS,
  onInsertAsyncReference, onRemoveAsyncReference: _onRemoveAsyncReference,
  onTemplateActivated, activeTemplateId, onTemplateDeactivate,
  onRefreshChat, onOpenAgentSettings: _onOpenAgentSettings,
  onBackToList, isMobile, onOpenSidebar,
}: ChatViewProps) {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [selectedOperation, setSelectedOperation] = useState<AsyncStatusUpdate | null>(null);
  const [statusBarCollapsed, setStatusBarCollapsed] = useState(false);

  const agent = useAgentChatMode({ chatData, onRefreshChat, onSendLlmMessage: onSendMessage });

  const handleOpenDrawer = useCallback((operation?: AsyncStatusUpdate) => {
    setSelectedOperation(operation ?? null);
    setDrawerOpen(true);
  }, []);

  const handleInsertReference = useCallback((operation: AsyncStatusUpdate) => {
    onInsertAsyncReference?.(operation);
    setDrawerOpen(false);
  }, [onInsertAsyncReference]);

  const handleRefreshOperation = useCallback(async (toolCallId: string) => {
    if (onRefreshAsyncOperation) await onRefreshAsyncOperation(toolCallId);
  }, [onRefreshAsyncOperation]);

  const handleCancelOperation = useCallback(async (toolCallId: string) => {
    if (onCancelAsyncOperation) await onCancelAsyncOperation(toolCallId);
  }, [onCancelAsyncOperation]);

  const handleLoadMoreHistory = useCallback(async () => {
    if (onFetchAsyncHistory) await onFetchAsyncHistory();
  }, [onFetchAsyncHistory]);

  const allMessages = useMemo(() => {
    const messages = chatData?.messages;
    if (!messages || messages.length === 0) return EMPTY_MESSAGES;
    return messages;
  }, [chatData?.messages]);
  const activeLeafId = chatData?.chat.active_leaf_message_id ?? null;

  const visibleMessages = useMemo(() => {
    if (allMessages.length === 0) return EMPTY_MESSAGES;
    return computeVisibleMessages(allMessages, activeLeafId ?? undefined);
  }, [allMessages, activeLeafId]);

  const stableToolCallRecords = useMemo(() => {
    const records = chatData?.tool_call_records;
    if (!records || records.length === 0) return EMPTY_TOOL_RECORDS;
    return records;
  }, [chatData?.tool_call_records]);

  const toolCallRecordMap = useMemo(() => {
    const map = new Map<string, ToolCallRecord>();
    for (const record of stableToolCallRecords) {
      map.set(record.id, record);
      const normalizedId = record.id.replace(/-/g, "");
      if (normalizedId !== record.id) map.set(normalizedId, record);
    }
    return map;
  }, [stableToolCallRecords]);
  const asyncOperationMap = useMemo(() => {
    const map = new Map<string, AsyncStatusUpdate>();
    for (const operation of asyncOperations) map.set(operation.tool_call_id, operation);
    return map;
  }, [asyncOperations]);
  const filteredMessages = useMemo(() => visibleMessages.filter((message) => {
    if (message.role !== "tool" || !message.tool_call_id) return true;
    const record = toolCallRecordMap.get(message.tool_call_id);
    return !(record?.status === "completed" && record.result);
  }), [visibleMessages, toolCallRecordMap]);
  const messageItems = useMemo<MessageListItem[]>(() => filteredMessages.map((message) => ({
    id: message.id,
    actor: { name: message.role },
    content: message.content,
  })), [filteredMessages]);
  const messagesById = useMemo(() => new Map(filteredMessages.map((message) => [message.id, message])), [filteredMessages]);
  const siblingInfoById = useMemo(() => new Map(filteredMessages
    .filter((message) => message.role === "assistant")
    .map((message) => [message.id, getSiblingInfo(allMessages, message.id)])), [allMessages, filteredMessages]);
  const isCompact = viewMode === "compact";
  const renderMessage = useCallback((item: MessageListItem, { highlighted }: { index: number; highlighted: boolean }) => {
    const message = messagesById.get(item.id);
    if (!message) return null;
    return (
      <MessageBubble
        message={message}
        viewMode={viewMode ?? "bubble"}
        allMessages={allMessages}
        siblingInfo={siblingInfoById.get(message.id) ?? DEFAULT_SIBLING_INFO}
        toolCallRecordMap={toolCallRecordMap}
        asyncOperationMap={asyncOperationMap}
        onRegenerate={onRegenerateMessage}
        onSelectBranch={onSelectBranch}
        onFork={onForkConversation}
        onEdit={onEditMessage}
        onOpenAsyncDrawer={handleOpenDrawer}
        isRegenerating={isRegenerating}
        isForking={isForking}
        isHighlighted={highlighted}
      />
    );
  }, [messagesById, viewMode, allMessages, siblingInfoById, toolCallRecordMap, asyncOperationMap,
      onRegenerateMessage, onSelectBranch, onForkConversation, onEditMessage,
      handleOpenDrawer, isRegenerating, isForking]);
  const hasMessageFooter = activeToolCalls.length > 0 ||
    (pendingApprovals.length > 0 && !!onApproveTool && !!onRejectTool) ||
    (isGenerating && activeToolCalls.length === 0);
  const messageFooter = hasMessageFooter ? (
    <>
      <ActiveToolCallsDisplay activeToolCalls={activeToolCalls} isCompact={isCompact} />
      {pendingApprovals.length > 0 && onApproveTool && onRejectTool && (
        <PendingApprovalsDisplay
          pendingApprovals={pendingApprovals}
          awaitingApprovals={awaitingApprovals}
          isProcessingApproval={false}
          onApproveTool={onApproveTool}
          onRejectTool={onRejectTool}
        />
      )}
      {isGenerating && !activeToolCalls.length && (
        <StreamingMessageDisplay
          streamingContent={streamingContent}
          generatedImages={generatedImages}
          isCompact={isCompact}
        />
      )}
    </>
  ) : null;

  if (isLoading) {
    return (
      <div className="flex-1 flex items-center justify-center bg-slate-950" data-testid="chat-view-loading">
        <div className="text-center">
          <Loader2 className="h-8 w-8 animate-spin text-indigo-400 mx-auto mb-3" />
          <p className="text-sm text-slate-500">Loading conversation...</p>
        </div>
      </div>
    );
  }

  if (!chatData) return null;

  return (
    <div className="flex-1 flex flex-col min-h-0 min-w-0 bg-slate-950" data-testid="chat-view">
      <ErrorBoundary name="ChatHeader">
        <ChatHeader
          chat={chatData.chat} models={models} labels={labels}
          chatMode={agent.chatMode} onUpdateChat={onUpdateChat}
          onToggleRead={onToggleRead} onToggleStar={onToggleStar}
          onToggleArchive={onToggleArchive} onDelete={onDeleteChat}
          onAssignLabel={onAssignLabel} onRemoveLabel={onRemoveLabel}
          isAgentActive={agent.isAgentActive} agentStatus={agent.agentStatus}
          agentMetrics={agent.agentMetrics} agentError={agent.agentError}
          onStopAgent={() => { void agent.handleStopAgent(); }} onBackToList={onBackToList}
          isMobile={isMobile} onOpenSidebar={onOpenSidebar}
          hasMessages={visibleMessages.length > 0}
          onModeChange={agent.setChatMode} onOpenAgentSettings={_onOpenAgentSettings}
        />
      </ErrorBoundary>

      {!agent.isAgentActive && (activeAsyncOperations.length > 0 || completedAsyncOperations.length > 0) && (
        <ErrorBoundary name="AsyncStatusBar">
          <AsyncStatusBar
            operations={asyncOperations}
            completedCount={completedAsyncOperations.length}
            onRefresh={handleRefreshOperation} onCancel={handleCancelOperation}
            onOpenDrawer={handleOpenDrawer} isCollapsed={statusBarCollapsed}
            onToggleCollapse={() => setStatusBarCollapsed(!statusBarCollapsed)}
          />
        </ErrorBoundary>
      )}

      <AsyncOperationDrawer
        isOpen={drawerOpen} onClose={() => setDrawerOpen(false)}
        operation={selectedOperation} completedOperations={completedAsyncOperations}
        onRefresh={handleRefreshOperation} onCancel={handleCancelOperation}
        onInsertReference={handleInsertReference}
        onLoadMoreHistory={handleLoadMoreHistory} hasMoreHistory={hasMoreAsyncHistory}
      />

      {agent.isAgentActive ? (
        <ErrorBoundary name="AgentEventList">
          <AgentEventList
            events={agent.agentEvents} autoScroll={!scrollToMessageId}
            viewMode={viewMode} initialMessages={visibleMessages}
            scrollToMessageId={scrollToMessageId} onScrollComplete={onScrollComplete}
          />
        </ErrorBoundary>
      ) : (
        <ErrorBoundary name="MessageList">
          <div data-testid="message-list" className="flex flex-1 min-h-0 flex-col">
            <MessageList
              messages={messageItems}
              renderMessage={renderMessage}
              empty={(
                <div className="flex-1 flex items-center justify-center p-8" data-testid="empty-messages">
                  <div className="text-center max-w-sm">
                    <div className="w-16 h-16 rounded-2xl bg-indigo-500/20 flex items-center justify-center mx-auto mb-4">
                      <Bot className="h-8 w-8 text-indigo-400" />
                    </div>
                    <h3 className="text-lg font-medium text-slate-900 dark:text-white mb-2">Start a conversation</h3>
                    <p className="text-sm text-slate-500 dark:text-slate-400">Type a message below to begin chatting with the AI assistant. Ask questions, request help with tasks, or just have a conversation.</p>
                  </div>
                </div>
              )}
              footer={messageFooter}
              scrollToMessageId={scrollToMessageId} onScrollComplete={onScrollComplete}
              height="100%" className="flex-1 min-h-0"
            />
          </div>
        </ErrorBoundary>
      )}

      <ChatViewFooter
        agent={agent} isGenerating={isGenerating} models={models}
        chatModel={chatData.chat.model} chatId={chatData.chat.id}
        chatWebSearchEnabled={chatData.chat.web_search_enabled || false}
        editingMessage={editingMessage} onCancelEdit={onCancelEdit}
        onSubmitEdit={onSubmitEdit} onTemplateActivated={onTemplateActivated}
        activeTemplateId={activeTemplateId} onTemplateDeactivate={onTemplateDeactivate}
      />
    </div>
  );
}

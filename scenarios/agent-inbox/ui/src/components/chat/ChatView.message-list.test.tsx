import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { MessageListItem, MessageListRenderContext } from "@vrooli/react-component-library/MessageList/1";
import type { ChatWithMessages, Message } from "../../lib/api";
import type { AsyncStatusUpdate } from "../../hooks/useAsyncStatus";
import { ChatView } from "./ChatView";

type MockMessageListProps = {
  messages?: MessageListItem[];
  renderMessage: (message: MessageListItem, context: MessageListRenderContext) => ReactNode;
  empty?: ReactNode;
  footer?: ReactNode;
  scrollToMessageId?: string | null;
};
type MockBubbleProps = {
  message: Message;
  siblingInfo: { current: number; total: number; siblings: Message[] };
  asyncOperationMap: Map<string, AsyncStatusUpdate>;
  isHighlighted?: boolean;
  onRegenerate?: (id: string) => void;
  onSelectBranch?: (id: string) => void;
  onFork?: (id: string) => void;
  onEdit?: (message: Message) => void;
};

vi.mock("@vrooli/react-component-library/MessageList/1", () => ({
  MessageList: ({ messages = [], renderMessage, empty, footer, scrollToMessageId }: MockMessageListProps) => (
    <section aria-label="Conversation messages" data-scroll-target={scrollToMessageId ?? ""}>
      {messages.length ? messages.map((message, index) => (
        <div key={message.id}>{renderMessage(message, { index, highlighted: message.id === scrollToMessageId })}</div>
      )) : empty}
      {footer}
    </section>
  ),
}));
vi.mock("../AppErrorBoundary", () => ({ ErrorBoundary: ({ children }: { children: ReactNode }) => children }));
vi.mock("./ChatHeader", () => ({ ChatHeader: () => null }));
vi.mock("./AsyncStatusBar", () => ({ AsyncStatusBar: () => null }));
vi.mock("./AsyncOperationDrawer", () => ({ AsyncOperationDrawer: () => null }));
vi.mock("./agent/AgentEventList", () => ({ AgentEventList: () => null }));
vi.mock("./ChatViewFooter", () => ({ ChatViewFooter: () => null }));
vi.mock("./useAgentChatMode", () => ({
  useAgentChatMode: () => ({ isAgentActive: false, agentEvents: [], chatMode: "chat" }),
}));
vi.mock("./MessageBubble", () => ({
  MessageBubble: ({ message, siblingInfo, asyncOperationMap, isHighlighted, onRegenerate, onSelectBranch, onFork, onEdit }: MockBubbleProps) => (
    <article aria-label={`${message.role} message`} data-message-id={message.id} data-highlighted={isHighlighted || undefined}>
      <span>{message.content}</span>
      <span data-testid={`sibling-count-${message.id}`}>{siblingInfo.total}</span>
      <span data-testid={`async-count-${message.id}`}>{asyncOperationMap.size}</span>
      <button onClick={() => onSelectBranch?.(`${message.id}-sibling`)}>select branch</button>
      <button onClick={() => onRegenerate?.(message.id)}>regenerate</button>
      <button onClick={() => onFork?.(message.id)}>fork</button>
      <button onClick={() => onEdit?.(message)}>edit</button>
    </article>
  ),
}));

const userMessage = {
  id: "user-1", chat_id: "chat-1", role: "user" as const, content: "Question", sibling_index: 0,
  created_at: "2026-01-01T00:00:00Z",
};
const oldAnswer = {
  id: "answer-old", chat_id: "chat-1", role: "assistant" as const, content: "Old answer", sibling_index: 0,
  parent_message_id: "user-1", created_at: "2026-01-01T00:00:01Z",
};
const answer = {
  id: "answer", chat_id: "chat-1", role: "assistant" as const, content: "Current answer", sibling_index: 1,
  parent_message_id: "user-1", created_at: "2026-01-01T00:00:02Z",
};
const completedToolResult = {
  id: "tool-1", chat_id: "chat-1", role: "tool" as const, tool_call_id: "call-1", content: "Inline result",
  sibling_index: 0, parent_message_id: "answer", created_at: "2026-01-01T00:00:03Z",
};
const chatData: ChatWithMessages = {
  chat: {
    id: "chat-1", name: "Test chat", preview: "Question", model: "test", view_mode: "bubble",
    is_read: true, is_archived: false, is_starred: false, label_ids: [], web_search_enabled: false,
    chat_mode: "llm", active_leaf_message_id: "tool-1", created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
  },
  messages: [userMessage, oldAnswer, answer, completedToolResult],
  tool_call_records: [{
    id: "call-1", status: "completed", result: "Inline result", message_id: "answer", chat_id: "chat-1",
    tool_name: "Search", arguments: "{}", started_at: "2026-01-01T00:00:02Z",
  }],
};

describe("ChatView RCL MessageList integration", () => {
  const actions = {
    onSelectBranch: vi.fn(), onRegenerateMessage: vi.fn(), onForkConversation: vi.fn(), onEditMessage: vi.fn(),
    onApproveTool: vi.fn(), onRejectTool: vi.fn(), onScrollComplete: vi.fn(),
  };
  beforeEach(() => Object.values(actions).forEach((action) => action.mockReset()));

  it("keeps the selected branch, message actions, tool filtering, and search target", () => {
    render(
      <ChatView
        chatData={chatData} models={[]} labels={[]} isLoading={false} isGenerating={false} streamingContent=""
        asyncOperations={[{ tool_call_id: "async-1", chat_id: "chat-1", tool_name: "Search", status: "running", is_terminal: false, updated_at: "2026-01-01T00:00:03Z" }]}
        scrollToMessageId="answer" pendingApprovals={[]} onSendMessage={vi.fn()} onUpdateChat={vi.fn()}
        onToggleRead={vi.fn()} onToggleStar={vi.fn()} onToggleArchive={vi.fn()} onDeleteChat={vi.fn()}
        onAssignLabel={vi.fn()} onRemoveLabel={vi.fn()} {...actions}
      />,
    );

    expect(screen.getByRole("region", { name: "Conversation messages" })).toHaveAttribute("data-scroll-target", "answer");
    expect(screen.getByTestId("message-list")).toContainElement(screen.getByRole("region", { name: "Conversation messages" }));
    expect(screen.getByText("Current answer")).toBeInTheDocument();
    expect(screen.queryByText("Old answer")).not.toBeInTheDocument();
    expect(screen.queryByText("Inline result")).not.toBeInTheDocument();
    expect(screen.getByTestId("sibling-count-answer")).toHaveTextContent("2");
    expect(screen.getByTestId("async-count-answer")).toHaveTextContent("1");
    fireEvent.click(screen.getAllByRole("button", { name: "select branch" })[1]!);
    fireEvent.click(screen.getAllByRole("button", { name: "regenerate" })[1]!);
    fireEvent.click(screen.getAllByRole("button", { name: "fork" })[1]!);
    fireEvent.click(screen.getAllByRole("button", { name: "edit" })[0]!);
    expect(actions.onSelectBranch).toHaveBeenCalledWith("answer-sibling");
    expect(actions.onRegenerateMessage).toHaveBeenCalledWith("answer");
    expect(actions.onForkConversation).toHaveBeenCalledWith("answer");
    expect(actions.onEditMessage).toHaveBeenCalledWith(userMessage);
  });

  it("keeps the live tool, approval, streaming, and generated-image footer", () => {
    const { rerender } = render(
      <ChatView
        chatData={{ ...chatData, messages: [userMessage] }} models={[]} labels={[]} isLoading={false}
        isGenerating streamingContent="Live response" activeToolCalls={[{ id: "call-live", name: "Search", arguments: "{}", status: "running" }]}
        generatedImages={["image.png"]} pendingApprovals={[{ id: "call-wait", toolName: "Write", arguments: "{}", startedAt: "now" }]}
        awaitingApprovals onSendMessage={vi.fn()} onUpdateChat={vi.fn()} onToggleRead={vi.fn()} onToggleStar={vi.fn()}
        onToggleArchive={vi.fn()} onDeleteChat={vi.fn()} onAssignLabel={vi.fn()} onRemoveLabel={vi.fn()}
        onApproveTool={actions.onApproveTool} onRejectTool={actions.onRejectTool}
      />,
    );

    expect(screen.getByTestId("active-tool-calls")).toBeInTheDocument();
    expect(screen.getByTestId("pending-approvals")).toBeInTheDocument();
    expect(screen.getByText("Awaiting approval to continue")).toBeInTheDocument();
    expect(screen.queryByTestId("streaming-message")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("approve-call-wait"));
    fireEvent.click(screen.getByTestId("reject-call-wait"));
    fireEvent.click(screen.getByTestId("confirm-reject-call-wait"));
    expect(actions.onApproveTool).toHaveBeenCalledWith("call-wait");
    expect(actions.onRejectTool).toHaveBeenCalledWith("call-wait", undefined);
    rerender(
      <ChatView
        chatData={{ ...chatData, messages: [userMessage] }} models={[]} labels={[]} isLoading={false}
        isGenerating streamingContent="Live response" generatedImages={["image.png"]}
        pendingApprovals={[{ id: "call-wait", toolName: "Write", arguments: "{}", startedAt: "now" }]}
        awaitingApprovals onSendMessage={vi.fn()} onUpdateChat={vi.fn()} onToggleRead={vi.fn()} onToggleStar={vi.fn()}
        onToggleArchive={vi.fn()} onDeleteChat={vi.fn()} onAssignLabel={vi.fn()} onRemoveLabel={vi.fn()}
        onApproveTool={actions.onApproveTool} onRejectTool={actions.onRejectTool}
      />,
    );
    expect(screen.getByTestId("streaming-message")).toHaveTextContent("Live response");
    expect(screen.getByRole("img", { name: "Generated image 1" }).getAttribute("src")).toContain("image.png");
  });

  it("keeps the named empty-conversation guidance", () => {
    render(
      <ChatView
        chatData={{ ...chatData, messages: [] }} models={[]} labels={[]} isLoading={false}
        isGenerating={false} streamingContent="" pendingApprovals={[]}
        onSendMessage={vi.fn()} onUpdateChat={vi.fn()} onToggleRead={vi.fn()} onToggleStar={vi.fn()}
        onToggleArchive={vi.fn()} onDeleteChat={vi.fn()} onAssignLabel={vi.fn()} onRemoveLabel={vi.fn()}
      />,
    );
    expect(screen.getByRole("region", { name: "Conversation messages" })).toBeInTheDocument();
    expect(screen.getByText("Start a conversation")).toBeInTheDocument();
    expect(screen.getByText(/Type a message below/)).toBeInTheDocument();
  });
});

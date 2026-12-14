import { renderWithProviders } from "@/test-utils/renderWithProviders";
import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { screen } from "@testing-library/react";
import { AgentMessageBubble } from "./AgentMessageBubble";
import type { AgentEvent } from "../../../lib/api";

vi.mock("../../markdown/MarkdownRenderer", () => ({
  MarkdownRenderer: ({ content }: { content: string }) => <div>{content}</div>,
}));

vi.mock("@vrooli/react-component-library/ToastManager/1", () => ({
  useToastActions: () => ({ push: vi.fn() }),
}));

function makeEvent(overrides: Partial<AgentEvent> = {}): AgentEvent {
  return {
    id: "evt-msg-1",
    type: "message",
    role: "assistant",
    content: "Test message",
    timestamp: new Date().toISOString(),
    sequence: 1,
    ...overrides,
  };
}

describe("AgentMessageBubble", () => {
  beforeEach(() => {
    vi.stubGlobal("matchMedia", () => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
  });

  afterEach(() => vi.unstubAllGlobals());

  it("shows copy action in bubble mode", () => {
    renderWithProviders(<AgentMessageBubble event={makeEvent()} viewMode="bubble" />);
    expect(screen.getByTestId("agent-message-copy-evt-msg-1")).toBeInTheDocument();
  });

  it("shows copy action in compact mode", () => {
    renderWithProviders(<AgentMessageBubble event={makeEvent()} viewMode="compact" />);
    expect(screen.getByTestId("agent-message-copy-evt-msg-1")).toBeInTheDocument();
  });
});

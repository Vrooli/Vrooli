import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { MessageList, type MessageListItem } from "../../../../components/MessageList/versions/1.1.10-draft.1/MessageList";

const message = (id: string, content = id): MessageListItem => ({
  id,
  actor: { name: "Assistant", role: "Assistant" },
  content,
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("MessageList behavior contract", () => {
  it("exposes a named conversation list, default messages, and branch selection", () => {
    const onBranchChange = vi.fn();
    render(
      <MessageList
        messages={[message("one", "First response")]}
        branches={[{ id: "branch-a", label: "Branch A" }, { id: "branch-b", label: "Branch B" }]}
        branchId="branch-a"
        onBranchChange={onBranchChange}
      />,
    );

    expect(screen.getByRole("region", { name: "Conversation messages" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Conversation messages, messages scroll area" })).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Conversation messages, messages" })).toBeInTheDocument();
    expect(screen.getByText("First response")).toBeInTheDocument();
    fireEvent.change(screen.getByRole("combobox", { name: "Conversation branch" }), { target: { value: "branch-b" } });
    expect(onBranchChange).toHaveBeenCalledWith("branch-b");
  });

  it("keeps the caller renderer and growing footer inside the measured list", () => {
    const renderMessage = vi.fn((item: MessageListItem, { highlighted }: { index: number; highlighted: boolean }) => (
      <article aria-label={`${item.actor.name} reply`} data-highlighted={highlighted || undefined}>{item.content}</article>
    ));
    const { rerender } = render(<MessageList messages={[message("one", "Answer")]} renderMessage={renderMessage} footer={<div>Tool is running</div>} />);

    expect(screen.getByRole("article", { name: "Assistant reply" })).toHaveTextContent("Answer");
    expect(screen.getByText("Tool is running")).toBeInTheDocument();
    const footer = document.querySelector("[data-rcl-message-list-footer]");
    expect(footer).toBeInTheDocument();
    expect(footer?.closest("[data-rcl-virtual-list-row]")).toBeInTheDocument();
    rerender(<MessageList messages={[message("one", "Updated answer")]} renderMessage={renderMessage} footer={<div>Still running</div>} />);
    expect(screen.getByRole("article", { name: "Assistant reply" })).toHaveTextContent("Updated answer");
    expect(screen.getByText("Still running")).toBeInTheDocument();
    expect(renderMessage).toHaveBeenCalledWith(expect.objectContaining({ id: "one" }), expect.objectContaining({ highlighted: false }));
  });

  it("scrolls to a message that arrives later, highlights it, and completes the request", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 1;
    });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: scrollIntoView });
    const onScrollComplete = vi.fn();
    const renderMessage = vi.fn((item: MessageListItem, { highlighted }: { index: number; highlighted: boolean }) => (
      <article>{item.content} {highlighted ? "highlighted" : ""}</article>
    ));
    const { rerender } = render(<MessageList messages={[]} scrollToMessageId="late" onScrollComplete={onScrollComplete} renderMessage={renderMessage} />);

    rerender(<MessageList messages={[message("late", "Arrived")]} scrollToMessageId="late" onScrollComplete={onScrollComplete} renderMessage={renderMessage} />);
    await act(async () => { await vi.advanceTimersByTimeAsync(100); });
    expect(document.querySelector('[data-rcl-message-list-item][data-message-id="late"]')).toHaveAttribute("data-highlighted", "true");
    expect(renderMessage).toHaveBeenCalledWith(expect.objectContaining({ id: "late" }), expect.objectContaining({ highlighted: true }));
    expect(scrollIntoView).toHaveBeenCalledWith({ behavior: "smooth", block: "center" });
    expect(onScrollComplete).not.toHaveBeenCalled();
    await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
    expect(onScrollComplete).toHaveBeenCalledTimes(1);
  });

  it("uses immediate navigation when reduced motion is preferred", () => {
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      callback(0);
      return 1;
    });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: scrollIntoView });

    render(<MessageList messages={[message("target")]} scrollToMessageId="target" />);

    expect(scrollIntoView).toHaveBeenCalledWith({ behavior: "auto", block: "center" });
  });

  it("completes a target request after the bounded wait when the message never arrives", async () => {
    vi.useFakeTimers();
    const onScrollComplete = vi.fn();
    render(<MessageList messages={[]} scrollToMessageId="missing" onScrollComplete={onScrollComplete} />);

    await act(async () => { await vi.advanceTimersByTimeAsync(3000); });

    expect(onScrollComplete).toHaveBeenCalledTimes(1);
  });
});

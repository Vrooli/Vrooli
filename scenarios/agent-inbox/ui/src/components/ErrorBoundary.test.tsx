import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ErrorBoundary } from "./AppErrorBoundary";

function Broken({ fail }: { fail: boolean }) {
  if (fail) throw new Error("panel failed");
  return <p>Recovered panel</p>;
}

beforeEach(() => vi.spyOn(console, "error").mockImplementation(() => undefined));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("Agent Inbox error recovery", () => {
  it("renders children until a panel fails and reports its name", () => {
    const onError = vi.fn();
    const { rerender } = render(
      <ErrorBoundary name="Chat" onError={onError}><Broken fail={false} /></ErrorBoundary>,
    );
    expect(screen.getByText("Recovered panel")).toBeInTheDocument();
    rerender(<ErrorBoundary name="Chat" onError={onError}><Broken fail /></ErrorBoundary>);
    expect(screen.getByRole("alert")).toHaveTextContent("Chat");
    expect(onError).toHaveBeenCalledOnce();
    expect(onError.mock.calls[0]?.[0].message).toBe("panel failed");
  });

  it("keeps the custom fallback contract", () => {
    render(
      <ErrorBoundary fallback={<p>Custom recovery</p>}><Broken fail /></ErrorBoundary>,
    );
    expect(screen.getByText("Custom recovery")).toBeInTheDocument();
  });

  it("keeps critical recovery actions and routes home without a page reload", () => {
    const pushState = vi.spyOn(window.history, "pushState");
    const popstate = vi.fn();
    window.addEventListener("popstate", popstate);
    const { unmount } = render(<ErrorBoundary critical><Broken fail /></ErrorBoundary>);
    expect(screen.getByRole("heading", { name: "Something went wrong" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Refresh Page" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Go Home" }));
    expect(pushState).toHaveBeenCalledWith({}, "", "/");
    expect(popstate).toHaveBeenCalledOnce();
    unmount();
    window.removeEventListener("popstate", popstate);
  });
});

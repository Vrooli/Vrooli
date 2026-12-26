import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MarkdownRenderer } from "./MarkdownRenderer";

vi.mock("../../lib/api", () => ({
  fetchLinkPreview: vi.fn(async () => ({ title: "Preview title", site_name: "Example" })),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

beforeEach(() => {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }));
});

describe("Agent Inbox MarkdownRenderer", () => {
  it("renders Mermaid through the released renderer", () => {
    render(<MarkdownRenderer content={"```mermaid\ngraph TD; A-->B\n```"} />);

    expect(screen.getByText("Diagram")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(screen.getByText("graph TD; A-->B")).toBeInTheDocument();
  });

  it.each(["pointerEnter", "focus"] as const)("loads link previews on %s", async (action) => {
    render(<MarkdownRenderer content="[release](https://example.com/release)" />);
    const link = screen.getByRole("link", { name: "release" });

    await act(async () => {
      fireEvent[action](link);
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(await screen.findByText("Preview title")).toBeInTheDocument();
  });

  it("keeps streaming markdown literal and reports ordinary link clicks", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const onLinkClick = vi.fn();
    const { rerender } = render(
      <MarkdownRenderer content="**still plain**" isStreaming onLinkClick={onLinkClick} />,
    );

    expect(screen.getByText("**still plain**")).toBeInTheDocument();
    expect(screen.queryByRole("strong")).not.toBeInTheDocument();

    rerender(
      <MarkdownRenderer content="[release](https://example.com/release)" onLinkClick={onLinkClick} />,
    );
    fireEvent.click(screen.getByRole("link", { name: "release" }));

    expect(onLinkClick).toHaveBeenCalledWith(
      "https://example.com/release",
      expect.objectContaining({ type: "click" }),
    );
    expect(open).toHaveBeenCalledWith("https://example.com/release", "_blank", "noopener,noreferrer");
  });

  it("defers long content until it approaches the viewport", async () => {
    let intersect: IntersectionObserverCallback | undefined;
    class Observer {
      constructor(callback: IntersectionObserverCallback) {
        intersect = callback;
      }
      observe() {}
      disconnect() {}
      unobserve() {}
      takeRecords() { return []; }
      root = null;
      rootMargin = "600px 0px";
      thresholds = [0];
    }
    vi.stubGlobal("IntersectionObserver", Observer);
    const content = `# Deferred heading\n\n${"text ".repeat(250)}`;
    render(<MarkdownRenderer content={content} />);

    expect(screen.queryByRole("heading", { name: "Deferred heading" })).not.toBeInTheDocument();
    expect(document.querySelector("[data-rcl-markdown-plain]")?.textContent).toBe(content);
    await act(async () => {
      intersect?.([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
    });
    await waitFor(() => expect(screen.getByRole("heading", { name: "Deferred heading" })).toBeInTheDocument());
  });
});

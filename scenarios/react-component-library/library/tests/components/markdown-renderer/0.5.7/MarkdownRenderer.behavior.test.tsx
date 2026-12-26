import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { MarkdownRenderer } from "../../../../components/markdown-renderer/versions/0.5.7/markdown-renderer";

type ObserverRecord = {
  callback: IntersectionObserverCallback;
  options?: IntersectionObserverInit;
  disconnect: ReturnType<typeof vi.fn>;
};

const observerRecords: ObserverRecord[] = [];

class TestIntersectionObserver {
  readonly disconnect = vi.fn();
  readonly observe = vi.fn();
  readonly unobserve = vi.fn();

  constructor(
    readonly callback: IntersectionObserverCallback,
    readonly options?: IntersectionObserverInit,
  ) {
    observerRecords.push({ callback, options, disconnect: this.disconnect });
  }

  takeRecords(): IntersectionObserverEntry[] {
    return [];
  }
}

afterEach(() => {
  cleanup();
  observerRecords.length = 0;
  vi.unstubAllGlobals();
});

describe("markdown-renderer 0.5.7 draft behavior", () => {
  it.each(["pointer", "keyboard"] as const)("resolves a link preview on %s activation", async (activation) => {
    const resolveLinkPreview = vi.fn().mockResolvedValue({
      title: "A useful preview",
      description: "Details about the destination.",
      siteName: "Example",
    });
    renderWithProviders(
      <MarkdownRenderer
        content="[Release notes](https://example.com/notes)"
        resolveLinkPreview={resolveLinkPreview}
      />,
    );
    const link = screen.getByRole("link", { name: "Release notes" });

    await act(async () => {
      if (activation === "pointer") fireEvent.pointerEnter(link);
      else fireEvent.focus(link);
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(resolveLinkPreview).toHaveBeenCalledWith("https://example.com/notes");
    const tooltip = await screen.findByRole("tooltip");
    expect(tooltip).toHaveTextContent("A useful preview");
    expect(tooltip).toHaveTextContent("Details about the destination.");
    expect(link).toHaveAttribute("aria-describedby", tooltip.id);
  });

  it("preserves ordinary accessible links and click callbacks without a preview resolver", () => {
    const onLinkClick = vi.fn((_: string, event: React.MouseEvent<HTMLAnchorElement>) =>
      event.preventDefault(),
    );
    renderWithProviders(
      <MarkdownRenderer
        content="[Guide](/docs/guide)"
        onLinkClick={onLinkClick}
      />,
    );

    const link = screen.getByRole("link", { name: "Guide" });
    expect(link).toHaveAttribute("href", "/docs/guide");
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    fireEvent.click(link);
    expect(onLinkClick).toHaveBeenCalledWith("/docs/guide", expect.anything());
  });

  it("renders a streaming value as literal text until parsing is enabled", () => {
    const content = "# Still arriving\n\n**not parsed yet** [link](/later)";
    const { container, rerender } = renderWithProviders(
      <MarkdownRenderer content={content} isStreaming />,
    );

    expect(container.querySelector("h1, strong, a")).toBeNull();
    expect(container.querySelector("[data-rcl-markdown-plain]")?.textContent).toBe(content);

    rerender(<MarkdownRenderer content={content} />);
    expect(screen.getByRole("heading", { name: "Still arriving" })).toBeInTheDocument();
    expect(screen.getByText("not parsed yet", { selector: "strong" })).toBeInTheDocument();
  });

  it("defers long offscreen parsing until the observer reports intersection", async () => {
    vi.stubGlobal("IntersectionObserver", TestIntersectionObserver);
    const content = `**parsed after intersection** ${"long message ".repeat(120)}`;
    const { container } = renderWithProviders(
      <MarkdownRenderer content={content} deferOffscreenParsing />,
    );

    await waitFor(() => expect(observerRecords).toHaveLength(1));
    expect(observerRecords[0].options).toEqual({ rootMargin: "600px 0px" });
    expect(container.querySelector("strong")).toBeNull();
    expect(container.querySelector("[data-rcl-markdown-plain]")?.textContent).toBe(content);

    await act(async () => {
      const target = observerRecords[0].callback as unknown as (
        entries: IntersectionObserverEntry[],
        observer: IntersectionObserver,
      ) => void;
      target([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
    });

    expect(screen.getByText("parsed after intersection", { selector: "strong" })).toBeInTheDocument();
    expect(observerRecords[0].disconnect).toHaveBeenCalledOnce();
  });
});

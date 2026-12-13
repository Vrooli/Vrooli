import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../test-utils";
import type { DocViewMode } from "../../../shared/controllers/viewerController";
import { DocViewer, type DocViewerProps } from "./DocViewer";

vi.mock("../../viewer/components/CodeView", () => ({
  CodeView: ({
    content,
    path,
    isLoading,
    hasError,
    errorMessage,
  }: {
    content?: string;
    path: string;
    isLoading: boolean;
    hasError: boolean;
    errorMessage: string;
  }) => (
    <section aria-label="Code view" data-loading={isLoading}>
      <span>{path}</span>
      <pre>{content ?? "No document content."}</pre>
      {isLoading && <p>Loading document…</p>}
      {hasError && <p role="alert">{errorMessage}</p>}
    </section>
  ),
}));

vi.mock("../../viewer/components/PreviewView", () => ({
  PreviewView: ({
    content,
    isLoading,
    hasError,
    errorMessage,
  }: {
    content?: string;
    isLoading: boolean;
    hasError: boolean;
    errorMessage: string;
  }) => (
    <section aria-label="Preview view" data-loading={isLoading}>
      <article>{content ?? "No document content."}</article>
      {isLoading && <p>Loading preview…</p>}
      {hasError && <p role="alert">{errorMessage}</p>}
    </section>
  ),
}));

vi.mock("../../../shared/components/ResizeHandle", () => ({
  ResizeHandle: ({
    direction,
    onResize,
  }: {
    direction: string;
    onResize: (deltaX: number) => void;
  }) => (
    <button type="button" aria-label="Resize split" data-direction={direction} onClick={() => onResize(24)}>
      Resize
    </button>
  ),
}));

const createProps = (overrides: Partial<DocViewerProps> = {}): DocViewerProps => ({
  path: "docs/guides/viewer.md",
  content: "# Viewer guide",
  isLoading: false,
  hasError: false,
  errorMessage: "",
  onRefresh: vi.fn(),
  onBack: vi.fn(),
  viewMode: "code",
  onViewModeChange: vi.fn(),
  ...overrides,
});

describe("DocViewer", () => {
  it("shows the selected code or preview mode and reports mode changes", async () => {
    const user = userEvent.setup();
    const onViewModeChange = vi.fn<(mode: DocViewMode) => void>();
    renderWithProviders(<DocViewer {...createProps({ onViewModeChange })} />);

    expect(screen.getByText("viewer.md")).toBeDefined();
    expect(screen.getByRole("region", { name: "Code view" })).toBeDefined();
    expect(screen.queryByRole("region", { name: "Preview view" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Preview" }));
    expect(onViewModeChange).toHaveBeenCalledWith("preview");
  });

  it("renders both panes at the requested split and forwards resize dimensions", async () => {
    const user = userEvent.setup();
    const onSplitResize = vi.fn();
    renderWithProviders(
      <DocViewer {...createProps({ viewMode: "split", splitRatio: 0.3, onSplitResize })} />,
    );
    const panes = document.querySelectorAll(".ko-viewer-split-pane");
    expect(panes).toHaveLength(2);
    expect(panes[0]).toHaveStyle({ width: "30%" });
    expect(panes[1]).toHaveStyle({ width: "70%" });
    expect(screen.getByRole("region", { name: "Code view" })).toBeDefined();
    expect(screen.getByRole("region", { name: "Preview view" })).toBeDefined();

    const content = document.querySelector(".ko-inline-viewer-content");
    expect(content).not.toBeNull();
    Object.defineProperty(content, "offsetWidth", { configurable: true, value: 800 });
    await user.click(screen.getByRole("button", { name: "Resize split" }));
    expect(onSplitResize).toHaveBeenCalledWith(24, 800);
  });

  it("keeps refresh disabled while loading and renders an empty document fallback", async () => {
    const onRefresh = vi.fn();
    renderWithProviders(
      <DocViewer {...createProps({ content: undefined, isLoading: true, onRefresh })} />,
    );

    expect(screen.getByText("No document content.")).toBeDefined();
    expect(screen.getByText("Loading document…")).toBeDefined();
    const refresh = screen.getByRole("button", { name: "Refresh document" });
    expect(refresh).toBeDisabled();
    fireEvent.click(refresh);
    expect(onRefresh).not.toHaveBeenCalled();
  });

  it("passes document errors to the active preview", () => {
    renderWithProviders(
      <DocViewer
        {...createProps({ viewMode: "preview", hasError: true, errorMessage: "Document could not be loaded." })}
      />,
    );

    expect(screen.getByRole("alert").textContent).toBe("Document could not be loaded.");
    expect(screen.getByRole("region", { name: "Preview view" })).toBeDefined();
    expect(screen.queryByRole("region", { name: "Code view" })).toBeNull();
  });

  it("opens document metadata and closes the menu when clicking outside", async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <DocViewer
        {...createProps({
          meta: {
            path: "docs/guides/viewer.md",
            docTypeLabel: "Guide",
            sizeLabel: "2 KB",
            modifiedLabel: "Yesterday",
          },
        })}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Document settings" }));
    expect(screen.getByText("Document Info")).toBeDefined();
    expect(screen.getByText("Guide")).toBeDefined();
    expect(screen.getByText("2 KB")).toBeDefined();
    expect(screen.getByText("Yesterday")).toBeDefined();

    fireEvent.mouseDown(document.body);
    expect(screen.queryByText("Document Info")).toBeNull();
  });

  it("shows the metadata fallback and hides back navigation when unavailable", async () => {
    const user = userEvent.setup();
    const onBack = vi.fn();
    renderWithProviders(<DocViewer {...createProps({ meta: null, showBackButton: false, onBack })} />);

    expect(screen.queryByRole("button", { name: "Back to tree" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Document settings" }));
    expect(screen.getByText("No metadata available.")).toBeDefined();
    expect(onBack).not.toHaveBeenCalled();
  });
});

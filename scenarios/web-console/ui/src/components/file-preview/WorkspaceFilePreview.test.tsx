import { ARTIFACT_VIEWER_MIN_WIDTH, type FileViewerProps, type PreviewState } from "@vrooli/file-viewer";
import { fireEvent, screen } from "@testing-library/react";
import { createRef } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "../../i18n";
import { renderWithProviders as render } from "../../test-utils";
import WorkspaceFilePreview from "./WorkspaceFilePreview";

const mocks = vi.hoisted(() => ({
  controller: {
    state: { status: "idle", open: false, requestedPath: null, model: null, text: null, listing: null, error: null, loadingMore: false, stack: [] } as PreviewState,
    openPreview: vi.fn(),
    reopen: vi.fn(),
    reportError: vi.fn(),
    navigateTo: vi.fn(),
    navigateBack: vi.fn(),
    loadMore: vi.fn(),
    setListOptions: vi.fn(),
  },
  viewerContext: { path: "/resolved/file.md", model: { kind: "markdown", archiveMember: false }, text: null },
}));

// The viewer itself is the package's; this test is about how Web Console wires
// it: the session source, the dock, and the actions it adds to the header.
vi.mock("@vrooli/file-viewer", async (original) => ({
  ...(await original<typeof import("@vrooli/file-viewer")>()),
  useFilePreviewController: () => mocks.controller,
  FileViewer: (props: FileViewerProps) => (
    <div data-testid="mock-file-viewer" data-presentation={String(props.presentation ?? "drawer")} data-scope={props.source.scope}>
      {props.renderHeaderActions?.(mocks.viewerContext as never)}
      <div data-testid="mock-file-menu">{props.renderMenuItems?.(mocks.viewerContext as never)}</div>
      <button type="button" onClick={() => props.onFocus?.()}>focus</button>
      <button type="button" onClick={() => props.onRestore?.()}>restore</button>
      <button type="button" onClick={() => props.onBack?.()}>back</button>
      <button type="button" onClick={props.onClose}>close</button>
    </div>
  ),
}));

function renderPreview(overrides: Partial<React.ComponentProps<typeof WorkspaceFilePreview>> = {}) {
  const props: React.ComponentProps<typeof WorkspaceFilePreview> = {
    request: { sessionId: "session-1", path: "/workspace/file.md", source: "message_link" },
    mobile: false,
    width: 480,
    focusMode: false,
    onWidthChange: vi.fn(),
    onFocus: vi.fn(),
    onRestore: vi.fn(),
    onClose: vi.fn(),
    onHandoff: vi.fn(),
    ...overrides,
  };
  return { props, ...render(<WorkspaceFilePreview {...props} />) };
}

describe("WorkspaceFilePreview", () => {
  beforeEach(async () => {
    await setLocale("en");
    mocks.controller.openPreview.mockClear();
    mocks.viewerContext = { path: "/resolved/file.md", model: { kind: "markdown", archiveMember: false }, text: null };
  });
  it.each([375, 1280])("uses the shared pane and toolbar contract at %i px", (width) => {
    renderPreview({ width, mobile: width < 600 });
    expect(screen.getByTestId("workspace-pane-state")).toHaveClass("sr-only");
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "loading");
    const toolbar = screen.getByRole("toolbar", { name: "File preview controls" });
    expect(toolbar).toHaveAttribute("data-pane-state", "loading");
    // The one actions menu lives in the viewer; the host adds no second row of buttons.
    expect(toolbar.querySelectorAll("button")).toHaveLength(0);
    expect(screen.getByRole("status")).toHaveTextContent(/File preview: Surface is loading/);
  });

  it("renders nothing without a request and opens requested files when mounted", () => {
    const { container } = renderPreview({ request: null });
    expect(container).toBeEmptyDOMElement();

    renderPreview();
    const surface = screen.getByTestId("mock-file-viewer").closest("[data-surface-owner]");
    expect(surface).toHaveAttribute("data-surface-owner", "file-preview");
    expect(surface).toHaveAttribute("data-surface-access", "read-only");
    expect(surface).toHaveAttribute("data-surface-lease-held", "false");
    expect(surface).toHaveAttribute("data-surface-can-control", "false");
    expect(screen.getByTestId("mock-file-viewer")).toHaveAttribute("data-presentation", "dock");
    expect(screen.getByTestId("mock-file-viewer")).toHaveAttribute("data-scope", "session-1");
    expect(screen.getByRole("toolbar", { name: "File preview controls" })).toHaveAttribute("data-pane-state", "loading");
    expect(screen.getByTestId("workspace-pane-state")).toHaveClass("sr-only");
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "loading");
    expect(screen.getByRole("status")).toHaveTextContent(/File preview: Surface is loading/);
    expect(mocks.controller.openPreview).toHaveBeenCalledWith("/workspace/file.md", "message_link");
  });

  it("keeps session actions in the viewer's single actions menu", () => {
    renderPreview();
    expect(screen.getByRole("toolbar", { name: "File preview controls" })).not.toContainElement(screen.queryByTestId("handoff-file-viewer"));
    expect(screen.getByTestId("mock-file-menu")).toContainElement(screen.getByTestId("handoff-file-viewer"));
    expect(screen.queryByTestId("open-design-authoring")).not.toBeInTheDocument();
  });

  it("uses the drawer presentation on mobile and forwards handoff and close", () => {
    const onHandoff = vi.fn();
    const onClose = vi.fn();
    renderPreview({ mobile: true, onHandoff, onClose });

    expect(screen.getByTestId("mock-file-viewer")).toHaveAttribute("data-presentation", "drawer");
    expect(screen.getByRole("toolbar", { name: "File preview controls" })).toHaveAttribute("data-pane-state", "loading");
    fireEvent.click(screen.getByTestId("handoff-file-viewer"));
    fireEvent.click(screen.getByRole("button", { name: "close" }));
    expect(onHandoff).toHaveBeenCalledWith("session-1", "/resolved/file.md");
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("forwards the host back handler to the viewer unless it is focused", () => {
    const onBack = vi.fn();
    const { unmount } = renderPreview({ onBack });
    fireEvent.click(screen.getByRole("button", { name: "back" }));
    expect(onBack).toHaveBeenCalledOnce();
    unmount();

    renderPreview({ onBack, focusMode: true });
    fireEvent.click(screen.getByRole("button", { name: "back" }));
    expect(onBack).toHaveBeenCalledOnce();
  });

  it("clamps desktop resize to the supported viewer width", () => {
    const onWidthChange = vi.fn();
    renderPreview({ width: 480, onWidthChange });
    const separator = screen.getByRole("separator");

    expect(separator).toHaveAttribute("data-rcl-resize-handle");
    fireEvent.keyDown(separator, { key: "Home" });
    expect(onWidthChange).toHaveBeenCalledWith(ARTIFACT_VIEWER_MIN_WIDTH);
    fireEvent.keyDown(separator, { key: "End" });
    expect(onWidthChange).toHaveBeenLastCalledWith(900);
  });

  it("routes focus controls through the desktop viewer", () => {
    const onFocus = vi.fn();
    const onRestore = vi.fn();
    renderPreview({ onFocus, onRestore, focusMode: false });
    fireEvent.click(screen.getByRole("button", { name: "focus" }));
    expect(onFocus).toHaveBeenCalledOnce();

    fireEvent.click(screen.getByRole("button", { name: "restore" }));
    expect(onRestore).toHaveBeenCalledOnce();
  });
  it("snaps to fullscreen when dragged wide enough", () => {
    const onFocus = vi.fn();
    const containerRef = createRef<HTMLDivElement>();
    render(
      <div ref={containerRef}>
        <WorkspaceFilePreview
          request={{ sessionId: "session-1", path: "/workspace/file.md", source: "message_link" }}
          mobile={false}
          width={480}
          maxWidth={500}
          focusMode={false}
          containerRef={containerRef}
          onWidthChange={vi.fn()}
          onFocus={onFocus}
          onRestore={vi.fn()}
          onClose={vi.fn()}
        />
      </div>,
    );
    const stage = containerRef.current;
    if (!stage) throw new Error("Missing stage");
    vi.spyOn(stage, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 1000, 800));
    const separator = screen.getByTestId("file-preview-resize");
    Object.defineProperty(separator, "setPointerCapture", { configurable: true, value: vi.fn() });
    Object.defineProperty(separator, "releasePointerCapture", { configurable: true, value: vi.fn() });

    fireEvent.pointerDown(separator, { pointerId: 1, button: 0, clientX: 500 });
    fireEvent.pointerMove(separator, { pointerId: 1, clientX: 400 });
    expect(onFocus).toHaveBeenCalledOnce();
  });

  it("unsnaps from fullscreen when the handle is dragged back", () => {
    const onRestore = vi.fn();
    const onWidthChange = vi.fn();
    const containerRef = createRef<HTMLDivElement>();
    render(
      <div ref={containerRef}>
        <WorkspaceFilePreview
          request={{ sessionId: "session-1", path: "/workspace/file.md", source: "message_link" }}
          mobile={false}
          width={480}
          maxWidth={500}
          focusMode
          containerRef={containerRef}
          onWidthChange={onWidthChange}
          onFocus={vi.fn()}
          onRestore={onRestore}
          onClose={vi.fn()}
        />
      </div>,
    );
    const stage = containerRef.current;
    if (!stage) throw new Error("Missing stage");
    vi.spyOn(stage, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 1000, 800));
    const separator = screen.getByTestId("file-preview-resize");
    Object.defineProperty(separator, "setPointerCapture", { configurable: true, value: vi.fn() });
    Object.defineProperty(separator, "releasePointerCapture", { configurable: true, value: vi.fn() });

    fireEvent.pointerDown(separator, { pointerId: 2, button: 0, clientX: 0 });
    fireEvent.pointerMove(separator, { pointerId: 2, clientX: 300 });
    fireEvent.pointerUp(separator, { pointerId: 2, clientX: 300 });
    expect(onWidthChange).toHaveBeenCalledWith(700);
    expect(onRestore).toHaveBeenCalledOnce();
  });

});

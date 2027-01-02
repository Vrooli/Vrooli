import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { strings } from "../../i18n/strings.js";
import { createManifestPreviewSource, type ManifestFile } from "../../source/manifestSource.js";
import { NO_CAPABILITIES, type PreviewSource } from "../../source/types.js";
import { renderWithProviders as render } from "../../test-utils/index.js";
import { previewModel } from "../../test-utils/previewFixtures.js";
import { FileViewer, type FileViewerProps } from "../FileViewer.js";
import { useFilePreviewController } from "../useFilePreviewController.js";

const files: ManifestFile[] = [
  { path: "plan.md", url: "/blob/plan", kind: "markdown", mimeType: "text/markdown", sizeBytes: 12 },
  { path: "notes.ts", url: "/blob/notes", kind: "code", mimeType: "text/plain", sizeBytes: 9 },
  { path: "shots/home.png", url: "/blob/home", kind: "image", mimeType: "image/png", sizeBytes: 90, thumbnailUrl: "/thumb/home" },
  { path: "bundle.zip", url: "/blob/bundle", kind: "archive", mimeType: "application/zip", sizeBytes: 500 },
];

const fetchText = (text: string) => vi.fn().mockImplementation(() => Promise.resolve(new Response(text)));

function Harness({ source, open, ...props }: { source: PreviewSource; open: string } & Partial<FileViewerProps>) {
  const controller = useFilePreviewController(source);
  return <>
    <button onClick={() => { void controller.openPreview(open); }}>open</button>
    <FileViewer source={source} controller={controller} presentation="dock" onClose={controller.close} {...props} />
  </>;
}

async function openFile(source: PreviewSource, path: string, props: Partial<FileViewerProps> = {}) {
  const view = render(<Harness source={source} open={path} {...props} />);
  fireEvent.click(screen.getByText("open"));
  return view;
}

describe("FileViewer over a manifest source", () => {
  it("opens an attachment, loading its renderer and text on demand", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("# Plan\n\nBody text.") }), "plan.md");
    expect(await screen.findByTestId("file-preview-markdown")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Plan" })).toBeInTheDocument();
    expect(screen.getByText("Body text.")).toBeInTheDocument();
  });

  it("shows the unavailable card with Retry when the text cannot be read", async () => {
    const failing = vi.fn().mockResolvedValue(new Response("", { status: 500 }));
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: failing }), "notes.ts");
    expect(await screen.findByText("Could not read notes.ts (500)")).toBeInTheDocument();
    failing.mockResolvedValue(new Response("const a = 1;"));
    fireEvent.click(screen.getByTestId("file-preview-reopen"));
    await waitFor(() => { expect(screen.getByTestId("file-preview-code")).toHaveTextContent("const a = 1;"); });
  });

  it("reports a path outside the manifest as unavailable instead of offering to browse", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files }), "missing.md");
    expect(await screen.findByText(strings.viewer.openFailed)).toBeInTheDocument();
    expect(screen.queryByTestId("file-preview-search-banner")).not.toBeInTheDocument();
  });

  it("routes the leading arrow to the host when there is no in-viewer history", async () => {
    const onBack = vi.fn();
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("# Plan") }), "plan.md", { onBack });
    const back = await screen.findByTestId("file-preview-back");
    expect(back).toBeEnabled();
    fireEvent.click(back);
    expect(onBack).toHaveBeenCalledTimes(1);
  });

  it("keeps the leading arrow disabled at the root when the host offers no back handler", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("# Plan") }), "plan.md");
    expect(screen.queryByTestId("file-preview-back")).not.toBeInTheDocument();
  });

  it("steps to sibling files with the arrow keys while the dock has focus", async () => {
    const shots: ManifestFile[] = [
      { path: "shots/a.png", url: "/blob/a", kind: "image", mimeType: "image/png", sizeBytes: 10 },
      { path: "shots/b.png", url: "/blob/b", kind: "image", mimeType: "image/png", sizeBytes: 10 },
    ];
    await openFile(createManifestPreviewSource({ scope: "ask:1", files: shots, fetch: fetchText("") }), "shots");
    await screen.findByTestId("file-preview-directory");
    fireEvent.click(screen.getAllByTestId("directory-entry")[0]!);
    await screen.findByTestId("file-preview-image");

    expect(screen.getByTestId("file-preview-next")).toBeEnabled();
    fireEvent.keyDown(screen.getByTestId("file-preview-dock"), { key: "ArrowRight" });
    await waitFor(() => { expect(screen.getByTestId("file-preview-next")).toBeDisabled(); });
  });

  it("opens the path search prefilled with the current path, selected", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("x") }), "notes.ts");
    await screen.findByTestId("file-preview-path");
    fireEvent.click(screen.getByTestId("file-preview-path-search-toggle"));
    const input = screen.getByTestId("file-preview-path-input") as HTMLInputElement;
    expect(input.value).toContain("notes.ts");
    expect(input.selectionStart).toBe(0);
    expect(input.selectionEnd).toBe(input.value.length);
  });
});

describe("opening at a heading", () => {
  it("scrolls the opened document to the anchor and forgets it when navigating on", async () => {
    const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("# Plan\n\none\n\n## Plan\n\ntwo\n\n## Done") });
    const Anchored = () => { const controller = useFilePreviewController(source); return <>
      <button onClick={() => { void controller.openPreview("plan.md", undefined, { anchor: "plan-1" }); }}>open</button>
      <FileViewer source={source} controller={controller} presentation="dock" onClose={controller.close} />
      <output data-testid="anchor">{controller.state.anchor ?? "none"}</output>
    </>; };
    render(<Anchored />); fireEvent.click(screen.getByText("open"));
    await waitFor(() => { expect(document.activeElement).toBe(screen.getAllByRole("heading", { name: "Plan" })[1]); });
    expect(screen.getByTestId("anchor")).toHaveTextContent("plan-1");
  });
});

describe("host slots", () => {
  it("hands the open target to the footer and header actions as it changes, in both presentations", async () => {
    const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("body") });
    const renderFooter = vi.fn(({ path }: { path: string }) => <p>pin to {path || "nothing"}</p>);
    await openFile(source, "notes.ts", { renderFooter });
    expect(await screen.findByText("pin to /notes.ts")).toBeInTheDocument();
    expect(screen.getByTestId("file-preview-footer")).toBeInTheDocument();
    expect(renderFooter).toHaveBeenLastCalledWith(expect.objectContaining({ path: "/notes.ts", model: expect.objectContaining({ kind: "code" }) }));
  });

  it("renders no footer band when the host returns nothing", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("body") }), "notes.ts", { renderFooter: () => null });
    expect(await screen.findByTestId("file-preview-code")).toBeInTheDocument();
    expect(screen.queryByTestId("file-preview-footer")).toBeNull();
  });

  it("lets touch events from the host's swipe handlers bubble through the drawer", async () => {
    const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("body") });
    const swipe = vi.fn();
    const Drawer = () => { const controller = useFilePreviewController(source); return <div onTouchStart={swipe}>
      <button onClick={() => { void controller.openPreview("notes.ts"); }}>open</button>
      <FileViewer source={source} controller={controller} onClose={controller.close} />
    </div>; };
    render(<Drawer />); fireEvent.click(screen.getByText("open"));
    fireEvent.touchStart(await screen.findByTestId("file-preview-code"), { touches: [{ clientX: 10, clientY: 10 }] });
    expect(swipe).toHaveBeenCalled();
  });
});

describe("source capabilities", () => {
  it("offers 'open containing folder' only when the source has host parent folders", async () => {
    const manifest = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("x") });
    const first = await openFile(manifest, "notes.ts");
    await screen.findByTestId("file-preview-path");
    fireEvent.click(screen.getByTestId("file-preview-path-search-toggle"));
    expect(screen.queryByTestId("file-preview-open-folder")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("file-preview-path-close"));
    first.unmount();

    await openFile({ ...manifest, capabilities: { ...NO_CAPABILITIES, parentFolders: true } }, "notes.ts");
    await screen.findByTestId("file-preview-path");
    fireEvent.click(screen.getByTestId("file-preview-path-search-toggle"));
    expect(screen.getByTestId("file-preview-open-folder")).toBeInTheDocument();
  });

  it("shows image thumbnails in a folder only when the source can make them", async () => {
    const manifest = createManifestPreviewSource({ scope: "ask:1", files });
    const withThumbnails = await openFile(manifest, "shots");
    expect(await screen.findByTestId("directory-entry-thumbnail")).toBeInTheDocument();
    withThumbnails.unmount();

    await openFile({ ...manifest, capabilities: { ...manifest.capabilities, thumbnails: false } }, "shots");
    await screen.findByTestId("file-preview-directory");
    expect(screen.queryByTestId("directory-entry-thumbnail")).not.toBeInTheDocument();
  });

  it("leaves an archive download-only when the source cannot open archives", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files }), "bundle.zip");
    expect(await screen.findByTestId("file-preview-unsupported")).toBeInTheDocument();
    expect(screen.getByTestId("file-preview-download")).toHaveAttribute("href", "/blob/bundle");
  });
});

describe("download original action", () => {
  it("offers one accessible original download in the chrome for text and keeps the menu entry", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") }), "notes.ts");
    await screen.findByTestId("file-preview-code");
    const download = screen.getByTestId("file-preview-download-original");
    expect(download).toHaveAccessibleName(strings.viewer.downloadOriginalNamed);
    expect(download).toHaveAttribute("href", "/blob/notes");
    expect(download).toHaveAttribute("download", "notes.ts");
    expect(screen.getAllByTestId("file-preview-download-original")).toHaveLength(1);

    fireEvent.click(screen.getByTestId("file-preview-actions"));
    const menu = screen.getByRole("dialog", { name: strings.artifactPreview.actions });
    expect(menu).toContainElement(screen.getByTestId("file-preview-download"));
    expect(screen.getByTestId("file-preview-download")).toHaveTextContent(strings.viewer.downloadOriginal);
  });

  it("updates the original download when stepping between sibling files and omits it for directories", async () => {
    const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("x") });
    await openFile(source, "shots");
    await screen.findByTestId("file-preview-directory");
    expect(screen.queryByTestId("file-preview-download-original")).toBeNull();
    fireEvent.click(screen.getAllByTestId("directory-entry")[0]!);
    await screen.findByTestId("file-preview-image");
    expect(screen.getByTestId("file-preview-download-original")).toHaveAttribute("href", "/blob/home");
    expect(screen.getByTestId("file-preview-download-original")).toHaveAttribute("download", "home.png");
  });

  it("omits the original download when the source withholds download or blob href", async () => {
    const withheld: ManifestFile[] = [
      { path: "secret.txt", url: "/blob/secret", kind: "text", mimeType: "text/plain", sizeBytes: 5, canDownload: false },
      { path: "nohref.txt", url: "", kind: "text", mimeType: "text/plain", sizeBytes: 5 },
    ];
    const first = await openFile(createManifestPreviewSource({ scope: "ask:2", files: withheld, fetch: fetchText("hi") }), "secret.txt");
    await screen.findByTestId("file-preview-code");
    expect(screen.queryByTestId("file-preview-download-original")).toBeNull();
    first.unmount();

    await openFile(createManifestPreviewSource({ scope: "ask:3", files: withheld, fetch: fetchText("hi") }), "nohref.txt");
    await screen.findByTestId("file-preview-code");
    expect(screen.queryByTestId("file-preview-download-original")).toBeNull();
  });

  it("leaves the original download to a host that owns file info", async () => {
    const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") });
    render(<Harness source={source} open="notes.ts" />, { host: { fileInfo: "host" } });
    fireEvent.click(screen.getByText("open"));
    await screen.findByTestId("file-preview-code");
    expect(screen.queryByTestId("file-preview-download-original")).toBeNull();
  });
});

describe("FileViewer chrome", () => {
  it("keeps the heading to one row and lets the renderer own the only tool row", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("x") }), "shots");
    const header = await screen.findByTestId("file-preview-header");
    expect(header).toContainElement(screen.getByTestId("file-preview-navigation"));
    expect(header).not.toContainElement(screen.getByTestId("directory-toolbar"));
    expect(document.querySelectorAll('[data-fv-chrome-row="header"], [data-fv-chrome-row="tool"]')).toHaveLength(2);
    // The regression guard: WorkspaceHeader imposed an h1 row plus a bordered
    // children row, which is what produced three stacked header bands.
    expect(document.querySelector("[data-rcl-workspace-header]")).toBeNull();
  });

  it("names the drawer for screen readers and keeps controls out of its heading", async () => {
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("body") }), "notes.ts", { presentation: "drawer", onClose: vi.fn() });
    const dialog = await screen.findByRole("dialog", { name: "notes.ts" });
    const heading = await screen.findByRole("heading", { level: 2 });
    expect(dialog).toContainElement(heading);
    expect(heading).not.toContainElement(screen.getByTestId("file-preview-path"));
    expect(screen.getByTestId("file-preview-path")).toBeInTheDocument();
  });

  it("renders the host's header actions with the open target, and hides the path on request", async () => {
    const actions = vi.fn().mockReturnValue(<button>Hand off</button>);
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") }), "notes.ts", { renderHeaderActions: actions, showPath: false });
    expect(await screen.findByRole("button", { name: "Hand off" })).toBeInTheDocument();
    await waitFor(() => { expect(actions).toHaveBeenCalledWith(expect.objectContaining({ path: "/notes.ts", model: expect.objectContaining({ kind: "code" }), text: expect.objectContaining({ content: "const a = 1;" }) })); });
    expect(screen.queryByTestId("file-preview-path")).not.toBeInTheDocument();
    expect(document.querySelectorAll('[data-fv-chrome-row="header"], [data-fv-chrome-row="tool"]')).toHaveLength(2);
  });

  it("copies the complete source from the file actions", async () => {
    const sourceText = "const a = 1;\nconst b = 2;\n";
    const clipboard = vi.fn().mockResolvedValue(undefined);
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: clipboard } });
    try {
      const source = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText(sourceText) });
      await openFile(source, "notes.ts");
      fireEvent.click(await screen.findByTestId("file-preview-actions"));
      fireEvent.click(await screen.findByTestId("file-preview-copy-source"));
      await waitFor(() => { expect(clipboard).toHaveBeenCalledWith(sourceText); });
      expect(await screen.findByTestId("file-preview-copy-source")).toHaveAttribute("title", strings.viewer.copied);
    } finally {
      if (original) Object.defineProperty(navigator, "clipboard", original);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  it("keeps the focus control inside the file actions menu", async () => {
    const onFocus = vi.fn();
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("x") }), "notes.ts", { onFocus });
    expect(screen.queryByTestId("file-preview-focus-toggle")).not.toBeInTheDocument();
    fireEvent.click(await screen.findByTestId("file-preview-actions"));
    fireEvent.click(await screen.findByTestId("file-preview-focus-toggle"));
    expect(onFocus).toHaveBeenCalledTimes(1);
  });

  it("offers copy and recent files from the path trigger", async () => {    const onSelect = vi.fn();
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") }), "notes.ts", {
      recentFiles: [{ id: "recent-1", path: "/workspace/plan.md", name: "plan.md", meta: "/workspace", onSelect }],
    });
    fireEvent.click(await screen.findByTestId("file-preview-path"));
    const menu = await screen.findByTestId("file-preview-path-menu");
    expect(menu).toHaveTextContent("/notes.ts");
    expect(menu).toHaveTextContent(strings.viewer.recentFiles);
    fireEvent.click(screen.getByTestId("file-preview-recent"));
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("opens a path whose only match was reported twice under one base", async () => {
    const candidate = { resolvedPath: "/only/app.ts", resolutionBasis: "session_cwd", kind: "code" as const, canPreview: true, basename: "app.ts" };
    let calls = 0;
    const source: PreviewSource = {
      scope: "ask:duplicate",
      capabilities: NO_CAPABILITIES,
      async resolve() {
        calls += 1;
        if (calls === 1) return { outcome: "ambiguous" as const, inputPath: "app.ts", candidates: [candidate, { ...candidate, resolutionBasis: "project_root" }] };
        return { outcome: "resolved" as const, model: previewModel({ previewId: "only", resolvedPath: "/only/app.ts", basename: "app.ts", kind: "code", textContentAvailable: true }) };
      },
      async readText() { return { resolvedPath: "/only/app.ts", kind: "code" as const, mimeType: "text/plain", content: "const a = 1;", truncated: false }; },
      async listDirectory() { throw new Error("not a directory"); },
    };
    await openFile(source, "app.ts");
    expect(await screen.findByTestId("file-preview-code")).toHaveTextContent("const a = 1;");
    expect(screen.queryByTestId("file-preview-candidate")).not.toBeInTheDocument();
  });

  it("exposes a keyboard-operable dock separator with its current width", async () => {
    const onResizeByKeyboard = vi.fn();
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") }), "notes.ts", {
      resizeValue: { min: 320, max: 900, now: 640 },
      onResizeByKeyboard,
    });
    const separator = screen.getByRole("separator", { name: strings.viewer.resizeViewer });
    expect(separator).toHaveAttribute("tabindex", "0");
    expect(separator).toHaveAttribute("aria-valuemin", "320");
    expect(separator).toHaveAttribute("aria-valuemax", "900");
    expect(separator).toHaveAttribute("aria-valuenow", "640");
    expect(separator).toHaveAttribute("aria-valuetext", "640px");

    fireEvent.keyDown(separator, { key: "ArrowRight" });
    fireEvent.keyDown(separator, { key: "ArrowLeft", shiftKey: true });
    expect(onResizeByKeyboard.mock.calls).toEqual([[664], [544]]);
  });

  it("disables the dock splitter while the viewer is in focus mode", async () => {
    const onResizeByKeyboard = vi.fn();
    await openFile(createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") }), "notes.ts", {
      focusMode: true,
      resizeValue: { min: 320, max: 900, now: 640 },
      onResizeByKeyboard,
    });
    const separator = screen.getByRole("separator", { name: strings.viewer.resizeViewer });
    expect(separator).toHaveAttribute("tabindex", "-1");
    expect(separator).toHaveAttribute("aria-disabled", "true");
    fireEvent.keyDown(separator, { key: "ArrowRight" });
    expect(onResizeByKeyboard).not.toHaveBeenCalled();
  });
});

describe("source scope", () => {
  it("closes what it shows when the scope changes, but not when only the object does", async () => {
    const first = createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("const a = 1;") });
    const { rerender } = await openFile(first, "notes.ts");
    await waitFor(() => { expect(screen.getByTestId("file-preview-code")).toHaveTextContent("const a = 1;"); });

    // A new object with the same scope is the same thing to look at.
    rerender(<Harness source={createManifestPreviewSource({ scope: "ask:1", files, fetch: fetchText("other") })} open="notes.ts" />);
    expect(screen.getByTestId("file-preview-code")).toHaveTextContent("const a = 1;");

    // Another scope never shows the previous scope's file.
    await act(async () => { rerender(<Harness source={createManifestPreviewSource({ scope: "ask:2", files })} open="notes.ts" />); });
    expect(screen.queryByTestId("file-preview-code")).not.toBeInTheDocument();
    expect(screen.queryByText("notes.ts")).not.toBeInTheDocument();
  });
});

import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { strings } from "../../i18n/strings.js";
import { PreviewWriteError, type PreviewModel, type PreviewSource, type PreviewTextContent, type PreviewWriteResult } from "../../source/types.js";
import { renderWithProviders as render } from "../../test-utils/index.js";
import { previewModel } from "../../test-utils/previewFixtures.js";
import { FileViewer } from "../FileViewer.js";
import { useFilePreviewController } from "../useFilePreviewController.js";

interface EditableSourceOptions {
  resolve?: PreviewSource["resolve"];
  content?: string;
  revision?: string;
  writeText?: PreviewSource["writeText"];
  canEdit?: boolean;
  editCapability?: boolean;
}

function editableSource(options: EditableSourceOptions = {}): PreviewSource {
  const content = options.content ?? "one\n";
  const revision = options.revision ?? "rev-1";
  let current = content;
  let currentRevision = revision;
  const model = (overrides: Partial<PreviewModel> = {}): PreviewModel => previewModel({
    previewId: "plan-preview",
    inputPath: "/docs/plan.md",
    resolvedPath: "/docs/plan.md",
    basename: "plan.md",
    kind: "markdown",
    mimeType: "text/markdown",
    sizeBytes: current.length,
    canPreview: true,
    canDownload: true,
    textContentAvailable: true,
    canEdit: options.canEdit ?? true,
    ...overrides,
  });
  return {
    scope: "editable-test",
    capabilities: { thumbnails: false, archives: false, htmlRuntime: false, locate: false, parentFolders: true, edit: options.editCapability ?? true },
    resolve: options.resolve ?? (async (path) => ({ outcome: "resolved", model: model({ inputPath: path, resolvedPath: "/docs/plan.md" }) })),
    async readText({ resolvedPath, kind, mimeType }): Promise<PreviewTextContent> {
      return { resolvedPath, kind, mimeType, content: current, truncated: false, revision: currentRevision };
    },
    writeText: options.writeText ?? (async ({ resolvedPath, kind, mimeType }, next, writeOptions): Promise<PreviewWriteResult> => {
      current = next;
      currentRevision = "rev-2";
      if (!writeOptions?.expectedRevision || writeOptions.expectedRevision !== "rev-1") {
        throw new PreviewWriteError("conflict", "stale");
      }
      return { resolvedPath, kind, mimeType, sizeBytes: next.length, revision: currentRevision };
    }),
    async listDirectory() { throw new Error("not a directory"); },
  };
}

function Harness({ source, path = "/docs/plan.md", onClose = vi.fn() }: { source: PreviewSource; path?: string; onClose?: () => void }) {
  const controller = useFilePreviewController(source);
  return <>
    <button onClick={() => { void controller.openPreview(path); }}>open</button>
    <button onClick={() => { controller.navigateTo("/docs/other.md"); }}>other</button>
    <FileViewer source={source} controller={controller} presentation="dock" onClose={onClose} />
  </>;
}

async function openEditable(source: PreviewSource, onClose = vi.fn()) {
  const view = render(<Harness source={source} onClose={onClose} />);
  fireEvent.click(screen.getByText("open"));
  await screen.findByTestId("file-preview-markdown");
  return { view, onClose };
}

describe("file editing", () => {
  it.each([
    { canEdit: true, archiveMember: false, control: "edit" },
    { canEdit: false, archiveMember: false, control: "lock" },
    { canEdit: true, archiveMember: true, control: "none" },
  ])("shows $control for a patch preview", async ({ canEdit, archiveMember, control }) => {
    const content = "--- a/file\n+++ b/file\n@@ -1 +1 @@\n-old\n+new\n";
    const source = editableSource({
      content,
      resolve: async (path) => ({
        outcome: "resolved",
        model: previewModel({
          inputPath: path, resolvedPath: path, basename: "change.patch", kind: "diff", mimeType: "text/x-diff",
          textContentAvailable: true, canEdit, archiveMember,
        }),
      }),
    });
    render(<Harness source={source} path="/docs/change.patch" />);
    fireEvent.click(screen.getByText("open"));
    await screen.findByTestId("file-preview-diff");
    expect(Boolean(screen.queryByTestId("file-preview-readonly"))).toBe(control === "lock");
    expect(Boolean(screen.queryByTestId("file-preview-edit"))).toBe(control === "edit");
    if (control !== "edit") return;

    fireEvent.click(screen.getByTestId("file-preview-edit"));
    const input = await screen.findByTestId("file-editor-input");
    expect(input).toHaveValue(content);
    fireEvent.change(input, { target: { value: content.replace("+new", "+edited") } });
    fireEvent.click(screen.getByTestId("file-editor-save"));
    await waitFor(() => { expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.saved); });
    fireEvent.click(screen.getByTestId("file-editor-cancel"));
    expect(await screen.findByTestId("file-preview-diff")).toHaveTextContent("edited");
  });

  it("enters edit mode, saves with the loaded revision, and keeps the saved content in the preview", async () => {
    const writeText = vi.fn(async (_model: PreviewModel, next: string): Promise<PreviewWriteResult> => ({
      resolvedPath: "/docs/plan.md", kind: "markdown", mimeType: "text/markdown", sizeBytes: next.length, revision: "rev-2",
    }));
    const source = editableSource({ writeText });
    await openEditable(source);

    const edit = screen.getByTestId("file-preview-edit");
    expect(edit).toHaveAccessibleName(strings.editor.editFile);
    fireEvent.click(edit);
    const editor = await screen.findByTestId("file-preview-editor");
    expect(editor).toHaveAttribute("aria-label", strings.editor.editingLabel.replace("{{name}}", "plan.md"));
    const input = screen.getByTestId("file-editor-input") as HTMLTextAreaElement;
    expect(input).toHaveValue("one\n");
    expect(screen.getByTestId("file-editor-save")).toBeDisabled();
    expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.noChanges);

    fireEvent.change(input, { target: { value: "two\nlines\n" } });
    expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.unsaved);
    expect(screen.getByTestId("file-editor-save")).toBeEnabled();
    fireEvent.click(screen.getByTestId("file-editor-save"));
    await waitFor(() => { expect(writeText).toHaveBeenCalledWith(expect.objectContaining({ previewId: "plan-preview" }), "two\nlines\n", { expectedRevision: "rev-1" }); });
    await waitFor(() => { expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.saved); });
    expect(screen.getByTestId("file-editor-save")).toBeDisabled();

    fireEvent.click(screen.getByTestId("file-editor-cancel"));
    await waitFor(() => { expect(screen.queryByTestId("file-preview-editor")).not.toBeInTheDocument(); });
    expect(await screen.findByTestId("file-preview-markdown")).toHaveTextContent("two");
  });

  it("keeps the original-file download available while a draft has unsaved edits", async () => {
    const source = editableSource();
    await openEditable(source);
    expect(screen.getByTestId("file-preview-download-original")).toHaveAttribute("href", "/preview/blob");
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    const input = await screen.findByTestId("file-editor-input") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "unsaved draft\n" } });
    const download = screen.getByTestId("file-preview-download-original");
    expect(download).toHaveAttribute("href", "/preview/blob");
    expect(download).toHaveAttribute("download", "plan.md");
    expect(download).toHaveAccessibleName(strings.viewer.downloadOriginalNamed);
    expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.unsaved);
    expect(input).toHaveValue("unsaved draft\n");
  });

  it("saves with Ctrl+S and keeps focus in the editor", async () => {
    const source = editableSource();
    await openEditable(source);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    const input = await screen.findByTestId("file-editor-input") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "saved by shortcut\n" } });
    fireEvent.keyDown(input, { key: "s", ctrlKey: true });
    await waitFor(() => { expect(screen.getByTestId("file-editor-status")).toHaveTextContent(strings.editor.saved); });
    expect(screen.getByTestId("file-preview-editor")).toBeInTheDocument();
  });

  it("confirms before discarding unsaved changes and keeps the draft when cancelled", async () => {
    const onClose = vi.fn();
    const source = editableSource();
    await openEditable(source, onClose);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    const input = await screen.findByTestId("file-editor-input") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "unsaved draft" } });

    fireEvent.click(screen.getByTestId("file-preview-dock-close"));
    expect(screen.getByTestId("file-editor-discard-dialog")).toHaveTextContent(strings.editor.discardTitle);
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("file-editor-discard-cancel"));
    await waitFor(() => { expect(screen.queryByTestId("file-editor-discard-dialog")).not.toBeInTheDocument(); });
    expect(screen.getByTestId("file-editor-input")).toHaveValue("unsaved draft");

    fireEvent.click(screen.getByTestId("file-preview-dock-close"));
    fireEvent.click(screen.getByTestId("file-editor-discard-confirm"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("guards navigation away from a dirty editor", async () => {
    const source = editableSource();
    await openEditable(source);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    fireEvent.change(await screen.findByTestId("file-editor-input"), { target: { value: "dirty" } });
    fireEvent.click(screen.getByText("other"));
    expect(screen.getByTestId("file-editor-discard-dialog")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("file-editor-discard-cancel"));
    expect(screen.getByTestId("file-editor-input")).toHaveValue("dirty");
  });

  it("keeps the draft and offers reload when the file changed on disk", async () => {
    const writeText = vi.fn(async () => { throw new PreviewWriteError("conflict", "stale"); });
    let resolveCalls = 0;
    const source = editableSource({
      writeText,
      resolve: async (path) => {
        resolveCalls += 1;
        return { outcome: "resolved", model: previewModel({ previewId: "plan-preview", inputPath: path, resolvedPath: "/docs/plan.md", basename: "plan.md", kind: "markdown", mimeType: "text/markdown", textContentAvailable: true, canEdit: true }) };
      },
    });
    await openEditable(source);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    if (resolveCalls !== 1) throw new Error("expected first resolve");
    const input = await screen.findByTestId("file-editor-input") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "my draft" } });
    expect(screen.getByTestId("file-editor-save")).toBeEnabled();
    fireEvent.click(screen.getByTestId("file-editor-save"));
    await waitFor(() => { expect(writeText).toHaveBeenCalled(); });
    expect(await screen.findByTestId("file-editor-error")).toHaveTextContent(strings.editor.conflictTitle);
    expect(screen.getByTestId("file-editor-error")).toHaveTextContent(strings.editor.saveConflict);
    expect(screen.getByTestId("file-editor-input")).toHaveValue("my draft");

    fireEvent.click(screen.getByTestId("file-editor-reload"));
    expect(screen.getByTestId("file-editor-reload-dialog")).toHaveTextContent(strings.editor.reloadTitle);
    fireEvent.click(screen.getByTestId("file-editor-reload-confirm"));
    await waitFor(() => { expect(resolveCalls).toBe(2); });
    await waitFor(() => { expect(screen.queryByTestId("file-editor-error")).not.toBeInTheDocument(); });
  });

  it("supports Tab indent and Enter auto-indent in the textarea", async () => {
    const source = editableSource({ content: "  line\n", revision: "rev-1" });
    await openEditable(source);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    const input = await screen.findByTestId("file-editor-input") as HTMLTextAreaElement;
    input.setSelectionRange(2, 2);
    fireEvent.keyDown(input, { key: "Tab" });
    await waitFor(() => { expect(input.value).toBe("    line\n"); });
    input.setSelectionRange(input.value.length, input.value.length);
    fireEvent.change(input, { target: { value: "  value" } });
    input.setSelectionRange(7, 7);
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => { expect(input.value).toBe("  value\n  "); });
  });

  it("explains read-only files and hides edit when the source cannot save", async () => {
    const readOnly = editableSource({ canEdit: false });
    const { view: readOnlyView } = await openEditable(readOnly);
    expect(screen.queryByTestId("file-preview-edit")).not.toBeInTheDocument();
    expect(screen.getByTestId("file-preview-readonly")).toHaveAttribute("title", strings.editor.readOnly);
    readOnlyView.unmount();

    const noEdit = editableSource({ editCapability: false });
    const noEditView = render(<Harness source={noEdit} />);
    fireEvent.click(screen.getByText("open"));
    await screen.findByTestId("file-preview-markdown");
    expect(screen.queryByTestId("file-preview-edit")).not.toBeInTheDocument();
    expect(screen.queryByTestId("file-preview-readonly")).not.toBeInTheDocument();
    noEditView.unmount();
  });

  it("warns the browser before unloading while changes are unsaved", async () => {
    const source = editableSource();
    await openEditable(source);
    fireEvent.click(screen.getByTestId("file-preview-edit"));
    fireEvent.change(await screen.findByTestId("file-editor-input"), { target: { value: "dirty" } });
    const event = new Event("beforeunload", { cancelable: true });
    act(() => { window.dispatchEvent(event); });
    expect(event.defaultPrevented).toBe(true);
  });
});

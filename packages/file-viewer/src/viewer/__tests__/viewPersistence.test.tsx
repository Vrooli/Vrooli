import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { createMemoryViewPreferences } from "../../lib/viewPreferences.js";
import { writeViewPreference, VIEW_PREFERENCE_KEYS } from "../../lib/viewPreferences.js";
import { renderWithProviders as render } from "../../test-utils/index.js";
import { FileViewer } from "../FileViewer.js";
import { useFilePreviewController } from "../useFilePreviewController.js";
import { NO_CAPABILITIES, type PreviewSource } from "../../source/types.js";

function source(listDirectory: ReturnType<typeof vi.fn>): PreviewSource {
  return {
    scope: "session-1",
    capabilities: { ...NO_CAPABILITIES, parentFolders: true, locate: true },
    async resolve() {
      return {
        outcome: "resolved" as const,
        model: {
          previewId: "directory-1", inputPath: "/root", resolvedPath: "/root", basename: "root", kind: "directory" as const,
          mimeType: "inode/directory", sizeBytes: 0, canPreview: true, canDownload: false,
          textContentAvailable: false, listingAvailable: true, blobHref: "", expiresMs: 0,
        },
      };
    },
    async readText() { throw new Error("not a text target"); },
    listDirectory,
  };
}

function Harness({ previewSource }: { previewSource: PreviewSource }) {
  const controller = useFilePreviewController(previewSource);
  return <>
    <button onClick={() => { void controller.openPreview("/root"); }}>open</button>
    <FileViewer source={previewSource} controller={controller} presentation="dock" onClose={controller.close} />
  </>;
}

describe("persisted view options", () => {
  it("opens a directory with the ordering and hidden filter the person last chose, and remembers a new choice", async () => {
    const preferences = createMemoryViewPreferences();
    writeViewPreference(preferences, VIEW_PREFERENCE_KEYS.directorySort, "mtime_desc");
    writeViewPreference(preferences, VIEW_PREFERENCE_KEYS.directoryShowHidden, true);
    const listDirectory = vi.fn(async (_model, options: { sort: string; showHidden: boolean }) => ({
      resolvedPath: "/root", parentPath: "/", entries: [], totalEntries: 0, truncated: false,
      nextPageToken: "", effectiveSort: options.sort, sort: options.sort, showHidden: options.showHidden, warnings: [],
    }));
    const previewSource = source(listDirectory);
    render(<Harness previewSource={previewSource} />, { host: { viewPreferences: preferences } });
    fireEvent.click(screen.getByText("open"));

    await waitFor(() => { expect(listDirectory).toHaveBeenCalledWith(expect.objectContaining({ resolvedPath: "/root" }), expect.objectContaining({ sort: "mtime_desc", showHidden: true })); });
    fireEvent.change(await screen.findByTestId("directory-sort"), { target: { value: "name" } });
    await waitFor(() => { expect(preferences.read(VIEW_PREFERENCE_KEYS.directorySort)).toBe('"name"'); });
    await waitFor(() => { expect(listDirectory).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ sort: "name" })); });
    fireEvent.click(screen.getByTestId("directory-toggle-hidden"));
    await waitFor(() => { expect(preferences.read(VIEW_PREFERENCE_KEYS.directoryShowHidden)).toBe("false"); });
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";

const api = vi.hoisted(() => {
  const methods: Record<string, ReturnType<typeof vi.fn>> = {};
  return new Proxy(methods, {
    get(target, key: string) {
      return target[key] ??= vi.fn().mockResolvedValue({});
    },
  });
});

vi.mock("../../api/photoLibrary", () => ({
  photoLibraryClient: api,
  PhotoLibraryHTTPError: class PhotoLibraryHTTPError extends Error {
    status = 0;
  },
}));
vi.mock("./MetadataReindexPanel", () => ({ MetadataReindexPanel: () => null }));
vi.mock("./ThumbnailIndexPanel", () => ({ ThumbnailIndexPanel: () => null }));
vi.mock("./PhotoDataExportPanel", () => ({ PhotoDataExportPanel: () => null }));
vi.mock("./PhotoDataImportPanel", () => ({ PhotoDataImportPanel: () => null }));

import { PhotoLibraryPanel } from "./PhotoLibraryPanel";

describe("PhotoLibraryPanel forms", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.listLibraries!.mockResolvedValue({ libraries: [{
      id: "library-1",
      name: "Summer",
      timezone: "UTC",
      default_metadata_policy: "none",
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-01T00:00:00Z",
    }] });
    api.listAlbums!.mockResolvedValue({ albums: [] });
    api.listAssets!.mockResolvedValue({ assets: [], next_cursor: "" });
    api.listFolders!.mockResolvedValue({ folders: [] });
    api.listSavedSearches!.mockResolvedValue({ saved_searches: [] });
    api.listSubjects!.mockResolvedValue({ subjects: [] });
    api.getFacePolicy!.mockResolvedValue({ face_detection_enabled: false });
    api.getPetPolicy!.mockResolvedValue({ face_detection_enabled: false, revision: 0, pending_job_count: 0 });
    api.listImportRuns!.mockResolvedValue({ runs: [] });
    api.updateLibrary!.mockResolvedValue({});
  });

  afterEach(() => cleanup());

  it("keeps collection update accessible and submits on Enter", async () => {
    const user = userEvent.setup();
    renderWithProviders(<PhotoLibraryPanel />);
    const form = await screen.findByRole("form", { name: strings.photoLibrary.editCollection });
    const name = within(form).getByLabelText(strings.photoLibrary.collectionName);
    await user.type(name, "{Enter}");

    await waitFor(() => expect(api.updateLibrary!).toHaveBeenCalledWith("library-1", "Summer", "UTC", "none"));
  });
});

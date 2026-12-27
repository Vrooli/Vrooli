import { screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { LibrarySettings } from "./LibrarySettings";

const library = vi.hoisted(() => ({
  listLibraries: vi.fn(),
  createLibrary: vi.fn(),
  getFacePolicy: vi.fn(),
  getPetPolicy: vi.fn(),
  setFaceDetectionEnabled: vi.fn(),
  setPetDetectionEnabled: vi.fn(),
  listFolders: vi.fn(),
  restoreSourceFolder: vi.fn(),
  removeSourceFolder: vi.fn(),
  updateSourceFolder: vi.fn(),
  listSourceFolderLocations: vi.fn(),
  relinkSourceFolderLocation: vi.fn(),
  listAuditEvents: vi.fn(),
  importConfiguration: vi.fn(),
  exportConfiguration: vi.fn(),
}));
vi.mock("../api/photoLibrary", () => ({ photoLibraryClient: library }));
const folder = {
  id: "cups",
  label: "Cups",
  settings: {
    recursive: false,
    max_depth: 2,
    preserve_hierarchy: false,
    suggest_categories_on_import: true,
    default_tags: ["table"],
  },
};
beforeEach(() => {
  library.getFacePolicy.mockResolvedValue({ face_detection_enabled: true });
  library.getPetPolicy.mockResolvedValue({ pet_detection_enabled: false });
  library.listFolders.mockResolvedValue({ folders: [folder] });
});
afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("asks before removing detection data and can retry the change", async () => {
  library.getPetPolicy.mockRejectedValueOnce(new Error("Offline"));
  library.setFaceDetectionEnabled.mockRejectedValueOnce(new Error("Busy"));
  const { click, user, workspace } = page(<LibrarySettings />);
  await click(/^Try again$/);
  await user.click(await screen.findByRole("switch", { name: /Look for pets/ }));
  await waitFor(() => expect(library.setPetDetectionEnabled).toHaveBeenCalledWith("lib", true));
  const people = screen.getByRole("switch", { name: /Look for people/ });
  await user.click(people);
  await click(/^Close$/);
  expect(library.setFaceDetectionEnabled).not.toHaveBeenCalled();
  await user.click(people);
  await click(/^Turn off$/);
  expect(await screen.findByRole("alert")).toHaveTextContent(/Could not change/);
  expect(workspace.notify).toHaveBeenCalledWith("Busy");
  await click(/^Turn off$/);
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(library.setFaceDetectionEnabled).toHaveBeenLastCalledWith("lib", false);
});

it("saves folder rules as one change with trimmed tag lists", async () => {
  library.listFolders.mockRejectedValueOnce(new Error("Offline"));
  const { click, user } = page(<LibrarySettings />);
  await click(/^Try again$/);
  await click(/^Folder rules$/);
  await user.type(screen.getByRole("textbox", { name: /^Name$/ }), " and saucers");
  for (const name of [/Include subfolders/, /Keep the folder layout/, /Suggest categories/])
    await user.click(screen.getByRole("switch", { name }));
  const depth = screen.getByRole("spinbutton");
  await user.clear(depth);
  await user.type(depth, "4");
  await click(/^Basic$/);
  await click(/^Link only$/);
  await user.type(screen.getByRole("textbox", { name: /Default tags/ }), ", , clay, red  ");
  await click(/^Apply$/);
  await waitFor(() =>
    expect(library.updateSourceFolder).toHaveBeenCalledWith("lib", "cups", "Cups and saucers", {
      recursive: true,
      max_depth: 4,
      preserve_hierarchy: true,
      suggest_categories_on_import: false,
      metadata_policy: "basic",
      duplicate_handling: "link_only",
      default_tags: ["table", "clay", "red"],
    }),
  );
  expect(library.removeSourceFolder).not.toHaveBeenCalled();
});

it("relinks only a changed path, preserving the original digest and size", async () => {
  library.listSourceFolderLocations.mockImplementation((_library: string, _folder: string, cursor: string) =>
    Promise.resolve(
      cursor
        ? { locations: [{ relative_path: "cup.png", sha256: "hash", size_bytes: 140 }] }
        : { locations: [{ relative_path: "blue.png" }], next_cursor: "batch" },
    ),
  );
  const { click, user, workspace } = page(<LibrarySettings />);
  await click(/^Folder rules$/);
  await click(/^A file moved$/);
  await click(/^Show more$/);
  await screen.findByRole("option", { name: /cup\.png/ });
  expect(screen.getByRole("button", { name: /Link file/ })).toBeDisabled();
  await user.selectOptions(screen.getByRole("combobox"), "cup.png");
  const path = screen.getByRole("textbox", { name: /New path/ });
  await user.type(path, "cup.png");
  expect(screen.getByRole("button", { name: /Link file/ })).toBeDisabled();
  await user.type(path, "{Home}friday/");
  await click(/^Link file$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("File linked", undefined));
  expect(library.relinkSourceFolderLocation).toHaveBeenCalledWith("lib", "cups", {
    from_relative_path: "cup.png",
    to_relative_path: "friday/cup.png",
    sha256: "hash",
    size_bytes: 140,
    source_modified_at: "",
  });
  expect(path).toHaveValue("");
});

it("separates removal and restoration from normal folder edits", async () => {
  const { click } = page(<LibrarySettings />);
  await click(/^Folder rules$/);
  await click(/^Remove folder$/);
  await click(/^Cancel$/);
  expect(library.removeSourceFolder).not.toHaveBeenCalled();
  await click(/^Remove folder$/);
  expect(screen.getByText(/already here stay/)).toBeInTheDocument();
  await click(/^Remove folder$/);
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(library.removeSourceFolder).toHaveBeenCalledWith("lib", "cups");
  expect(library.updateSourceFolder).not.toHaveBeenCalled();
  await click(/^Removed folders$/);
  await click(/^Restore$/);
  expect(library.restoreSourceFolder).toHaveBeenCalledWith("lib", "cups");
  await click(/^Active folders$/);
  await click(/^Folder rules$/);
  await click(/^Close$/);
});

it("paginates library events after a failed read", async () => {
  library.listAuditEvents
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce({
      events: [{ id: "1", event_type: "added_files", quantity: 4, outcome: "ready", occurred_at: "2025-04-01" }],
      next_cursor: "older",
    })
    .mockResolvedValueOnce({
      events: [
        { id: "0", event_type: "library_created", quantity: 1, outcome: "ready", occurred_at: "2025-03-31" },
      ],
    });
  const { click } = page(<LibrarySettings />);
  await click(/^What happened$/);
  await click(/^Try again$/);
  await click(/^Older changes$/);
  expect(await screen.findByText(/library created/)).toBeInTheDocument();
  expect(screen.getByText(/added files/)).toBeInTheDocument();
  expect(library.listAuditEvents).toHaveBeenLastCalledWith("lib", "older");
  await click(/^Close$/);
});

it("backs up the library, distinguishes configuration from archives and surfaces restore errors", async () => {
  const createURL = vi.fn(() => "blob:test");
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = createURL;
    },
  );
  const anchor = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
  library.exportConfiguration.mockRejectedValueOnce(new Error("Busy")).mockResolvedValueOnce(new Blob());
  library.importConfiguration.mockRejectedValueOnce(new Error("Older settings"));
  const restore = vi.fn(() => Promise.resolve(new Response("Nonempty library", { status: 409 })));
  vi.stubGlobal("fetch", restore);
  const { click, user } = page(<LibrarySettings />);
  await click(/Take everything/);
  expect(screen.getByRole("link", { name: /Download library/ }).getAttribute("href")).toMatch(/\/lib\/backup$/);
  await click(/^Export library settings$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Busy");
  await click(/^Export library settings$/);
  expect(anchor).toHaveBeenCalledOnce();
  const input = screen.getByLabelText(/Restore a ZIP/);
  const config = Object.assign(new File(["{}"], "rules.json"), { text: () => Promise.resolve('{"version":1}') });
  await user.upload(input, config);
  await user.click(screen.getByRole("switch", { name: /Include detection/ }));
  await click(/Merge settings/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Older settings");
  expect(library.importConfiguration).toHaveBeenCalledWith("lib", { version: 1 }, true, expect.any(AbortSignal));
  const file = new File(["data"], "cups.zip");
  await user.upload(input, file);
  await click(/^Restore library$/);
  await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Nonempty library"));
  expect(restore).toHaveBeenCalledWith(
    expect.stringMatching(/\/lib\/restore$/),
    expect.objectContaining({ method: "POST", body: file }),
  );
  await click(/^Close$/);
});

it("does not fetch detection data until a library is open", () => {
  page(<LibrarySettings />, "/settings", { libraryId: "" });
  expect(screen.queryByRole("switch")).toBeNull();
  expect(library.getFacePolicy).not.toHaveBeenCalled();
});

it("offers restore on a new computer, reports committed counts and avoids a second submission", async () => {
  let complete: (value: Response) => void = () => undefined;
  const restore = vi.fn(
    () =>
      new Promise<Response>((resolve) => {
        complete = resolve;
      }),
  );
  vi.stubGlobal("fetch", restore);
  const { click, user } = page(<LibrarySettings />, "/settings?restore=1");
  const file = new File(["test"], "backup.zip");
  await user.upload(await screen.findByLabelText(/Restore a ZIP/), file);
  await click(/^Restore library$/);
  expect(screen.getByRole("status")).toHaveTextContent(/Keep this tab open/);
  expect(screen.getByRole("button", { name: /^Restore library$/ })).toBeDisabled();
  complete(Response.json({ library_id: "lib", assets: 51, albums: 3, subjects: 2, steps: 17 }));
  await screen.findByRole("link", { name: /Open Photos/ });
  const dialog = screen.getByRole("dialog");
  expect(dialog).toHaveTextContent(/Library restored/);
  expect(dialog).toHaveTextContent(/51/);
  expect(dialog).toHaveTextContent(/17/);
  expect(restore).toHaveBeenCalledTimes(1);
});

it("drops detection consent when a different settings file is chosen", async () => {
  const { click, user } = page(<LibrarySettings />);
  await click(/Take everything/);
  const input = screen.getByLabelText(/Restore a ZIP/);
  await user.upload(input, new File(["{}"], "a.json"));
  const policy = screen.getByRole("switch", { name: /Include detection/ });
  await user.click(policy);
  expect(policy).toBeChecked();
  await user.upload(input, new File(["{}"], "b.json"));
  expect(policy).not.toBeChecked();
});

it("reuses the new destination after a failed restore and switches only on request", async () => {
  const selectLibrary = vi.fn();
  library.listLibraries.mockResolvedValue({ libraries: [{ id: "lib", name: "Existing", timezone: "Asia/Tokyo" }] });
  library.createLibrary.mockResolvedValue({ id: "other", name: "Copy" });
  const restore = vi
    .fn()
    .mockResolvedValueOnce(new Response("Incomplete library", { status: 400 }))
    .mockResolvedValueOnce(Response.json({ library_id: "other", assets: 3, albums: 1, subjects: 0, steps: 4 }));
  vi.stubGlobal("fetch", restore);
  const { click, user } = page(<LibrarySettings />, "/settings?restore=1", { selectLibrary });
  await user.upload(await screen.findByLabelText(/Restore a ZIP/), new File(["data"], "cups.zip"));
  await user.click(screen.getByRole("switch", { name: /Restore to a new library/ }));
  expect(screen.getByRole("button", { name: /Create and restore/ })).toBeDisabled();
  await user.type(screen.getByRole("textbox", { name: /Library name/ }), " Copy ");
  await click(/Create and restore/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Incomplete library");
  expect(library.createLibrary).toHaveBeenCalledWith("Copy", "Asia/Tokyo", expect.any(AbortSignal));
  await click(/^Restore library$/);
  await screen.findByText(/Library restored/);
  expect(selectLibrary).not.toHaveBeenCalled();
  expect(library.createLibrary).toHaveBeenCalledTimes(1);
  expect(restore.mock.calls.map((c) => c[0])).toEqual([
    expect.stringMatching(/\/other\/restore$/),
    expect.stringMatching(/\/other\/restore$/),
  ]);
  await click(/^Open Photos$/);
  expect(selectLibrary).toHaveBeenCalledWith("other");
});

it("stops waiting for a stalled restore and advises checking for a late commit", async () => {
  const aborted = vi.fn();
  vi.stubGlobal(
    "fetch",
    (_url: string, init: RequestInit) =>
      new Promise((_resolve, reject) => {
        init.signal?.addEventListener("abort", () => {
          aborted();
          reject(new DOMException("Stopped", "AbortError"));
        });
      }),
  );
  const { click, user } = page(<LibrarySettings />, "/settings?restore=1");
  await user.upload(await screen.findByLabelText(/Restore a ZIP/), new File(["test"], "backup.zip"));
  await click(/^Restore library$/);
  await click(/^Stop waiting$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Check Photos and Settings");
  expect(aborted).toHaveBeenCalledOnce();
  expect(screen.getByRole("button", { name: /^Restore library$/ })).toBeEnabled();
  await click(/^Close$/);
  expect(screen.queryByRole("dialog")).toBeNull();
});

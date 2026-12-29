import { act, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { Route, Routes } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { StudioDocumentPage } from "./StudioDocumentPage";
import { StudioJobPage } from "./StudioJobPage";
import { clearStudioFiles, putStudioFile } from "./studioFileStore";
import { SPEAK_TEXT_KEY } from "./studioState";

const copy = strings.studio.batch;
const readButton = () => screen.queryByRole("button", { name: copy.documentReadAloud });
const fileId = "document-entry";

function open(id = fileId) {
  return render(
    <Routes>
      <Route path="/studio/document/:id?" element={<StudioDocumentPage />} />
      <Route path="/studio/:job" element={<StudioJobPage />} />
    </Routes>, { initialEntries: ["/studio/document/" + id] },
  );
}

function store(name: string, type: string, contents: string, text = vi.fn<() => Promise<string>>().mockResolvedValue(contents)) {
  // jsdom's File lacks Blob.text. Exercise the real file store and only
  // supply the browser read method for the chosen synthetic document.
  return putStudioFile(fileId, Object.assign(new File([contents], name, { type }), { text }));
}

afterEach(async () => {
  vi.unstubAllGlobals();
  await clearStudioFiles();
});

it("bounds the preview and speech draft independently, then waits for explicit playback", async () => {
  const contents = "x".repeat(12_000) + "Second paragraph " + "y".repeat(10_000);
  await store("notes.MD", "", contents);
  open();
  expect(screen.getByRole("status")).toHaveTextContent(copy.documentLoading);
  const preview = await screen.findByTestId("document-text");
  expect(preview.querySelector("pre")?.textContent).toBe(contents.slice(0, 12_000));
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("notes.MD");
  expect(screen.getByText(/22 KB/)).toBeVisible();
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: copy.documentReadAloud }));
  expect(screen.getByRole("textbox")).toHaveValue(contents.slice(0, 20_000));
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBe(contents.slice(0, 20_000));
  expect(screen.queryByLabelText(strings.studio.speak.audioAria)).toBeNull();
});

it.each(["", "removed"])("offers a return link for a missing local file (case %#)", async id => {
  open(id);
  await screen.findByText(copy.documentMissing);
  expect(readButton()).toBeNull();
  expect(screen.getByRole("link", { name: copy.documentBack })).toHaveAttribute("href", "/");
});

it.each([["upload.bin", "application/pdf"], ["local.PDF", ""]])("releases the preview for %s without sending binary data to speech", async (name, type) => {
  const create = vi.fn(() => "blob:document");
  const release = vi.fn();
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = create;
    static revokeObjectURL = release;
  });
  await store(name, type, "fixture");
  const view = open();
  expect(await screen.findByTitle(copy.documentPreviewTitle)).toHaveAttribute("src", "blob:document");
  expect(screen.getByRole("link", { name: copy.documentOpen })).toHaveAttribute("rel", "noreferrer");
  expect(readButton()).toBeNull();
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBeNull();
  view.unmount();
  expect(release).toHaveBeenCalledExactlyOnceWith("blob:document");
});

it.each([
  { name: "too-large.txt", type: "text/plain", bytes: 512_001, reads: 0 },
  { name: "binary.docx", type: "application/octet-stream", bytes: 1_048_576, reads: 0 },
  { name: "unreadable.txt", type: "text/plain", bytes: 0, reads: 1 },
])("keeps $name out of speech and preserves an existing draft", async ({ name, type, bytes, reads }) => {
  localStorage.setItem(SPEAK_TEXT_KEY, "existing draft");
  const read = vi.fn<() => Promise<string>>().mockRejectedValue(new Error("unreadable"));
  await store(name, type, "a".repeat(bytes), read);
  open();
  await screen.findByText(copy.documentUnsupported);
  expect(read).toHaveBeenCalledTimes(reads);
  expect(readButton()).toBeNull();
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBe("existing draft");
});

it("keeps whitespace-only files from replacing the speech draft", async () => {
  localStorage.setItem(SPEAK_TEXT_KEY, "keep");
  await store("empty", "text/plain", "    ");
  open();
  fireEvent.click(await screen.findByRole("button", { name: copy.documentReadAloud }));
  expect(screen.getByTestId("workspace-document")).toBeVisible();
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBe("keep");
});

it("ignores a slow file reader after leaving the document", async () => {
  let finish!: (text: string) => void;
  const pending = new Promise<string>(resolve => { finish = resolve; });
  await store("slow.csv", "", "data", vi.fn(() => pending));
  const view = open();
  await screen.findByRole("heading", { name: "slow.csv" });
  view.unmount();
  await act(async () => { finish("late data"); await pending; });
  expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBeNull();
});

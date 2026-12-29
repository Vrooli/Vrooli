import { strings } from "../../consts/strings";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { BatchDrop } from "./BatchDrop";
import * as files from "./studioFileStore";
import { BATCH_KEY, BATCH_LIMIT, formatBytes, itemFromFile, loadBatchHistory, saveBatchHistory } from "./studioState";

const file = (name: string, type = "") => new File(["x"], name, { type });
const group = () => screen.getByRole("group");
const rows = () => screen.queryAllByTestId("batch-item");
const choose = (...selection: File[]) => fireEvent.change(screen.getByLabelText(strings.studio.batch.chooseAria), {target: { files: selection }});
const mount = () => render(<BatchDrop />);

beforeEach(() => { localStorage.removeItem(BATCH_KEY); });
afterEach(() => { vi.restoreAllMocks(); });

it("tracks nested drag events, sorts four kinds and routes committed files to their job", async () => {
  const save = vi.spyOn(files, "putStudioFile").mockResolvedValue(true);
  mount();
  const transfer = { files: [file("talk.WAV"), file("clip", "video/mp4"), file("readme.md"), file("misc.bin")], dropEffect: "" };
  fireEvent.dragEnter(group());
  fireEvent.dragEnter(group());
  fireEvent.dragLeave(group());
  expect(group()).toHaveAttribute("data-dragging", "true");
  fireEvent.dragOver(group(), { dataTransfer: transfer });
  expect(transfer.dropEffect).toBe("copy");
  fireEvent.dragLeave(group());
  expect(group()).toHaveAttribute("data-dragging", "false");
  fireEvent.drop(group(), { dataTransfer: transfer });
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(strings.studio.batch.sortedCount));
  expect(rows().map(row => row.dataset.kind)).toEqual(["audio", "video", "documents", "other"]);
  expect(save).toHaveBeenCalledTimes(3);
  const saved = loadBatchHistory();
  expect(screen.getAllByRole("link").map(link => link.getAttribute("href"))).toEqual([
    "/studio/transcribe?item=" + saved[0]!.id, "/studio/transcribe?item=" + saved[1]!.id, "/studio/document/" + saved[2]!.id,
  ]);
  expect(rows()[3]).toHaveAttribute("data-state", "unsupported");
});

it("does not retain invisible files when the list is full or evict another recording", async () => {
  const save = vi.spyOn(files, "putStudioFile").mockResolvedValue(true);
  const remove = vi.spyOn(files, "deleteStudioFile").mockResolvedValue();
  const original = { ...itemFromFile(file("original.wav")), status: "ready" as const };
  saveBatchHistory([original]);
  mount();
  choose(...Array.from({ length: BATCH_LIMIT }, (_, i) => file(`${i}.wav`)));
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(strings.studio.batch.limit));
  expect(rows()).toHaveLength(BATCH_LIMIT);
  expect(screen.getByText(original.name)).toBeInTheDocument();
  expect(loadBatchHistory()).toHaveLength(BATCH_LIMIT);
  choose(file("overflow.wav"));
  expect(save).toHaveBeenCalledTimes(BATCH_LIMIT - 1);
  fireEvent.click(screen.getAllByRole("button", { name: strings.studio.batch.removeAria })[0]!);
  expect(rows()).toHaveLength(BATCH_LIMIT - 1);
  fireEvent.click(screen.getByRole("button", { name: strings.studio.batch.clear }));
  expect(remove).toHaveBeenCalledTimes(BATCH_LIMIT);
  expect(loadBatchHistory()).toEqual([]);
  expect(screen.getByRole("status")).toHaveTextContent(strings.studio.batch.cleared);
});

it("keeps a temporary recording available in the tab without advertising it across reloads", async () => {
  vi.spyOn(files, "putStudioFile").mockResolvedValue(false);
  const view = mount();
  const picker = vi.spyOn(screen.getByLabelText(strings.studio.batch.chooseAria), "click");
  fireEvent.click(screen.getByRole("button", { name: strings.studio.batch.choose }));
  expect(picker).toHaveBeenCalledOnce();
  choose(file("speech", "audio/wav"));
  await screen.findByText(strings.studio.batch.temporary);
  expect(screen.getByRole("link")).toHaveAttribute("href", expect.stringContaining("/studio/transcribe?item="));
  const peer = { ...itemFromFile(file("peer.pdf")), status: "ready" as const };
  saveBatchHistory([peer]);
  fireEvent(window, new StorageEvent("storage", { key: "unrelated" }));
  expect(rows()).toHaveLength(1);
  fireEvent(window, new StorageEvent("storage", { key: BATCH_KEY }));
  expect(rows()).toHaveLength(2);
  view.unmount();
  mount();
  expect(rows().map(row => row.dataset.name)).toEqual(["peer.pdf"]);
});

it("cleans a delayed commit after Clear and never resurrects its link or announcement", async () => {
  let finish!: (saved: boolean) => void;
  vi.spyOn(files, "putStudioFile").mockReturnValue(new Promise(resolve => { finish = resolve; }));
  const remove = vi.spyOn(files, "deleteStudioFile").mockResolvedValue();
  mount();
  choose(file("late.mp3"));
  expect(rows()[0]).toHaveAttribute("data-state", "sorting");
  expect(loadBatchHistory()).toEqual([]);
  fireEvent.click(screen.getByRole("button", { name: strings.studio.batch.clear }));
  await act(async () => { finish(true); await Promise.resolve(); });
  expect(rows()).toHaveLength(0);
  expect(remove.mock.calls[0]).toEqual(remove.mock.calls[1]);
  expect(screen.getByRole("status")).toHaveTextContent(strings.studio.batch.cleared);
  expect(loadBatchHistory()).toEqual([]);
});

it("drops invalid history and handles nonfinite and large file sizes", () => {
  for (const value of ["{", "null", "{}", '[{"name":"x","id":"../notes","size":2,"kind":"audio","status":"ready"}]']) {
    localStorage.setItem(BATCH_KEY, value);
    expect(loadBatchHistory()).toEqual([]);
  }
  expect([NaN, -1, 999, 1024, 1572864].map(formatBytes)).toEqual(["0 B", "0 B", "999 B", "1 KB", "1.5 MB"]);
});

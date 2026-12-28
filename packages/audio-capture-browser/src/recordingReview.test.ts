import { createElement } from "react";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { LocalRecordingReview } from "./LocalRecordingReview";
import { publishTemporaryReview, reviewKeys, updateReviewKey } from "./recordingReview";
import { IndexedDBTurnJournalStore } from "./turnJournal";
import * as recording from "./retiredRecording";

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("only loads audio on expansion and releases it on deletion", async () => {
  const expiresAt = Date.now() + 60_000;
  const store = IndexedDBTurnJournalStore.prototype;
  vi.spyOn(store, "listRetired").mockResolvedValue([
    { key: "mine", expiresAt }, { key: "other", expiresAt },
  ]);
  const remove = vi.spyOn(store, "remove").mockResolvedValue(undefined);
  const read = vi.spyOn(recording, "readRetiredRecordingWav").mockResolvedValue(new Blob());
  const revoke = vi.fn();
  vi.stubGlobal("URL", { createObjectURL: () => "blob:test", revokeObjectURL: revoke });
  updateReviewKey("mine", true);
  const { container } = render(createElement(LocalRecordingReview, { labels: {
    title: "Saved", notice: "Local", download: "WAV", remove: "Delete", close: "Close", unavailable: "Missing",
  } }));
  const button = await screen.findByText("Saved (1)");
  const dialog = container.querySelector("dialog")!;
  dialog.showModal = () => { dialog.open = true; };
  fireEvent.click(button);
  expect(read).not.toHaveBeenCalled();
  const detail = container.querySelector("details")!;
  detail.open = true;
  fireEvent(detail, new Event("toggle"));
  expect((await screen.findByText("WAV")).getAttribute("href")).toBe("blob:test");
  fireEvent.click(screen.getByText("Delete"));
  await waitFor(() => expect(revoke).toHaveBeenCalledWith("blob:test"));
  expect(remove).toHaveBeenCalledWith("mine");
  expect(reviewKeys()).toEqual([]);
  expect(container.querySelector("audio")).toBeNull();
});

it("keeps quota-limited review local to this page and warns before navigation", async () => {
  const expiresAt = Date.now() + 60_000;
  updateReviewKey("older", true);
  const store = IndexedDBTurnJournalStore.prototype;
  vi.spyOn(store, "listRetired").mockResolvedValue([
    { key: "mine", expiresAt }, { key: "other", expiresAt },
  ]);
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  updateReviewKey("mine", true);
  expect(reviewKeys()).toEqual(["older", "mine"]);
  render(createElement(LocalRecordingReview, { labels: {
    title: "Saved", notice: "Local", download: "WAV", remove: "Delete", close: "Close",
    unavailable: "Missing", temporary: "Download before reload",
  } }));
  expect((await screen.findByRole("alert")).textContent).toBe("Download before reload");
  expect(screen.getByText("Saved (1)")).toBeTruthy();
  updateReviewKey("mine", false);
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  expect(reviewKeys()).toEqual(["older"]);
});

it("releases unsaved WAVs on replacement, matching retry, expiry and page exit", () => {
  vi.useFakeTimers();
  try {
    const revoke = vi.fn();
    vi.stubGlobal("URL", { createObjectURL: () => "blob:temporary", revokeObjectURL: revoke });
    render(createElement(LocalRecordingReview, { labels: {
      title: "Saved", notice: "Local", download: "WAV", remove: "Delete", close: "Close", unavailable: "Missing",
    } }));
    const offer = (key: string) => act(() => publishTemporaryReview(key, () => new Blob()));
    offer("first");
    offer("second");
    act(() => publishTemporaryReview("first"));
    expect(screen.getByRole("link").getAttribute("href")).toBe("blob:temporary");
    act(() => publishTemporaryReview("second"));
    expect(screen.queryByRole("link")).toBeNull();
    offer("third");
    act(() => { vi.advanceTimersByTime(900_000); });
    expect(screen.queryByRole("link")).toBeNull();
    offer("fourth");
    fireEvent(window, new Event("pagehide"));
    expect(screen.queryByRole("link")).toBeNull();
    offer("fifth");
    fireEvent.click(screen.getByText("Delete"));
    expect(revoke).toHaveBeenCalledTimes(5);
  } finally {
    vi.useRealTimers();
  }
});

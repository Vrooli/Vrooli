import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { renderWithProviders } from "../../../test-utils";
import { InterruptedRecordingRecovery } from "./InterruptedRecordingRecovery";

const { listRetired, readRetiredRecordingWav } = vi.hoisted(() => ({
  listRetired: vi.fn(),
  readRetiredRecordingWav: vi.fn(),
}));

vi.mock("@vrooli/audio-capture-browser", () => ({
  REVIEW_CHANGED: "vrooli:local-recording-change",
  IndexedDBTurnJournalStore: class {
    static readonly RETENTION_MS = 24 * 60 * 60 * 1000;
    listRetired = listRetired;
  },
  readRetiredRecordingWav,
}));

const name = strings.dictationStudio.downloadInterruptedAudio;

describe("InterruptedRecordingRecovery", () => {
  const turn = { key: "retired:0", expiresAt: Date.now() + 3600_000 };
  const wav = new Blob(["audio"], { type: "audio/wav" });

  beforeEach(() => {
    listRetired.mockReset().mockResolvedValue([turn]);
    readRetiredRecordingWav.mockReset().mockResolvedValue(wav);
  });

  it("lists local metadata on mount and reads audio only on explicit download", async () => {
    const download = vi.fn();
    renderWithProviders(<InterruptedRecordingRecovery current={null} onDownload={download} />);
    const button = await screen.findByRole("button", { name });
    expect(readRetiredRecordingWav).not.toHaveBeenCalled();
    expect(download).not.toHaveBeenCalled();

    fireEvent.click(button);
    await waitFor(() => expect(download).toHaveBeenCalledOnce());
    expect(readRetiredRecordingWav).toHaveBeenCalledWith(expect.anything(), turn, expect.any(AbortSignal));
    expect(download).toHaveBeenCalledExactlyOnceWith(wav, "interrupted-dictation.wav");
  });

  it("drops an expired listing and skips the download if another tab already removed it", async () => {
    const download = vi.fn();
    readRetiredRecordingWav.mockResolvedValue(undefined);
    renderWithProviders(<InterruptedRecordingRecovery current={null} onDownload={download} />);

    fireEvent.click(await screen.findByRole("button", { name }));
    await waitFor(() => expect(screen.queryByRole("button", { name })).not.toBeInTheDocument());
    expect(download).not.toHaveBeenCalled();
  });

  it("cancels an in-flight local read on navigation even if storage resolves afterwards", async () => {
    let resolve!: (value: Blob) => void;
    const read = new Promise<Blob>((done) => { resolve = done; });
    readRetiredRecordingWav.mockReturnValue(read);
    const download = vi.fn();
    const { unmount } = renderWithProviders(<InterruptedRecordingRecovery current={null} onDownload={download} />);
    fireEvent.click(await screen.findByRole("button", { name }));
    const signal = readRetiredRecordingWav.mock.calls[0]?.[2] as AbortSignal;
    unmount();
    expect(signal.aborted).toBe(true);

    await act(async () => { resolve(wav); await read; });
    expect(download).not.toHaveBeenCalled();
  });

  it("distinguishes recordings from the same second, skipping the in-memory duplicate", async () => {
    const download = vi.fn();
    const other = { ...turn, key: "other:0" };
    const third = { ...turn, key: "third:0" };
    listRetired.mockResolvedValue([turn, other, third, { key: "expired", expiresAt: 0 }]);
    renderWithProviders(<InterruptedRecordingRecovery current={{ key: turn.key, blob: wav }} onDownload={download} />);
    const buttons = () => screen.getAllByRole("button", { name: new RegExp(name) });
    await waitFor(() => expect(buttons()).toHaveLength(3));
    expect(new Set(buttons().map(b => b.textContent)).size).toBe(3);
    fireEvent.click(buttons()[0]!);
    expect(readRetiredRecordingWav).not.toHaveBeenCalled();
    expect(download).toHaveBeenCalledExactlyOnceWith(wav, "interrupted-dictation.wav");
    fireEvent.click(buttons()[1]!);
    await waitFor(() => expect(download).toHaveBeenCalledTimes(2));
    expect(readRetiredRecordingWav).toHaveBeenCalledWith(expect.anything(), other, expect.any(AbortSignal));
  });

  it("retains a failed download for retry and refreshes after returning to a visible tab", async () => {
    readRetiredRecordingWav.mockRejectedValueOnce(new Error("storage busy"));
    const download = vi.fn();
    renderWithProviders(<InterruptedRecordingRecovery current={null} onDownload={download} />);
    const button = await screen.findByRole("button", { name });
    fireEvent.click(button);
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.dictationStudio.interruptedDownloadFailed);
    expect(download).not.toHaveBeenCalled();
    fireEvent.click(button);
    await waitFor(() => expect(download).toHaveBeenCalledOnce());
    expect(screen.queryByRole("alert")).toBeNull();
    listRetired.mockResolvedValue([]);
    fireEvent(document, new Event("visibilitychange"));
    await waitFor(() => expect(screen.queryByRole("button", { name })).toBeNull());
    listRetired.mockResolvedValue([turn]);
    fireEvent(window, new Event("focus"));
    expect(await screen.findByRole("button", { name })).toBeEnabled();
  });
});

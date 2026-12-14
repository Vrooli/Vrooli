import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { makeAttachment } from "./mocks/factories";
import { makeNotesMocks } from "./mocks/notes";

vi.mock("../../api/notes", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/notes")>();
  return { ...actual, ...makeNotesMocks() };
});

import { uploadAttachment } from "../../api/notes";
import { selectors } from "../../consts/selectors";
import { setLocale } from "../../i18n";
import { AttachmentUpload } from "./AttachmentUpload";

describe("AttachmentUpload", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("uploads the selected file for the note", async () => {
    const user = userEvent.setup();
    const file = new File(["hello"], "hello.txt", { type: "text/plain" });

    const { queryClient } = renderWithProviders(<AttachmentUpload noteId="note-1" />);
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
    await user.upload(screen.getByTestId(selectors.notes.attachmentFile).querySelector<HTMLInputElement>('input[type="file"]')!, file);
    expect(screen.getByText("hello.txt")).toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.notes.attachmentButton));

    await waitFor(() => {
      expect(uploadAttachment).toHaveBeenCalledWith("note-1", file);
    });
    expect(screen.getByTestId(selectors.notes.attachmentStatus).textContent).toContain("hello.txt");
    await waitFor(() => {
      expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: ["notes"] });
    });
  });

  it("keeps upload disabled until a file is selected", () => {
    renderWithProviders(<AttachmentUpload noteId="note-1" />);

    expect(screen.getByTestId(selectors.notes.attachmentButton)).toBeDisabled();
  });

  it("ignores a stale success after a new file is selected", async () => {
    const user = userEvent.setup();
    const firstUpload = deferred<Awaited<ReturnType<typeof uploadAttachment>>>();
    vi.mocked(uploadAttachment).mockImplementationOnce(() => firstUpload.promise);
    const fileA = new File(["a"], "a.txt", { type: "text/plain" });
    const fileB = new File(["b"], "b.txt", { type: "text/plain" });

    const { queryClient } = renderWithProviders(<AttachmentUpload noteId="note-1" />);
    const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
    await user.upload(screen.getByTestId(selectors.notes.attachmentFile).querySelector<HTMLInputElement>('input[type="file"]')!, fileA);
    await user.click(screen.getByTestId(selectors.notes.attachmentButton));
    await user.upload(screen.getByTestId(selectors.notes.attachmentFile).querySelector<HTMLInputElement>('input[type="file"]')!, fileB);
    await act(async () => {
      firstUpload.resolve(makeAttachment());
      await firstUpload.promise;
    });

    expect(screen.queryByTestId(selectors.notes.attachmentStatus)).toBeNull();
    expect(screen.getByTestId(selectors.notes.attachmentButton)).toBeEnabled();
    await waitFor(() => {
      expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: ["notes"] });
    });
  });

  it("ignores a stale failure after a new selection", async () => {
    const user = userEvent.setup();
    const failedUpload = deferred<Awaited<ReturnType<typeof uploadAttachment>>>();
    vi.mocked(uploadAttachment).mockImplementationOnce(() => failedUpload.promise);
    const file = new File(["a"], "a.txt", { type: "text/plain" });

    renderWithProviders(<AttachmentUpload noteId="note-1" />);
    const input = screen.getByTestId(selectors.notes.attachmentFile).querySelector<HTMLInputElement>('input[type="file"]')!;
    await user.upload(input, file);
    await user.click(screen.getByTestId(selectors.notes.attachmentButton));
    await user.upload(input, new File(["b"], "next.txt", { type: "text/plain" }));
    await act(async () => {
      failedUpload.reject(new Error("network failed"));
      await failedUpload.promise.catch(() => undefined);
    });

    expect(screen.queryByTestId(selectors.notes.attachmentStatus)).toBeNull();
    expect(screen.getByTestId(selectors.notes.attachmentButton)).toBeEnabled();
  });

  it("shows current failures and can retry with a new attempt", async () => {
    const user = userEvent.setup();
    vi.mocked(uploadAttachment)
      .mockRejectedValueOnce(new Error("network failed"))
      .mockResolvedValueOnce(makeAttachment());
    const file = new File(["a"], "retry.txt", { type: "text/plain" });

    renderWithProviders(<AttachmentUpload noteId="note-1" />);
    await user.upload(screen.getByTestId(selectors.notes.attachmentFile).querySelector<HTMLInputElement>('input[type="file"]')!, file);
    await user.click(screen.getByTestId(selectors.notes.attachmentButton));
    await waitFor(() => {
      expect(screen.getByTestId(selectors.notes.attachmentStatus).textContent).toContain("network failed");
    });

    await user.click(screen.getByTestId(selectors.notes.attachmentButton));
    await waitFor(() => {
      expect(screen.getByTestId(selectors.notes.attachmentStatus).textContent).toContain("retry.txt");
    });
  });
});

function deferred<Value>() {
  let resolve!: (value: Value) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<Value>((promiseResolve, promiseReject) => {
    resolve = promiseResolve;
    reject = promiseReject;
  });
  return { promise, resolve, reject };
}

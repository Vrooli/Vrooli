import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { API_BASE } from "../../api/client";
import type { BackupPreview, RestoreJob } from "../../api/portability";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { NativeRestore } from "./NativeRestore";

const copy = strings.pages.portability;
const background = copy.nativeRestore;
const root = `${API_BASE}/api/v1/portability/imports/native`;
const summary: BackupPreview = {
  version: 1, timezone: "UTC", digest: "9".repeat(64), exported_at: "2026-12-01T01:00:00Z",
  counts: { work_items: 1_200, calendar_events: 10_007, commitments: 1, manual_actuals: 10_000 },
  focus_needs_review: 1, can_restore: true, already_restored: false,
};
const queued: RestoreJob = { id: "restore-1", state: "queued", records: 0, bytes: 4 * 1024 * 1024, expires_at: "2099-01-01T01:00:00Z" };
const validating: RestoreJob = { ...queued, state: "validating", records: 1_207 };
const previewed: RestoreJob = { ...queued, state: "previewed", records: 21_208, preview: summary };
const applying: RestoreJob = { ...previewed, state: "applying" };
const restored: RestoreJob = { ...previewed, state: "restored", preview: { ...summary, can_restore: false } };
const canceled: RestoreJob = { ...queued, state: "canceled" };
const failed: RestoreJob = { ...queued, state: "failed", failure: "work_items record 51 is incomplete" };
const fetchFailure = () => Response.json({}, { status: 503 });

function largeFile() {
  return new File([new Uint8Array(queued.bytes)], "large-backup.json", { type: "application/json" });
}

function registerWorkspace(initialJob: RestoreJob | null) {
  let status = initialJob;
  const latest = vi.fn(() => Response.json({ job: status }));
  const upload = vi.fn((_file: BodyInit | null | undefined, _key: string | null, _signal?: AbortSignal | null): Response | Promise<Response> => {
    status = queued;
    return Response.json(queued, { status: 202 });
  });
  const apply = vi.fn((_url: string, _digest: string | null, _body: BodyInit | null | undefined) => {
    status = restored;
    return Response.json({ ...applying, state: "apply_queued" }, { status: 202 });
  });
  const cancel = vi.fn((_url: string) => {
    status = canceled;
    return Response.json(canceled);
  });
  const fetch = vi.fn((url: string, request?: RequestInit) => {
    const headers = new Headers(request?.headers);
    if (request?.method === "POST" && url === root) return Promise.resolve(upload(request.body, headers.get("X-Planner-Import-Key"), request.signal));
    if (url.endsWith("/apply")) return Promise.resolve(apply(url, headers.get("X-Planner-Backup-Digest"), request?.body));
    if (request?.method === "DELETE") return Promise.resolve(cancel(url));
    if (url === root) return Promise.resolve(latest());
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  return { latest, upload, apply, cancel, setLatest: (job: RestoreJob) => { status = job; } };
}

function pickFile() { return screen.getByLabelText(copy.chooseFile, { exact: false }); }

function waitForUploadAbort(signal: AbortSignal | null | undefined, onAbort?: () => void) {
  if (!signal) throw new Error("missing upload abort signal");
  return new Promise<Response>((_, reject) => {
    signal.addEventListener("abort", () => {
      onAbort?.();
      reject(new DOMException("The upload was aborted", "AbortError"));
    }, { once: true });
  });
}

afterEach(() => vi.unstubAllGlobals());

it("validates large backups in the background, restores the full preview on reopen, and applies its exact digest only on confirmation", async () => {
  const workspace = registerWorkspace(null);
  const user = userEvent.setup();
  const file = largeFile();
  const screenInstance = renderWithProviders(<NativeRestore />);
  await user.upload(pickFile(), file);
  expect(screen.getByText(background.largeFile)).toBeVisible();
  await user.click(screen.getByRole("button", { name: copy.preview }));
  expect(await screen.findByText(background.state.queued)).toBeVisible();
  expect(workspace.upload).toHaveBeenCalledExactlyOnceWith(file, expect.stringMatching(/^[\da-f]{8}-[\da-f]{4}-4[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/), expect.any(AbortSignal));
  expect(screen.queryByRole("button", { name: copy.apply })).toBeNull();

  workspace.setLatest(validating);
  expect(await screen.findByText(background.state.validating, undefined, { timeout: 3500 })).toBeVisible();
  expect(screen.getByText(background.records)).toBeVisible();
  workspace.setLatest(previewed);
  screenInstance.unmount();
  renderWithProviders(<NativeRestore />);
  expect(await screen.findByText(background.state.previewed)).toBeVisible();
  expect(screen.getByText(copy.contents)).toBeVisible();
  expect(screen.getByText(copy.focusReview)).toBeVisible();
  expect(screen.getByText(background.expires)).toBeVisible();
  expect(workspace.apply).not.toHaveBeenCalled();
  expect(pickFile()).not.toBeVisible();
  await user.click(screen.getByRole("button", { name: copy.apply }));
  expect(await screen.findByText(background.state.restored)).toBeVisible();
  expect(workspace.apply).toHaveBeenCalledExactlyOnceWith(`${root}/${previewed.id}/apply`, summary.digest, undefined);
  expect(workspace.upload).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button", { name: copy.apply })).toBeNull();
});

it("withholds background confirmation for an occupied destination and cancels the staged backup", async () => {
  const workspace = registerWorkspace({ ...previewed, preview: { ...summary, can_restore: false } });
  renderWithProviders(<NativeRestore />);
  expect(await screen.findByText(copy.occupied)).toBeVisible();
  expect(screen.queryByRole("button", { name: copy.apply })).toBeNull();
  await userEvent.setup().click(screen.getByRole("button", { name: background.cancel }));
  expect(await screen.findByText(background.state.canceled)).toBeVisible();
  expect(workspace.cancel).toHaveBeenCalledExactlyOnceWith(`${root}/${previewed.id}`);
  expect(pickFile()).toBeEnabled();
});

it("reconciles a cancellation that reached the server after the restore committed", async () => {
  const workspace = registerWorkspace(applying);
  workspace.cancel.mockImplementationOnce(() => {
    workspace.setLatest(restored);
    return Response.json({ code: "restore_conflict", message: "restore already finished" }, { status: 409 });
  });
  renderWithProviders(<NativeRestore />);
  await userEvent.setup().click(await screen.findByRole("button", { name: background.cancel }));
  expect(await screen.findByText(background.state.restored)).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("button", { name: background.cancel })).toBeNull();
});

it("recovers a failed status check and retries an uncertain upload with the original request key", async () => {
  const workspace = registerWorkspace(null);
  workspace.latest.mockImplementationOnce(fetchFailure);
  workspace.upload.mockImplementationOnce(fetchFailure);
  const user = userEvent.setup();
  renderWithProviders(<NativeRestore />);
  await user.upload(pickFile(), largeFile());
  expect(await screen.findByRole("alert")).toHaveTextContent(background.statusError);
  expect(screen.getByRole("button", { name: copy.preview })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: background.retryStatus }));
  await user.click(screen.getByRole("button", { name: copy.preview }));
  expect(await screen.findByRole("alert")).toHaveTextContent(background.commandError);
  await user.click(screen.getByRole("button", { name: copy.preview }));
  expect(await screen.findByText(background.state.queued)).toBeVisible();
  expect(workspace.upload.mock.calls).toHaveLength(2);
  expect(workspace.upload.mock.calls[1]?.slice(0, 2)).toEqual(workspace.upload.mock.calls[0]?.slice(0, 2));
});

it("aborts a pending upload, checks for a staged job, and retains the file and retry key", async () => {
  const workspace = registerWorkspace(null);
  workspace.upload.mockImplementationOnce((_, __, signal) => waitForUploadAbort(signal));
  const user = userEvent.setup();
  const file = largeFile();
  renderWithProviders(<NativeRestore />);
  await user.upload(pickFile(), file);
  await user.click(screen.getByRole("button", { name: copy.preview }));
  expect(await screen.findByText(background.uploading)).toBeVisible();
  await user.click(screen.getByRole("button", { name: background.cancelUpload }));
  expect(await screen.findByText(background.uploadStopped)).toBeVisible();
  expect(workspace.upload.mock.calls[0]?.[2]?.aborted).toBe(true);
  expect(workspace.latest).toHaveBeenCalledTimes(2);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(workspace.cancel).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: copy.preview }));
  expect(await screen.findByText(background.state.queued)).toBeVisible();
  expect(workspace.upload.mock.calls[1]?.slice(0, 2)).toEqual(workspace.upload.mock.calls[0]?.slice(0, 2));
  expect(workspace.upload.mock.calls[1]?.[2]?.aborted).toBe(false);
});

it("shows the staged job if the server accepted the upload before the browser canceled", async () => {
  const workspace = registerWorkspace(null);
  workspace.upload.mockImplementationOnce((_, __, signal) => waitForUploadAbort(signal, () => workspace.setLatest(queued)));
  const user = userEvent.setup();
  renderWithProviders(<NativeRestore />);
  await user.upload(pickFile(), largeFile());
  await user.click(screen.getByRole("button", { name: copy.preview }));
  await user.click(await screen.findByRole("button", { name: background.cancelUpload }));
  expect(await screen.findByText(background.state.queued)).toBeVisible();
  expect(screen.queryByText(background.uploadStopped)).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
  await user.click(await screen.findByRole("button", { name: background.cancel }));
  expect(await screen.findByText(background.state.canceled)).toBeVisible();
  expect(workspace.cancel).toHaveBeenCalledExactlyOnceWith(`${root}/${queued.id}`);
});

it("shows the status recovery action if it cannot reconcile a canceled upload", async () => {
  const workspace = registerWorkspace(null);
  workspace.upload.mockImplementationOnce((_, __, signal) => waitForUploadAbort(signal, () => workspace.latest.mockImplementationOnce(fetchFailure)));
  const user = userEvent.setup();
  renderWithProviders(<NativeRestore />);
  await user.upload(pickFile(), largeFile());
  await user.click(screen.getByRole("button", { name: copy.preview }));
  await user.click(await screen.findByRole("button", { name: background.cancelUpload }));
  expect(await screen.findByRole("alert")).toHaveTextContent(background.statusError);
  expect(screen.queryByText(background.uploadStopped)).toBeNull();
  await user.click(screen.getByRole("button", { name: background.retryStatus }));
  await waitFor(() => expect(screen.getByRole("button", { name: copy.preview })).toBeEnabled());
});

it("reports a safe validation failure and hides confirmation for an expired preview", async () => {
  const workspace = registerWorkspace(failed);
  const open = renderWithProviders(<NativeRestore />);
  expect(await screen.findByText(background.state.failed)).toBeVisible();
  expect(screen.getByRole("status")).toHaveTextContent(failed.failure ?? "");
  expect(pickFile()).toBeEnabled();
  workspace.setLatest({ ...previewed, expires_at: "2020-01-01T01:00:00Z" });
  open.unmount();
  renderWithProviders(<NativeRestore />);
  expect(await screen.findByText(background.expired)).toBeVisible();
  expect(screen.queryByRole("button", { name: copy.apply })).toBeNull();
  expect(screen.queryByRole("button", { name: background.cancel })).toBeNull();
});

it("shows an already-restored background receipt without offering to apply again", async () => {
  const workspace = registerWorkspace({ ...restored, preview: { ...summary, can_restore: false, already_restored: true } });
  renderWithProviders(<NativeRestore />);
  expect(await screen.findByText(copy.alreadyRestored)).toBeVisible();
  expect(screen.queryByRole("button", { name: copy.apply })).toBeNull();
  expect(workspace.apply).not.toHaveBeenCalled();
});

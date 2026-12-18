import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { makeApiError } from "../../api/client";
import { downloadWorkspaceFile, getLatestNativeExport, getLatestNativeRestore, inspectBackup, type BackupPreview } from "../../api/portability";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { WorkspaceBackup } from "./WorkspaceBackup";

vi.mock("../../api/portability", () => ({
  downloadWorkspaceFile: vi.fn(),
  getLatestNativeExport: vi.fn(),
  getLatestNativeRestore: vi.fn(),
  inspectBackup: vi.fn(),
}));

const copy = strings.pages.portability;

const preview: BackupPreview = {
  version: 1,
  exported_at: "2031-03-12T00:00:00Z",
  timezone: "America/New_York",
  digest: "a".repeat(64),
  counts: { work_items: 2, commitments: 1, manual_actuals: 4 },
  focus_needs_review: 1,
  can_restore: true,
  already_restored: false,
};

beforeEach(async () => {
  vi.resetAllMocks();
  vi.mocked(getLatestNativeExport).mockResolvedValue(null);
  vi.mocked(getLatestNativeRestore).mockResolvedValue(null);
  await setLocale("en");
});
afterEach(cleanup);

it("checks the selected file before the owner confirms and applies that exact preview", async () => {
  const user = userEvent.setup();
  const file = new File(["workspace"], "workspace.json", { type: "application/json" });
  vi.mocked(inspectBackup).mockResolvedValueOnce(preview).mockResolvedValueOnce({ ...preview, can_restore: false });
  renderWithProviders(<WorkspaceBackup />);

  expect(screen.getByRole("button", { name: "Preview backup" })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "Restore this backup" })).toBeNull();
  await user.upload(screen.getByLabelText(/Backup file/), file);
  await user.click(screen.getByRole("button", { name: "Preview backup" }));
  const confirm = await screen.findByRole("button", { name: "Restore this backup" });
  expect(screen.getByRole("status")).toHaveTextContent("Tasks: 2");
  expect(screen.getByRole("status")).toHaveTextContent("timers remain stopped");
  expect(inspectBackup).toHaveBeenCalledExactlyOnceWith(file, undefined);

  await user.click(confirm);
  expect(await screen.findByText(i18n.t(copy.saved))).toBeVisible();
  expect(inspectBackup).toHaveBeenLastCalledWith(file, preview.digest);
});

it("withholds the restore action on a conflict and clears a stale preview when the file changes", async () => {
  const user = userEvent.setup();
  const file = new File(["first"], "first.json", { type: "application/json" });
  const replacement = new File(["other"], "other.json", { type: "application/json" });
  vi.mocked(inspectBackup).mockResolvedValueOnce({ ...preview, can_restore: false })
    .mockRejectedValueOnce(makeApiError("invalid_request", "backup format or version is unsupported", 400));
  renderWithProviders(<WorkspaceBackup />);

  await user.upload(screen.getByLabelText(/Backup file/), file);
  await user.click(screen.getByRole("button", { name: "Preview backup" }));
  expect(await screen.findByText(i18n.t(copy.occupied))).toBeVisible();
  expect(screen.queryByRole("button", { name: "Restore this backup" })).toBeNull();

  await user.upload(screen.getByLabelText(/Backup file/), replacement);
  expect(screen.queryByText(i18n.t(copy.occupied))).toBeNull();
  await user.click(screen.getByRole("button", { name: "Preview backup" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("backup format or version is unsupported");
  expect(vi.mocked(inspectBackup)).toHaveBeenLastCalledWith(replacement, undefined);
});

it("keeps calendar titles and accepted sessions private by default", async () => {
  const user = userEvent.setup();
  vi.mocked(downloadWorkspaceFile).mockResolvedValue(undefined);
  renderWithProviders(<WorkspaceBackup timezone="UTC" />);

  await user.click(screen.getByRole("button", { name: "Download calendar (ICS)" }));
  expect(downloadWorkspaceFile).toHaveBeenCalledWith("calendar.ics", expect.objectContaining({ includeTitles: false, includeSessions: false }));
  await user.click(screen.getByRole("switch", { name: "Include titles" }));
  await user.click(screen.getByRole("switch", { name: "Include accepted sessions" }));
  await user.click(screen.getByRole("button", { name: "Download calendar (ICS)" }));
  expect(downloadWorkspaceFile).toHaveBeenLastCalledWith("calendar.ics", expect.objectContaining({ includeTitles: true, includeSessions: true }));
});


it("reports a rejected apply and never reuses the old digest after selecting another file", async () => {
  const user = userEvent.setup();
  const original = new File(["original"], "original.json", { type: "application/json" });
  const replacement = new File(["replacement"], "replacement.json", { type: "application/json" });
  const replacementPreview = { ...preview, digest: "b".repeat(64) };
  vi.mocked(inspectBackup)
    .mockResolvedValueOnce(preview)
    .mockRejectedValueOnce(makeApiError("restore_conflict", "Destination changed after preview", 409))
    .mockResolvedValueOnce(replacementPreview)
    .mockResolvedValueOnce({ ...replacementPreview, can_restore: false, already_restored: true });
  renderWithProviders(<WorkspaceBackup />);
  const input = screen.getByLabelText(i18n.t(copy.chooseFile), { exact: false });
  const previewButton = screen.getByRole("button", { name: i18n.t(copy.preview) });
  const confirm = { name: i18n.t(copy.apply) };

  await user.upload(input, original);
  await user.click(previewButton);
  await user.click(await screen.findByRole("button", confirm));
  expect(await screen.findByRole("alert")).toHaveTextContent("Destination changed after preview");
  expect(screen.queryByText(i18n.t(copy.saved))).not.toBeInTheDocument();
  expect(inspectBackup).toHaveBeenNthCalledWith(2, original, preview.digest);

  await user.upload(input, replacement);
  expect(screen.queryByRole("button", confirm)).not.toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.click(previewButton);
  expect(inspectBackup).toHaveBeenNthCalledWith(3, replacement, undefined);
  await user.click(await screen.findByRole("button", confirm));
  expect(inspectBackup).toHaveBeenNthCalledWith(4, replacement, replacementPreview.digest);
  expect(await screen.findByText(i18n.t(copy.alreadyRestored))).toBeVisible();
  expect(screen.queryByRole("button", confirm)).not.toBeInTheDocument();
});

it("surfaces download failures and lets the owner try another export", async () => {
  const user = userEvent.setup();
  vi.mocked(downloadWorkspaceFile).mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce(undefined);
  renderWithProviders(<WorkspaceBackup />);

  await user.click(screen.getByRole("button", { name: i18n.t(copy.workspace) }));
  expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(copy.downloadError));
  await user.click(screen.getByRole("button", { name: i18n.t(copy.actuals) }));
  expect(downloadWorkspaceFile).toHaveBeenNthCalledWith(1, "workspace.json");
  expect(downloadWorkspaceFile).toHaveBeenNthCalledWith(2, "actuals.csv");
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

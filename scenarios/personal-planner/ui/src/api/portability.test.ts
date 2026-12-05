import { afterEach, expect, it, vi } from "vitest";

import { applyNativeRestore, downloadWorkspaceFile, getLatestNativeExport, getLatestNativeRestore, inspectBackup, type BackupPreview } from "./portability";

const preview: BackupPreview = {
  version: 1, exported_at: "2030-05-11T00:00:00Z", timezone: "UTC", digest: "a".repeat(64),
  counts: { work_items: 1 }, focus_needs_review: 1, can_restore: true, already_restored: false,
};

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("reads raw JSON bytes at the preview endpoint and applies only with that backup digest", async () => {
  const backup = new File(['{"version":1}'], "workspace.json", { type: "application/json" });
  const fetch = vi.fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(Response.json(preview))
    .mockResolvedValueOnce(Response.json({ ...preview, can_restore: false }));
  vi.stubGlobal("fetch", fetch);

  expect(await inspectBackup(backup)).toEqual(preview);
  expect((await inspectBackup(backup, preview.digest)).can_restore).toBe(false);
  const [previewRequest, restoreRequest] = fetch.mock.calls;
  expect(previewRequest?.[0]).toEqual(expect.stringContaining("/api/v1/portability/restore/preview"));
  expect(restoreRequest?.[0]).toEqual(expect.stringMatching(/\/api\/v1\/portability\/restore$/));
  for (const request of [previewRequest, restoreRequest]) {
    expect(request?.[1]?.body).toBe(backup);
    expect(request?.[1]?.method).toBe("POST");
    expect(new Headers(request?.[1]?.headers).get("Content-Type")).toBe("application/json");
  }
  expect(new Headers(previewRequest?.[1]?.headers).get("X-Planner-Backup-Digest")).toBeNull();
  expect(new Headers(restoreRequest?.[1]?.headers).get("X-Planner-Backup-Digest")).toBe(preview.digest);
});

it("preserves structured errors from preview and download without attempting a file save", async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ code: "invalid_request", message: "Backup version unsupported" }, { status: 400 }))
    .mockResolvedValueOnce(Response.json({ code: "invalid_request", message: "Invalid dates" }, { status: 400 }));
  vi.stubGlobal("fetch", fetch);
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click");
  const file = new File(["{}"], "workspace.json", { type: "application/json" });

  await expect(inspectBackup(file)).rejects.toMatchObject({ status: 400, message: expect.stringContaining("Backup version unsupported") });
  await expect(downloadWorkspaceFile("calendar.ics")).rejects.toMatchObject({ status: 400, message: expect.stringContaining("Invalid dates") });
  expect(click).not.toHaveBeenCalled();
});

it("rejects malformed previews and applies without an exact restore receipt", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ ...preview, counts: { work_items: "one" } }))
    .mockResolvedValueOnce(Response.json({ ...preview, can_restore: false, digest: "b".repeat(64) }))
    .mockResolvedValueOnce(Response.json({ ...preview, can_restore: true })));
  const file = new File(["{}"], "workspace.json");
  await expect(inspectBackup(file)).rejects.toMatchObject({ code: "invalid_response", status: 502 });
  await expect(inspectBackup(file, preview.digest)).rejects.toMatchObject({ code: "invalid_response" });
  await expect(inspectBackup(file, preview.digest)).rejects.toMatchObject({ code: "invalid_response" });
});

it("distinguishes an empty job lookup from a missing envelope and pins restore acknowledgments", async () => {
  const job = { id: "restore-1", state: "applying", expires_at: "2030-05-12T00:00:00Z", records: 1, bytes: 123, preview };
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ job: null }))
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ job: { ...job, state: "previewed", preview: undefined } }))
    .mockResolvedValueOnce(Response.json({ ...job, id: "another-job" }))
    .mockResolvedValueOnce(Response.json(job)));
  await expect(getLatestNativeExport()).resolves.toBeNull();
  await expect(getLatestNativeRestore()).rejects.toMatchObject({ code: "invalid_response" });
  await expect(getLatestNativeRestore()).rejects.toMatchObject({ code: "invalid_response" });
  await expect(applyNativeRestore(job.id, preview.digest)).rejects.toMatchObject({ code: "invalid_response" });
  await expect(applyNativeRestore(job.id, preview.digest)).resolves.toEqual(job);
});

it("does not download a successful HTML proxy fallback as a Planner backup", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(new Response("<html>fallback</html>", {
    headers: { "Content-Type": "text/html" },
  })));
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click");
  await expect(downloadWorkspaceFile("workspace.json")).rejects.toMatchObject({ code: "invalid_response" });
  expect(click).not.toHaveBeenCalled();
});

it("exports native JSON and a date-selected ICS through temporary browser downloads", async () => {
  vi.useFakeTimers();
  const createObjectURL = vi.fn(() => "blob:planner-fixture");
  const revokeObjectURL = vi.fn();
  vi.stubGlobal("URL", class FixtureURL extends URL {
    static createObjectURL = createObjectURL;
    static revokeObjectURL = revokeObjectURL;
  });
  const downloads: { name: string; url: string; wasAttached: boolean }[] = [];
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    downloads.push({ name: this.download, url: this.href, wasAttached: this.isConnected });
  });
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ version: 1 }))
    .mockResolvedValueOnce(new Response("BEGIN:VCALENDAR", { headers: { "Content-Type": "text/calendar" } }));
  vi.stubGlobal("fetch", fetch);

  await downloadWorkspaceFile("workspace.json");
  await downloadWorkspaceFile("calendar.ics", {
    from: "2030-05-01", through: "2030-05-03", includeTitles: false, includeSessions: true,
  });
  expect(fetch).toHaveBeenNthCalledWith(1, expect.stringMatching(/\/api\/v1\/portability\/workspace\.json$/));
  expect(fetch).toHaveBeenNthCalledWith(2, expect.stringContaining("calendar.ics?from=2030-05-01&through=2030-05-03&include_titles=false&include_sessions=true"));
  expect(downloads).toEqual([
    { name: "personal-planner-workspace.json", url: "blob:planner-fixture", wasAttached: true },
    { name: "personal-planner-calendar.ics", url: "blob:planner-fixture", wasAttached: true },
  ]);
  expect(document.querySelector("a[download]")).not.toBeInTheDocument();
  expect(revokeObjectURL).not.toHaveBeenCalled();
  vi.runOnlyPendingTimers();
  expect(revokeObjectURL).toHaveBeenCalledTimes(2);
  expect(revokeObjectURL).toHaveBeenCalledWith("blob:planner-fixture");
});

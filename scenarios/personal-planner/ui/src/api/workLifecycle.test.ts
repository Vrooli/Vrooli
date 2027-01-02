import { afterEach, expect, it, vi } from "vitest";

import {
  archiveTask, findLifecycleTasks, permanentlyDeleteTask, previewTaskDeletion, undoTaskArchive,
  type ArchiveTask, type WorkDeletionPreview,
} from "./workLifecycle";

const task: ArchiveTask = { id: "work/chore #1", title: "Prepare notes", archive_revision: "archive-7" };
const preview: WorkDeletionPreview = {
  task, allocations: 2, actuals: 1, focus_sessions: 0, milestone_links: 1, digest: "0123456789abcdef".repeat(4),
};

afterEach(() => vi.unstubAllGlobals());

it("encodes a scoped task search and returns the server records", async () => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json([])).mockResolvedValueOnce(Response.json([task]));
  vi.stubGlobal("fetch", fetch);

  await expect(findLifecycleTasks(false, "")).resolves.toEqual([]);
  await expect(findLifecycleTasks(true, "utilities & taxes")).resolves.toEqual([task]);
  expect(fetch).toHaveBeenNthCalledWith(1, expect.stringContaining("/api/v1/work/lifecycle?scope=active&search="), undefined);
  expect(fetch).toHaveBeenNthCalledWith(2, expect.stringContaining("/api/v1/work/lifecycle?scope=archived&search=utilities+%26+taxes"), undefined);
});

it("rejects malformed deletion previews before they reach the confirmation UI", async () => {
  vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValueOnce(Response.json({ ...preview, digest: "unusable" })));
  await expect(previewTaskDeletion(task.id)).rejects.toMatchObject({ status: 502, code: "invalid_response" });
});

it("archives by encoded task ID and carries the archive receipt on undo", async () => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json(task)).mockResolvedValueOnce(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);

  const archived = await archiveTask(task.id);
  expect(archived).toEqual(task);
  await undoTaskArchive(archived);
  expect(fetch).toHaveBeenNthCalledWith(1, expect.stringContaining("/work/work%2Fchore%20%231/archive"), { method: "POST" });
  expect(fetch).toHaveBeenNthCalledWith(2, expect.stringContaining("/work/work%2Fchore%20%231/archive/undo"), {
    method: "POST", headers: { "X-Planner-Archive-Revision": task.archive_revision },
  });
});

it("reads the deletion preview without mutation and submits its digest only on DELETE", async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json(preview))
    .mockResolvedValueOnce(Response.json({ code: "deletion_conflict", message: "Task changed after preview" }, { status: 409 }));
  vi.stubGlobal("fetch", fetch);

  const reviewed = await previewTaskDeletion(task.id);
  expect(reviewed).toEqual(preview);
  expect(fetch).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("/work/work%2Fchore%20%231/deletion-preview"), undefined);
  await expect(permanentlyDeleteTask(reviewed)).rejects.toMatchObject({
    status: 409, code: "deletion_conflict", message: expect.stringContaining("Task changed after preview"),
  });
  expect(fetch).toHaveBeenNthCalledWith(2, expect.stringContaining("/work/work%2Fchore%20%231/permanent"), {
    method: "DELETE", headers: { "X-Planner-Deletion-Digest": preview.digest },
  });
});

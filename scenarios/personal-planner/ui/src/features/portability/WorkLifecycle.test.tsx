import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { makeApiError } from "../../api/client";
import {
  archiveTask, findLifecycleTasks, permanentlyDeleteTask, previewTaskDeletion, undoTaskArchive,
  type ArchiveTask, type WorkDeletionPreview,
} from "../../api/workLifecycle";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { WorkLifecycle } from "./WorkLifecycle";

vi.mock("../../api/workLifecycle", () => ({
  archiveTask: vi.fn(),
  findLifecycleTasks: vi.fn(),
  permanentlyDeleteTask: vi.fn(),
  previewTaskDeletion: vi.fn(),
  undoTaskArchive: vi.fn(),
}));

const copy = strings.pages.workLifecycle;
const task: ArchiveTask = { id: "fixture-task", title: "Write the rehearsal notes" };
const archivedTask: ArchiveTask = { ...task, archived_at: "2030-04-21T15:00:00Z", archive_revision: "archive-7" };
const preview: WorkDeletionPreview = {
  task: archivedTask, allocations: 3, actuals: 4, focus_sessions: 1, milestone_links: 2, digest: "preview-1",
};

function mountLifecycle() {
  const user = userEvent.setup();
  renderWithProviders(
    <SettingsList.Group label={i18n.t(strings.pages.portability.title)}>
      <WorkLifecycle />
    </SettingsList.Group>,
  );
  return user;
}

async function openArchive(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: i18n.t(copy.manage) }));
}

beforeEach(async () => {
  vi.resetAllMocks();
  await setLocale("en");
});

afterEach(cleanup);

describe("WorkLifecycle", () => {
  it("loads work only when opened, archives the selected task and sends the returned archive receipt on undo", async () => {
    let active = [task];
    vi.mocked(findLifecycleTasks).mockImplementation(() => Promise.resolve(active));
    vi.mocked(archiveTask).mockImplementation(() => {
      active = [];
      return Promise.resolve(archivedTask);
    });
    vi.mocked(undoTaskArchive).mockImplementation(() => {
      active = [task];
      return Promise.resolve();
    });
    const user = mountLifecycle();
    expect(findLifecycleTasks).not.toHaveBeenCalled();
    await openArchive(user);

    await user.click(await screen.findByRole("button", { name: i18n.t(copy.archiveTask, { title: task.title }) }));
    expect(archiveTask).toHaveBeenCalledExactlyOnceWith(task.id);
    expect(await screen.findByText(i18n.t(copy.archived))).toBeVisible();
    expect(await screen.findByText(i18n.t(copy.empty))).toBeVisible();
    expect(previewTaskDeletion).not.toHaveBeenCalled();
    expect(permanentlyDeleteTask).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: i18n.t(copy.undo) }));
    expect(undoTaskArchive).toHaveBeenCalledExactlyOnceWith(archivedTask);
    expect(await screen.findByText(i18n.t(copy.restored))).toBeVisible();
    expect(await screen.findByRole("button", { name: i18n.t(copy.archiveTask, { title: task.title }) })).toBeVisible();
    expect(screen.queryByRole("button", { name: i18n.t(copy.undo) })).not.toBeInTheDocument();
  });

  it("searches trimmed task names within the chosen scope and recovers after a list failure", async () => {
    vi.mocked(findLifecycleTasks).mockResolvedValueOnce([task]).mockRejectedValueOnce(new Error("offline")).mockResolvedValue([]);
    const user = mountLifecycle();
    await openArchive(user);
    expect(await screen.findByText(task.title)).toBeVisible();
    expect(findLifecycleTasks).toHaveBeenCalledWith(false, "");

    await user.click(screen.getByRole("switch", { name: i18n.t(copy.showArchived) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(copy.error));
    expect(findLifecycleTasks).toHaveBeenCalledWith(true, "");
    await user.type(screen.getByRole("searchbox", { name: i18n.t(copy.find) }), "  invoices  ");
    await user.click(screen.getByRole("button", { name: i18n.t(copy.search) }));
    expect(await screen.findByText(i18n.t(copy.empty))).toBeVisible();
    expect(findLifecycleTasks).toHaveBeenLastCalledWith(true, "invoices");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows every deletion consequence and requires explicit confirmation of the current digest", async () => {
    let archived = [archivedTask];
    const refreshed = { ...preview, actuals: 5, digest: "preview-2" };
    vi.mocked(findLifecycleTasks).mockImplementation((showArchived) => Promise.resolve(showArchived ? archived : []));
    vi.mocked(previewTaskDeletion).mockResolvedValueOnce(preview).mockResolvedValueOnce(preview).mockResolvedValueOnce(refreshed);
    vi.mocked(permanentlyDeleteTask)
      .mockRejectedValueOnce(makeApiError("deletion_conflict", "Task changed after the preview", 409))
      .mockImplementationOnce(() => {
        archived = [];
        return Promise.resolve();
      });
    const user = mountLifecycle();
    await openArchive(user);
    await user.click(screen.getByRole("switch", { name: i18n.t(copy.showArchived) }));
    const review = await screen.findByRole("button", { name: i18n.t(copy.reviewDeletion, { title: task.title }) });
    const confirmation = i18n.t(copy.confirm, { title: task.title });
    expect(screen.queryByRole("button", { name: i18n.t(copy.permanent) })).not.toBeInTheDocument();

    await user.click(review);
    const details = within(await screen.findByRole("region", { name: confirmation }));
    expect(previewTaskDeletion).toHaveBeenCalledExactlyOnceWith(task.id);
    expect(details.getByText(i18n.t(copy.consequences, { allocations: 3, actuals: 4, focus: 1, milestones: 2 }))).toBeVisible();
    expect(permanentlyDeleteTask).not.toHaveBeenCalled();
    await user.click(details.getByRole("button", { name: i18n.t(copy.cancel) }));
    expect(screen.queryByRole("region", { name: confirmation })).not.toBeInTheDocument();
    expect(permanentlyDeleteTask).not.toHaveBeenCalled();

    await user.click(review);
    await user.click(await screen.findByRole("button", { name: i18n.t(copy.permanent) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Task changed after the preview");
    expect(permanentlyDeleteTask).toHaveBeenCalledExactlyOnceWith(preview);
    expect(screen.queryByText(i18n.t(copy.deleted))).not.toBeInTheDocument();
    expect(screen.getByText(task.title)).toBeVisible();

    await user.click(review);
    const updatedDetails = within(await screen.findByRole("region", { name: confirmation }));
    expect(updatedDetails.getByText(i18n.t(copy.consequences, { allocations: 3, actuals: 5, focus: 1, milestones: 2 }))).toBeVisible();
    await user.click(updatedDetails.getByRole("button", { name: i18n.t(copy.permanent) }));
    expect(permanentlyDeleteTask).toHaveBeenLastCalledWith(refreshed);
    expect(await screen.findByText(i18n.t(copy.deleted))).toBeVisible();
    await waitFor(() => expect(screen.queryByText(task.title)).not.toBeInTheDocument());
  });

  it("restores a previously archived task from its listing and preserves it on a failed restore", async () => {
    let archived = [archivedTask];
    vi.mocked(findLifecycleTasks).mockImplementation((showArchived) => Promise.resolve(showArchived ? archived : []));
    vi.mocked(undoTaskArchive).mockRejectedValueOnce(new Error("offline")).mockImplementationOnce(() => {
      archived = [];
      return Promise.resolve();
    });
    const user = mountLifecycle();
    await openArchive(user);
    await user.click(screen.getByRole("switch", { name: i18n.t(copy.showArchived) }));
    const restore = await screen.findByRole("button", { name: i18n.t(copy.restoreTask, { title: task.title }) });
    await user.click(restore);
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(copy.error));
    expect(restore).toBeVisible();
    await user.click(restore);
    expect(undoTaskArchive).toHaveBeenLastCalledWith(archivedTask);
    expect(await screen.findByText(i18n.t(copy.restored))).toBeVisible();
    expect(await screen.findByText(i18n.t(copy.empty))).toBeVisible();
  });
});

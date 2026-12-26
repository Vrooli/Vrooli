import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { JobState } from "../api/jobs";
import { ActivityPage } from "./index";

const api = vi.hoisted(() => ({
  listJobs: vi.fn(),
  cancelJob: vi.fn(),
  schedule: vi.fn(),
  rateJob: vi.fn(),
  clearJobRating: vi.fn(),
  listHeld: vi.fn(),
  feedback: vi.fn(),
  installAdapter: vi.fn(),
  installModel: vi.fn(),
  listImportRuns: vi.fn(),
  listImportRepairQueue: vi.fn(),
}));
vi.mock("../api/jobs", async (original) => ({
  ...(await original<typeof import("../api/jobs")>()),
  jobsClient: api,
  rateJob: api.rateJob,
  clearJobRating: api.clearJobRating,
}));
vi.mock("../api/models", async (original) => ({
  ...(await original<typeof import("../api/models")>()),
  modelsClient: { installModel: api.installModel, getModelStorage: () => Promise.resolve({ report: null }) },
}));
vi.mock("../api/evidence", () => ({ schedule: api.schedule, adaptersClient: api }));
vi.mock("../api/quarantine", () => ({ listQuarantinedOutputs: api.listHeld }));
vi.mock("../api/safetyFeedback", () => ({ recordSafetyFeedback: api.feedback }));
vi.mock("../api/photoLibrary", () => ({ photoLibraryClient: api }));

function Destination() {
  return <output>{useLocation().search}</output>;
}
const work = { id: "work", operation: "resize", state: JobState.QUEUED, resultMeta: {} };
const done = {
  ...work,
  state: JobState.SUCCEEDED,
  resultRef: "out/finished.png",
  finishedAt: { seconds: 1234567890n },
  message: "Saved",
};
const held = { id: 1, reasonCode: "review", jobId: "held", originalRef: "out/blocked.png" };
const sheet = () => within(screen.getByRole("dialog"));

beforeEach(() => {
  api.listHeld.mockResolvedValue({ outputs: [], total: 0 });
  api.listJobs.mockResolvedValue({ jobs: [] });
});
afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});
function activity(...jobs: unknown[]) {
  api.listJobs.mockResolvedValue({ jobs });
  return page(<ActivityPage />, "/activity", { libraryId: "" });
}

it("separates empty, active, scheduled and paused work from older history", async () => {
  const { unmount } = activity();
  expect(await screen.findByRole("link", { name: /^Make$/ })).toHaveAttribute("href", "/make");
  unmount();
  api.listJobs
    .mockRejectedValueOnce(new Error("Unavailable"))
    .mockResolvedValueOnce({
      jobs: [
        { ...work, id: "now", state: JobState.RUNNING, estimatedSeconds: 50, progress: 30, message: "Running" },
        { ...work, id: "pause", message: "Stopped", resultMeta: { start_after: "paused" } },
        { ...work, id: "later", message: "Scheduled", resultMeta: { start_after: "2999-01-01T00:00:00Z" } },
        { ...work, id: "cancel", state: JobState.CANCELING },
      ],
      nextCursor: "before",
    })
    .mockResolvedValueOnce({ jobs: [{ ...work, id: "old", state: JobState.CANCELED, operation: "batch_convert" }] });
  const { click } = page(<ActivityPage />, "/activity", { libraryId: "" });
  await click(/^Try again$/);
  expect(await screen.findByRole("heading", { name: /Now/ })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: /Next/ })).toBeInTheDocument();
  expect(screen.getByText(/Running/)).toHaveTextContent("≈ 35 s");
  expect(screen.getAllByRole("button", { name: /Carry on/ })).toHaveLength(2);
  expect(screen.queryByRole("button", { name: /Pause/ })).toBeNull();
  await click(/^Older jobs$/);
  expect(await screen.findByText(/batch convert/)).toBeInTheDocument();
  expect(api.listJobs).toHaveBeenCalledWith(
    { cursor: "before", limit: 50 },
    expect.objectContaining({ signal: expect.anything() }),
  );
});

it("offers pause or tonight for queued work and resume on paused downloads", async () => {
  const { click, unmount } = activity(work);
  await click(/tonight/);
  expect(api.schedule).toHaveBeenCalledWith(work.id, "tonight");
  await click(/^Pause$/);
  expect(api.schedule).toHaveBeenCalledWith(work.id, "pause");
  unmount();
  const paused = activity({ ...work, operation: "adapter_install", resultMeta: { start_after: "paused" } });
  await paused.click(/Carry on/);
  expect(api.schedule).toHaveBeenLastCalledWith(work.id, "resume");
});

it("asks before stopping a running edit, with no unsupported pause action", async () => {
  api.cancelJob.mockRejectedValueOnce(new Error("Finishing"));
  const { click, user, workspace } = activity({ ...work, state: JobState.RUNNING });
  await click(/^Cancel job$/);
  await click(/^Close$/);
  expect(api.cancelJob).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: /tonight|Pause/ })).toBeNull();
  await click(/^Cancel job$/);
  await user.click(sheet().getByRole("button", { name: /Cancel job/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Finishing");
  expect(workspace.notify).toHaveBeenCalledWith("Finishing");
  await user.click(sheet().getByRole("button", { name: /Cancel job/ }));
  expect(api.cancelJob).toHaveBeenCalledWith({ id: work.id });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("withholds thumbnails until requested and sends the exact output to Studio", async () => {
  api.listJobs.mockResolvedValue({ jobs: [done] });
  const { click } = page(
    <>
      <ActivityPage />
      <Destination />
    </>,
    "/activity",
    { expert: true, libraryId: "" },
  );
  await click(/Saved/);
  expect(sheet().getByText(/Job details/)).toBeInTheDocument();
  expect(sheet().queryByRole("img")).toBeNull();
  await click(/^Show result$/);
  expect(sheet().getByRole("img").getAttribute("src")).toMatch(/finished\.png$/);
  await click(/^Open in Studio$/);
  expect(screen.getByRole("status")).toHaveTextContent("?input=out%2Ffinished.png");
  fireEvent.error(sheet().getByRole("img"));
  expect(sheet().getByText(/history remains/)).toBeInTheDocument();
  await click(/^Close$/);
});

it("keeps a failed rating editable and clears existing ratings only after a second action", async () => {
  api.rateJob.mockRejectedValueOnce(new Error("Offline"));
  const { click, user, unmount } = activity(done);
  await click(/Saved/);
  expect(sheet().getByRole("button", { name: /Rate result/ })).toBeDisabled();
  await click(/^4$/);
  await user.type(sheet().getByRole("textbox"), "Fine lines");
  await click(/Rate result/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  await click(/Rate result/);
  expect(api.rateJob).toHaveBeenCalledWith(work.id, 4, "Fine lines");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  unmount();
  const previous = activity({ ...done, rating: { score: 5, note: "Favourite" } });
  await previous.click(/Saved/);
  await previous.click(/^Clear rating$/);
  expect(api.clearJobRating).not.toHaveBeenCalled();
  await previous.user.click(sheet().getByText(/^Clear rating$/));
  expect(api.clearJobRating).toHaveBeenCalledWith(work.id);
});

it("uses the right installer for each failed download", async () => {
  api.installAdapter.mockResolvedValue({ alreadyInstalled: false });
  api.installModel.mockResolvedValue({ alreadyInstalled: true });
  const { click, workspace } = activity(
    {
      ...work,
      id: "one",
      state: JobState.FAILED,
      operation: "model_install",
      request: { modelId: "big" },
      error: "Low space",
    },
    {
      ...work,
      id: "two",
      state: JobState.FAILED,
      operation: "adapter_install",
      request: { adapters: ["clay"] },
      error: "Connection lost",
    },
  );
  await click(/Low space/);
  expect(sheet().getByRole("link", { name: /Models/ })).toHaveAttribute("href", "/toolkit?tab=models");
  await click(/^Try again$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Already installed"));
  expect(api.installModel).toHaveBeenCalledWith({ id: "big" });
  await click(/Connection lost/);
  await click(/^Try again$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Download started"));
  expect(api.installAdapter).toHaveBeenCalledWith({ id: "clay" });
});

it("shows withheld results only once, records feedback and never loads their images", async () => {
  api.listHeld
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce({ outputs: [held], total: 2 })
    .mockResolvedValueOnce({ outputs: [{ ...held, id: 2, jobId: "another" }], total: 2 });
  const { click } = activity(
    { ...work, id: "held", state: JobState.FAILED, error: "Duplicate" },
    { ...work, id: "refusal", state: JobState.FAILED, resultMeta: { failure_kind: "refused" } },
  );
  await click(/^Try again$/);
  await click(/^Review$/);
  expect(screen.queryByText(/^Duplicate$/)).toBeNull();
  await click(/^Unsure$/);
  expect(api.feedback).toHaveBeenCalledWith("held", "uncertain", { outputRef: "out/blocked.png" });
  expect(screen.queryByRole("img")).toBeNull();
  await click(/^Close$/);
  await click(/^Show more$/);
  await waitFor(() => expect(screen.getAllByRole("button", { name: /^Review$/ })).toHaveLength(2));
  expect(api.listHeld).toHaveBeenCalledWith(25, 1);
  await click(/^Look at it$/);
  expect(sheet().queryByRole("button", { name: /Show result/ })).toBeNull();
  await click(/^Right to stop it$/);
  expect(api.feedback).toHaveBeenLastCalledWith("refusal", "confirmed", { outputRef: undefined });
});

it("pauses analysis, retries failed work and lets interrupted imports resume from their folder", async () => {
  api.listImportRuns.mockRejectedValueOnce(new Error("Busy")).mockResolvedValue({
    runs: [
      { id: "one", status: "interrupted", source_folder_label: "Old", imported_count: 2, total_count: 8 },
      { id: "two", status: "running", source_folder_label: "Today", imported_count: 1, total_count: 8 },
      { id: "done", status: "finished", source_folder_label: "Hidden", imported_count: 5, total_count: 5 },
    ],
  });
  api.listImportRepairQueue.mockImplementation((_id: string, cursor: string) =>
    Promise.resolve(
      cursor
        ? { items: [{ relative_path: "glass.jpg", outcome_code: "unsupported" }] }
        : { items: [{ relative_path: "cups.jpg", error: "Link missing" }], next_cursor: "second" },
    ),
  );
  const actions: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, init: RequestInit) => {
      if (init.method === "POST" && typeof init.body === "string")
        actions.push((JSON.parse(init.body) as { action: string }).action);
      return Promise.resolve(
        Response.json({ running: 1, done: 4, pending: 3, failed: 2, paused: actions.at(-1) === "pause" }),
      );
    }),
  );
  const { user, click, workspace } = page(<ActivityPage />);
  await click(/^Try again$/);
  await click(/^Pause$/);
  await click(/^Carry on$/);
  await click(/^Retry$/);
  expect(actions).toEqual(["pause", "resume", "retry"]);
  expect(screen.queryByText(/^Hidden$/)).toBeNull();
  await click(/^Choose folder again$/);
  await click(/1\+ to look at/);
  await click(/^Close$/);
  await click(/1\+ to look at/);
  await click(/^Show more$/);
  expect(await screen.findByText(/^unsupported$/)).toBeInTheDocument();
  expect(api.listImportRepairQueue).toHaveBeenCalledWith("lib", "second");
  await user.click(sheet().getByRole("button", { name: /Choose folder/ }));
  expect(workspace.bringIn).toHaveBeenCalledTimes(2);
});

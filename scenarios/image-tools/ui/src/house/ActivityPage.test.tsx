import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { JobState } from "../api/jobs";
import { ActivityPage } from "./index";

const api = vi.hoisted(() => ({
  listJobs: vi.fn(),
  getJob: vi.fn(),
  edits: vi.fn(),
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
vi.mock("../api/steps", () => ({ stepsApi: { list: api.edits } }));
vi.mock("../api/evidence", () => ({ schedule: api.schedule, adaptersClient: api }));
vi.mock("../api/quarantine", () => ({ listQuarantinedOutputs: api.listHeld }));
vi.mock("../api/safetyFeedback", () => ({ recordSafetyFeedback: api.feedback }));
vi.mock("../api/photoLibrary", () => ({ photoLibraryClient: api }));

function Destination() {
  return <output>{useLocation().search}</output>;
}
const work = { id: "work", operation: "resize", state: JobState.QUEUED, resultMeta: {}, resultRefs: [] };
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
  api.edits.mockResolvedValue([]);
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
  expect(screen.getByRole("button", { name: /Carry on/ })).toBeEnabled();
  expect(screen.getByRole("button", { name: /Start now/ })).toBeEnabled();
  expect(screen.queryByRole("button", { name: /^Pause$/ })).toBeNull();
  await click(/^Older jobs$/);
  expect(await screen.findByText(/batch convert/)).toBeInTheDocument();
  expect(api.listJobs).toHaveBeenCalledWith(
    { cursor: "before", limit: 50, activity: true },
    expect.objectContaining({ signal: expect.anything() }),
  );
});

it("distinguishes an active capacity check from a job waiting on a refused claim", async () => {
  activity(
    { ...work, id: "starting", state: JobState.ADMITTING, message: "preparing" },
    { ...work, id: "waiting", message: "waiting for 3.50 GiB streamed GPU memory", resultMeta: { capacity_wait: "true" } },
  );
  expect(await screen.findByText(/^Preparing$/)).toBeInTheDocument();
  expect(screen.getByText(/^Waiting for capacity$/)).toBeInTheDocument();
});

it("offers pause or tonight for queued work and resume on paused downloads", async () => {
  const { click, unmount } = activity(work);
  await click(/Start at 11 PM/);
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
  expect(screen.queryByRole("button", { name: /Start at 11 PM|Pause/ })).toBeNull();
  await click(/^Cancel job$/);
  await user.click(sheet().getByRole("button", { name: /Cancel job/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Finishing");
  expect(workspace.notify).toHaveBeenCalledWith("Finishing");
  await user.click(sheet().getByRole("button", { name: /Cancel job/ }));
  expect(api.cancelJob).toHaveBeenCalledWith({ id: work.id });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("withholds thumbnails until requested and sends the exact output to Studio", async () => {
  const resultMeta = {
    tier: "local-cpu",
    execution_tier: "local-gpu",
    gpu_claim_bytes: "12884901888",
    gpu_residency: "resident",
    gpu_driver_reserved_bytes: "462422016",
    gpu_observed_free_bytes: "14889779200",
    gpu_available_before_claim_bytes: "13958643712",
    inference_placement: "sequential_cpu_offload",
  };
  api.listJobs.mockResolvedValue({ jobs: [{ ...done, resultMeta }] });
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
  const receipt = sheet().getByText(/gpu_claim_bytes/);
  expect(receipt).toHaveTextContent('"tier": "local-gpu"');
  expect(receipt).toHaveTextContent('"gpu_claim_bytes": "12884901888"');
  expect(receipt).toHaveTextContent('"gpu_residency": "resident"');
  expect(receipt).toHaveTextContent('"gpu_driver_reserved_bytes": "462422016"');
  expect(receipt).toHaveTextContent('"gpu_observed_free_bytes": "14889779200"');
  expect(receipt).toHaveTextContent('"gpu_available_before_claim_bytes": "13958643712"');
  expect(receipt).toHaveTextContent('"inference_placement": "sequential_cpu_offload"');
  expect(sheet().queryByRole("img")).toBeNull();
  await click(/^Show result$/);
  expect(sheet().getByRole("img").getAttribute("src")).toMatch(/finished\.png$/);
  fireEvent.error(sheet().getByRole("img"));
  expect(sheet().getByText(/history remains/)).toBeInTheDocument();
  await click(/^Try again$/);
  await click(/^Open in Studio$/);
  expect(screen.getByText(/^\?input=out%2Ffinished\.png$/)).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).toBeNull();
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
  api.installAdapter.mockResolvedValue({ alreadyInstalled: false, jobId: "adapter-retry" });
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
  expect(sheet().getByRole("link", { name: /View model/ })).toHaveAttribute("href", "/toolkit?tab=models&model=big");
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
    {
      ...work,
      id: "refusal",
      state: JobState.FAILED,
      resultMeta: { failure_kind: "refused", safety_review: "refused" },
    },
  );
  await click(/^Try again$/);
  await click(/^Review$/);
  expect(screen.queryByText(/^Duplicate$/)).toBeNull();
  expect(sheet().getByText(/cannot be released/)).toBeInTheDocument();
  expect(sheet().queryByText(/^review$/)).toBeNull();
  await click(/^Unsure$/);
  expect(api.feedback).toHaveBeenCalledWith("held", "uncertain", { outputRef: "out/blocked.png" });
  expect(screen.queryByRole("img")).toBeNull();
  await click(/^Close$/);
  await click(/^Show more$/);
  await waitFor(() => expect(screen.getAllByRole("button", { name: /^Review$/ })).toHaveLength(2));
  expect(api.listHeld).toHaveBeenCalledWith(25, 1);
  await click(/^Details$/);
  expect(sheet().queryByRole("button", { name: /Show result/ })).toBeNull();
  await click(/^Right to stop it$/);
  expect(api.feedback).toHaveBeenLastCalledWith("refusal", "confirmed", { outputRef: undefined });
});

it("pauses analysis, retries failed work and lets interrupted imports resume from their folder", async () => {
  api.listImportRuns.mockRejectedValueOnce(new Error("Busy")).mockResolvedValue({
    runs: [
      {
        id: "one",
        status: "interrupted",
        pending_count: 6,
        source_folder_label: "Old",
        imported_count: 2,
        total_count: 8,
      },
      { id: "two", status: "running", source_folder_label: "Today", imported_count: 1, total_count: 8 },
      { id: "done", status: "finished", source_folder_label: "Hidden", imported_count: 5, total_count: 5 },
    ],
  });
  api.listImportRepairQueue.mockImplementation((_id: string, cursor: string) =>
    Promise.resolve(
      cursor
        ? {
            items: [
              { kind: "import", relative_path: "glass.jpg", outcome_code: "image_dimensions_limit", can_retry: false },
            ],
          }
        : {
            items: [{ kind: "import", relative_path: "cups.jpg", error: "Link missing", can_retry: true }],
            next_cursor: "second",
          },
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
  expect(await screen.findByText(/dimensions exceed/)).toBeInTheDocument();
  expect(api.listImportRepairQueue).toHaveBeenCalledWith("lib", "second");
  await user.click(sheet().getByRole("button", { name: /Choose folder/ }));
  expect(workspace.bringIn).toHaveBeenCalledTimes(2);
});

it("refreshes live work without downloading an unchanged page of history", async () => {
  const first = { jobs: [work], nextCursor: "before" };
  api.listJobs
    .mockResolvedValueOnce(first)
    .mockResolvedValueOnce({ jobs: [{ ...done, id: "old" }] })
    .mockResolvedValue(first);
  const { click } = page(<ActivityPage />, "/activity", { libraryId: "" });
  await click(/^Older jobs$/);
  await screen.findByText(/^Saved$/);
  await click(/^Refresh activity$/);
  await waitFor(() => expect(api.listJobs).toHaveBeenCalledTimes(3));
  expect(api.listJobs.mock.calls.map((call) => call[0].cursor)).toEqual(["", "before", ""]);
  expect(screen.getByText(/^Saved$/)).toBeInTheDocument();
});

it("follows a deep link to the saved edit outside the visible history", async () => {
  api.getJob.mockResolvedValueOnce({ job: { ...done, id: "detached" } });
  api.edits.mockResolvedValueOnce([{ id: "p/a", photo_id: "a b", title: "Print" }]);
  page(<ActivityPage />, "/activity?job=detached", { libraryId: "" });
  expect(await screen.findByRole("link", { name: /Continue in Studio · Print/ })).toHaveAttribute(
    "href",
    "/studio/a%20b?picture=p%2Fa",
  );
  expect(api.edits).toHaveBeenCalledWith({ job_id: "detached" });
  expect(api.getJob).toHaveBeenCalledOnce();
});

it("does not repeat an active install or submit a bulk repair from an old setup job", async () => {
  const old = {
    ...work,
    state: JobState.FAILED,
    operation: "model_install",
    request: { modelId: "big" },
    error: "Low space",
  };
  const { click } = activity(
    old,
    { ...old, id: "same", state: JobState.QUEUED },
    { ...old, id: "repair", operation: "model_provision", error: "Stopped" },
  );
  await click(/Low space/);
  expect(sheet().getByRole("link", { name: "View download" })).toHaveAttribute("href", "/activity?job=same");
  expect(sheet().queryByRole("button", { name: "Try again" })).toBeNull();
  await click(/^Close$/);
  await click(/Stopped/);
  expect(sheet().getByRole("link", { name: "View model" })).toHaveAttribute("href", "/toolkit?tab=models&model=big");
  expect(sheet().queryByRole("button", { name: "Try again" })).toBeNull();
  expect(api.installModel).not.toHaveBeenCalled();
});

it("releases only approved variants and asks before revealing a covered variant", async () => {
  const { click } = activity({
    ...done,
    resultRefs: ["out/a.png", "out/b.png", "out/c.png", "out/d.png"],
    resultMeta: {
      safety_review: "partial_refused",
      safety_refused_refs: "out/b.png",
      safety_allowed_refs: "out/a.png,out/c.png",
      cover_refs: "out/c.png",
      cover: "true",
    },
  });
  await click(/Saved/);
  expect(sheet().queryByRole("img")).toBeNull();
  await click(/Show result · 2/);
  expect(sheet().getByRole("img").getAttribute("src")).toMatch(/a\.png$/);
  await click(/^Next result$/);
  expect(sheet().queryByRole("img")).toBeNull();
  await click(/^Show this photo$/);
  expect(sheet().getByRole("img").getAttribute("src")).toMatch(/c\.png$/);
  expect(sheet().queryByRole("button", { name: "Open in Studio" })).toBeNull();
  expect(sheet().getByRole("button", { name: "Next result" })).toBeDisabled();
});

it("separates spending refusals from withheld output and offers the budget control", async () => {
  const { click } = activity({
    ...work,
    state: JobState.FAILED,
    resultMeta: { failure_kind: "refused", refusal_reason: "spending" },
  });
  await click(/Spending limit/);
  expect(sheet().getByRole("link", { name: "Spending" })).toHaveAttribute("href", "/computer#spending");
  expect(sheet().queryByRole("button", { name: /That is wrong|Try again/ })).toBeNull();
  expect(sheet().queryByRole("link", { name: /Rules|Models/ })).toBeNull();
});

it("validates the operation and job of each report and opens it only on request", async () => {
  const read = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ jobId: "another", ocr: { fullText: "private answer" } }))
    .mockResolvedValueOnce(Response.json({ jobId: "work", probe: { width: 10 } }))
    .mockResolvedValueOnce(Response.json({ jobId: "work", ocr: { fullText: "Receipt" } }));
  vi.stubGlobal("fetch", read);
  const { click } = activity({ ...done, operation: "ocr", resultRef: "out/analysis-work.json" });
  await click(/Saved/);
  expect(read).not.toHaveBeenCalled();
  await click(/^Show report$/);
  expect(await sheet().findByRole("alert")).toHaveTextContent("This report does not match the job.");
  expect(screen.queryByText(/private answer/)).toBeNull();
  await click(/^Try again$/);
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  expect(await sheet().findByRole("alert")).toHaveTextContent("This report does not match the job.");
  await click(/^Try again$/);
  expect(await sheet().findByText(/^Receipt$/)).toBeInTheDocument();
});

it("puts phone controls in job details and tolerates an unreadable future start", async () => {
  api.listJobs.mockResolvedValue({ jobs: [{ ...work, canPause: true, resultMeta: { start_after: "unreadable" } }] });
  const { click, user } = page(<ActivityPage />, "/activity", { libraryId: "", phone: true });
  await screen.findByText(/^Paused$/);
  expect(screen.queryByRole("button", { name: /Cancel job/ })).toBeNull();
  await click(/Paused/);
  expect(sheet().getByRole("button", { name: "Cancel job" })).toBeEnabled();
  await user.click(sheet().getByRole("button", { name: "Carry on" }));
  expect(api.schedule).toHaveBeenCalledWith(work.id, "resume");
});

it("keeps a failed final write visible without retrying an uncertain job", async () => {
  const { click } = activity({
    ...work,
    state: JobState.UNSPECIFIED,
    resultMeta: { outcome_unavailable: "true" },
    operation: "model_install",
    request: { modelId: "test" },
  });
  await click(/Final status unavailable/);
  expect(sheet().getByText(/Check your storage and saved work/)).toBeInTheDocument();
  expect(sheet().queryByRole("button", { name: /Cancel job|Pause|Try again/ })).toBeNull();
});

it("directs an unavailable analysis model to setup without suggesting a rule change", async () => {
  const { click } = activity({
    ...work,
    state: JobState.FAILED,
    operation: "ocr",
    resultMeta: { failure_kind: "refused", refusal_reason: "backend_unavailable" },
  });
  await click(/Setup needed/);
  expect(sheet().getByRole("link", { name: /See the models/ })).toHaveAttribute(
    "href",
    "/toolkit?tab=models&operation=ocr",
  );
  expect(sheet().queryByRole("link", { name: /Rules|Spending/ })).toBeNull();
  expect(sheet().queryByRole("button", { name: /Try again|Right to stop it/ })).toBeNull();
});

it("offers no folder retry for removed sources or category work and verifies library counts", async () => {
  api.listImportRuns.mockResolvedValue({
    runs: [
      {
        id: "old",
        status: "failed",
        retryable_count: 1,
        source_folder_label: "Originals",
        total_count: 5,
        imported_count: 2,
      },
    ],
  });
  api.listImportRepairQueue.mockResolvedValue({
    items: [
      {
        kind: "import",
        run_id: "old",
        source_folder_removed: true,
        relative_path: "print.jpg",
        outcome_code: "upload_failed",
        can_retry: false,
      },
      { kind: "category", asset_id: "aaa", relative_path: "glass.jpg", can_retry: true },
    ],
  });
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValueOnce(Response.json({ paused: true, pending: -3 }))
      .mockResolvedValueOnce(
        Response.json({
          paused: false,
          running: 0,
          pending: 0,
          done: 1,
          failed: 1,
          breakdown: [{ looker: "words", state: "failed", failure: "unavailable", count: 1 }],
        }),
      ),
  );
  const { click } = page(<ActivityPage />);
  expect(await screen.findByRole("alert")).toHaveTextContent(/Refresh/);
  await click(/^Try again$/);
  expect(await screen.findByText(/Some library checks failed/)).toBeInTheDocument();
  expect(screen.getByText(/Words in photos/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Choose folder again/ })).toBeNull();
  await click(/2 to look at/);
  expect(sheet().getByText(/source folder was removed/)).toBeInTheDocument();
  expect(sheet().getByRole("link", { name: /Open photo/ })).toHaveAttribute("href", "/photo/aaa");
  expect(sheet().queryByRole("button", { name: /Choose folder again/ })).toBeNull();
});

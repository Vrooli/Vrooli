import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  client: {
    getJob: vi.fn(),
    watchJob: vi.fn(),
    waitJob: vi.fn(),
    listJobs: vi.fn(),
    cancelJob: vi.fn(),
    rateJob: vi.fn(),
    clearJobRating: vi.fn(),
  },
}));

vi.mock("@connectrpc/connect", async (original) => ({
  ...(await original<typeof import("@connectrpc/connect")>()),
  createClient: vi.fn(() => mocks.client),
}));

describe("api/jobs", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });

  afterEach(() => {
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it("exports the generated Connect client and forwards listJobs", async () => {
    const { jobsClient } = await import("./jobs");

    await jobsClient.listJobs({ limit: 10 });

    expect(mocks.client.listJobs).toHaveBeenCalledWith({ limit: 10 });
  });

  it("forwards cancelJob with the target job id", async () => {
    const { jobsClient } = await import("./jobs");

    await jobsClient.cancelJob({ id: "job-1" });

    expect(mocks.client.cancelJob).toHaveBeenCalledWith({ id: "job-1" });
  });

  it("re-exports the job lifecycle, legacy lane, and scheduling queue enums", async () => {
    const { JobState, JobLane, JobQueue } = await import("./jobs");

    expect(JobState.SUCCEEDED).toBeDefined();
    expect(JobLane.GPU).toBeDefined();
    expect(JobQueue.LOCAL_SERIAL).toBeDefined();
  });

  it("rateJob records the operator as the rater, trims the note and returns the stored rating", async () => {
    mocks.client.rateJob.mockResolvedValue({ rating: { jobId: "job-1", score: 4 } });
    const { rateJob } = await import("./jobs");

    const rating = await rateJob("job-1", 4, "  kept the face  ");

    expect(mocks.client.rateJob).toHaveBeenCalledWith({
      jobId: "job-1",
      score: 4,
      note: "kept the face",
      actor: "operator",
    });
    expect(rating?.score).toBe(4);
  });

  it("clearJobRating removes the rating of the given job", async () => {
    mocks.client.clearJobRating.mockResolvedValue({});
    const { clearJobRating } = await import("./jobs");

    await clearJobRating("job-1");

    expect(mocks.client.clearJobRating).toHaveBeenCalledWith({ jobId: "job-1" });
  });
});

describe("followJob", () => {
  const id = "proof";
  const progress = vi.fn();
  const stream = (...events: unknown[]) =>
    mocks.client.watchJob.mockImplementationOnce(async function* () {
      for (const event of events) yield await Promise.resolve(event);
    });
  afterEach(() => vi.clearAllMocks());

  it("finishes from a terminal snapshot, preserving the failure rather than retrying the work", async () => {
    const { followJob, JobState } = await import("./jobs");
    const job = { id, state: JobState.FAILED, resultMeta: { failure_kind: "interrupted" } };
    stream(
      { jobId: id, state: JobState.QUEUED },
      { jobId: id, state: JobState.ADMITTING },
      { jobId: id, state: job.state },
    );
    mocks.client.getJob.mockResolvedValueOnce({ job });
    const signal = new AbortController().signal;
    expect(await followJob(id, signal, progress)).toEqual(job);
    expect(progress).toHaveBeenCalledTimes(3);
    expect(mocks.client.getJob).toHaveBeenCalledWith({ id }, { signal });
    expect(mocks.client.waitJob).not.toHaveBeenCalled();
    expect(mocks.client.cancelJob).not.toHaveBeenCalled();
  });

  it.each(["EOF", "disconnect"])("falls back to a single blocking wait after %s", async (kind) => {
    const { followJob, JobState } = await import("./jobs");
    const { ConnectError, Code } = await import("@connectrpc/connect");
    if (kind === "EOF") stream({ jobId: id, state: JobState.RUNNING });
    else
      mocks.client.watchJob.mockImplementationOnce(() => {
        throw new ConnectError("lost", Code.Unavailable);
      });
    const job = { id, state: JobState.SUCCEEDED, resultRef: "out/render.png" };
    mocks.client.waitJob.mockResolvedValueOnce({ job });
    const signal = new AbortController().signal;
    expect(await followJob(id, signal, progress)).toEqual(job);
    expect(mocks.client.waitJob).toHaveBeenCalledWith({ id }, { signal });
    expect(mocks.client.getJob).not.toHaveBeenCalled();
  });

  it("never recovers a refused, missing or abandoned watch", async () => {
    const { followJob } = await import("./jobs");
    const { ConnectError, Code } = await import("@connectrpc/connect");
    const controller = new AbortController();
    for (const code of [Code.PermissionDenied, Code.NotFound, Code.Unauthenticated]) {
      mocks.client.watchJob.mockImplementationOnce(() => {
        throw new ConnectError("refused", code);
      });
      await expect(followJob(id, controller.signal, progress)).rejects.toMatchObject({ code });
    }
    controller.abort();
    await expect(followJob(id, controller.signal, progress)).rejects.toMatchObject({ name: "AbortError" });
    expect(mocks.client.watchJob).toHaveBeenCalledTimes(3);
    expect(mocks.client.waitJob).not.toHaveBeenCalled();
    expect(mocks.client.cancelJob).not.toHaveBeenCalled();
  });

  it("rejects stale, mismatched and incomplete results", async () => {
    const { followJob, JobState } = await import("./jobs");
    for (const job of [undefined, { id, state: JobState.RUNNING }, { id: "other", state: JobState.SUCCEEDED }]) {
      stream();
      mocks.client.waitJob.mockResolvedValueOnce({ job });
      await expect(followJob(id, new AbortController().signal)).rejects.toThrow("Check Activity");
    }
  });

  it("rejects an update for a different job without passing it to the current view", async () => {
    const { followJob, JobState } = await import("./jobs");
    stream({ jobId: "other", state: JobState.RUNNING });
    await expect(followJob(id, new AbortController().signal, progress)).rejects.toThrow("did not match");
    expect(progress).not.toHaveBeenCalled();
    expect(mocks.client.waitJob).not.toHaveBeenCalled();
  });

  it("stops listening after a view closes and leaves the job running", async () => {
    const { followJob, JobState } = await import("./jobs");
    const controller = new AbortController();
    stream({ jobId: id, state: JobState.RUNNING }, { jobId: id, state: JobState.SUCCEEDED });
    await expect(followJob(id, controller.signal, () => controller.abort())).rejects.toMatchObject({
      name: "AbortError",
    });
    expect(mocks.client.waitJob).not.toHaveBeenCalled();
    expect(mocks.client.getJob).not.toHaveBeenCalled();
    expect(mocks.client.cancelJob).not.toHaveBeenCalled();
  });
});

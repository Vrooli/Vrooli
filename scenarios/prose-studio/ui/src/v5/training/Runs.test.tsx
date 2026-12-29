import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import {
  base,
  button,
  corpus,
  enter,
  open,
  press,
  run,
  sample,
  samples,
  t,
} from "../../test-utils/training";
import en from "../../i18n/locales/en.json";

const cc = en.studioCollector;
const ready = {
  bases: [
    { id: "first", model: "Small" },
    { id: "second", model: "Large" },
  ],
  ready: true,
  issues: [],
  ramGiB: 32,
  vramGiB: 16,
  diskGiB: 100,
};
const recipe = {
  id: "lora",
  name: "LoRA",
  available: true,
  minimum: { min_ram_gb: 16, min_disk_gb: 25, min_vram_gb: 8 },
};

it("reviews the sample split before building and invalidates consent after method changes", async () => {
  const check = vi.fn(() => ready);
  open("/private-id/train", {
    readiness: check,
    recipes: {
      items: [
        recipe,
        { ...recipe, id: "adapter", name: "Adapter" },
        { id: "full", name: "Full", available: false, reason: "No capacity" },
      ],
    },
    [base + "/build"]: { manifest: "frozen" },
    [samples]: (q: URLSearchParams) => ({
      items: [
        {
          ...sample,
          title: q.get("offset") === "0" ? "First page" : "Last page",
        },
      ],
      total: 41,
    }),
  });
  const consent = await screen.findByRole("checkbox");
  await waitFor(() => expect(consent).toBeEnabled());
  expect(screen.getByRole("option", { name: /Full/ })).toBeDisabled();
  expect(screen.getByLabelText(/GPU memory/)).toHaveAttribute("max", "16");
  await press(t.checkAgain);
  await waitFor(() => expect(check.mock.calls.length).toBeGreaterThan(1));
  fireEvent.click(await screen.findByText(t.inspectSamples));
  await press(t.next);
  await screen.findByText(/Last page/);
  await press(t.previous);
  await screen.findByText(/First page/);
  fireEvent.click(consent);
  enter(/Base model/, "second");
  await waitFor(() => expect(consent).not.toBeChecked());
  fireEvent.click(consent);
  enter(/Training method/, "adapter");
  await waitFor(() => expect(consent).not.toBeChecked());
  fireEvent.click(consent);
  await press(t.build);
  await screen.findByText(t.writingSamples);
  expect(run).toHaveBeenCalledWith(
    base + "/build",
    {},
    expect.objectContaining({ "If-Match": "4" }),
  );
  expect(run.mock.calls.some(([key]) => key.startsWith("jobs/"))).toBe(false);
});

it("prepares the chosen recipe against the existing manifest without starting it", async () => {
  open("/private-id/train?base=second&recipe=lora", {
    readiness: ready,
    recipes: { items: [recipe] },
    [base]: { ...corpus, manifest: "dataset-4" },
    "jobs/prepare": { jobId: "alpha" },
  });
  const consent = await screen.findByRole("checkbox");
  await waitFor(() => expect(consent).toBeEnabled());
  fireEvent.click(consent);
  await press(t.previewRun);
  expect(await button(/Start training/)).toBeDisabled();
  expect(run).toHaveBeenCalledWith(
    "jobs/prepare",
    { file: "dataset-4", base: "second", recipe: "lora" },
    expect.anything(),
  );
  expect(
    run.mock.calls
      .filter(([key]) => key === "jobs/run")
      .every(([, data]) => data.dryRun === true),
  ).toBe(true);
});

it("explains blocked capacity and missing sample permissions before the build", async () => {
  open("/private-id/train", {
    readiness: { ready: false, bases: [], issues: ["Worker offline"] },
    recipes: { items: [] },
    [base + "/check"]: { ready: false, issues: ["Recheck author"] },
  });
  await screen.findByText(/Worker offline/);
  await screen.findByText(/Recheck author/);
  expect(screen.getByRole("checkbox")).toBeDisabled();
  expect(await button(t.build)).toBeDisabled();
});

it("ignores unrelated streams, resynchronizes after gaps and closes the stream when changing runs", async () => {
  const stream = new EventTarget() as EventTarget & {
    onmessage: (msg: MessageEvent) => void;
    close: () => void;
  };
  stream.close = vi.fn();
  vi.stubGlobal(
    "EventSource",
    vi.fn(() => stream),
  );
  const state = vi.fn(() => ({
    state: "training",
    progress: 7,
    queueId: "queue-3",
    submittedAt: "2026-04-01",
    updated_at: "2026-04-02",
  }));
  open("/private-id/history", {
    [base]: { ...corpus, jobs: ["alpha", "beta"] },
    "jobs/alpha": state,
    "jobs/beta": { state: "planned" },
  });
  const bar = await screen.findByLabelText(t.trainingProgress);
  function message(data: unknown) {
    act(() =>
      stream.onmessage(
        new MessageEvent("message", {
          data: typeof data === "string" ? data : JSON.stringify(data),
        }),
      ),
    );
  }
  message({ job_id: "beta", progress: { percent: 99 } });
  expect(bar).toHaveAttribute("value", "7");
  const step = {
    job_id: "alpha",
    type: "progress",
    progress: { percent: 51, step_id: "validation" },
  };
  message(step);
  message(step);
  expect(bar).toHaveAttribute("value", "51");
  expect(screen.getAllByText(/validation/)).toHaveLength(1);
  message("broken event");
  expect(
    screen.getByText(t.liveStreamDisconnectedCheckingTheJobDirectly),
  ).toBeVisible();
  act(() => {
    stream.dispatchEvent(new Event("heartbeat"));
  });
  expect(
    screen.queryByText(t.liveStreamDisconnectedCheckingTheJobDirectly),
  ).toBeNull();
  act(() => {
    stream.dispatchEvent(new Event("resnapshot"));
  });
  expect(screen.queryByText(/validation/)).toBeNull();
  expect(bar).toHaveAttribute("value", "7");
  message({ job_id: "alpha", type: "state", state: "running" });
  await press(t.refresh);
  await waitFor(() => expect(state.mock.calls.length).toBeGreaterThan(1));
  await press(/beta/);
  expect(await screen.findByText(t.reviewPlan)).toHaveAttribute(
    "href",
    "/training/private-id/train?job=beta",
  );
  expect(stream.close).toHaveBeenCalledOnce();
});

it("requires a cancellation reason and sends it to the selected job", async () => {
  open("/private-id/history");
  await press(t.cancelRun);
  enter(t.whyStopTheRun, "   ");
  expect(await button(t.confirmStop)).toBeDisabled();
  enter(t.whyStopTheRun, "Wrong base");
  await press(t.confirmStop);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/cancel",
      { reason: "Wrong base" },
      expect.anything(),
    ),
  );
});

it("blocks foreign run IDs and explains revoked history after returning", async () => {
  open("/private-id/history?job=other", {
    "jobs/alpha": {
      state: "planned",
      revoked: true,
      reason: "Author requested removal",
    },
  });
  fireEvent.click(await screen.findByText(t.allRuns));
  await screen.findByText(t.permissionWasWithdrawnThisRunCannotBeUsed);
  expect(screen.queryByText(t.reviewPlan)).toBeNull();
  expect(fetch).not.toHaveBeenCalledWith(
    expect.stringContaining("jobs/other"),
    expect.anything(),
  );
});
it("shows the interrupted recovery cause and queues one reviewed resume", async () => {
  const recovery = {
    job_id: "alpha",
    state: "interrupted",
    attempt: 1,
    max_attempts: 2,
    cause: "interrupted",
    remedy: "Review the verified checkpoint before resuming.",
    eligible: true,
    plan_sha256: "b".repeat(64),
    checkpoint: "checkpoint-3",
    checks: {
      state: true,
      checkpoint: true,
      review: true,
      reviewUnexpired: true,
      planDigest: true,
      snapshot: true,
      rights: true,
      hardware: true,
      retryBound: true,
    },
  };
  open("/private-id/history", {
    "jobs/alpha": { state: "interrupted" },
    "jobs/alpha/resume": recovery,
  });
  await screen.findByText(recovery.remedy);
  fireEvent.click(screen.getByLabelText(/Allow idle servers/));
  fireEvent.click(await screen.findByLabelText(t.resumeConfirmation));
  await press(t.resumeRun);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/resume",
      {
        confirmation:
          "I reviewed the checkpoint and timing and authorize resuming this job",
        planSha256: "b".repeat(64),
        runEstimate: "15m",
        allowReclaim: true,
        startNow: true,
      },
      expect.anything(),
    ),
  );
});

it("explains how to reach comparison when the set has no jobs", async () => {
  open("/private-id/history", { [base]: { ...corpus, jobs: [] } });
  await screen.findByText(t.noRunsYetCollectSamplesAndReviewWhatTheVoiceWillL);
  fireEvent.click(screen.getByText(t.validate));
  await screen.findByText(t.buildAVoiceThenSeeHowItHandlesAPieceItNeverTraine);
});

const reading = {
  id: "one",
  original: "We left.",
  goal: "Keep the date.",
  a: "In March.",
  b: "In June.",
};
it("keeps ballot notes scoped to one held-out sample", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [reading, { ...reading, id: "two", goal: "Keep the name." }],
      reason: "Two votes needed",
    },
  });
  await screen.findByText(reading.goal);
  enter(t.whatShouldCarryOver, "March");
  fireEvent.click(screen.getByRole("checkbox"));
  await press(/^2$/);
  expect(screen.getByLabelText(t.whatShouldCarryOver)).toHaveValue("");
  expect(await button(t.preferA)).toBeDisabled();
  enter(t.whatShouldCarryOver, "Keep names");
  fireEvent.click(screen.getByRole("checkbox"));
  await press(t.preferA);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/votes",
      { caseId: "two", vote: "a", facts: true, notes: "Keep names" },
      expect.anything(),
    ),
  );
});

it.each(["rollback", "detach", "conflict", "mismatch"])(
  "handles existing voice state %s without reattaching",
  async (mode) => {
    const route = "drafts/chapter/voice";
    open("/private-id/compare", {
      "jobs/alpha/comparison": {
        cases: [{ ...reading, vote: "a" }],
        eligible: true,
      },
      "jobs/alpha/receipt": {
        voice: {
          jobId: "alpha",
          role: "prose.private.alpha",
          model: "voice",
          receipt: "r1",
          verifiedAt: "2026-01-01",
        },
      },
      "/api/v1/studio/projects": {
        projects: [
          { title: "Diary", pieces: [{ id: "chapter", title: "First" }] },
        ],
      },
      [route]: () =>
        mode === "conflict"
          ? Response.json({ error: "Revoked" }, { status: 409 })
          : {
              pieceId: mode === "mismatch" ? "foreign" : "chapter",
              jobId: "alpha",
              previousJobId: "beta",
              model: "Writer",
            },
    });
    await screen.findByRole("option", { name: /First/ });
    enter(/Choose from/, "chapter");
    if (mode === "mismatch") {
      await screen.findByText(cc.theVoiceBelongsToAnotherDraft);
      expect(run).not.toHaveBeenCalled();
      return;
    }
    await press(mode === "rollback" ? cc.restorePreviousVoice : cc.detachVoice);
    await waitFor(() =>
      expect(fetch).toHaveBeenCalledWith(
        expect.stringContaining(
          route + (mode === "rollback" ? "/rollback" : ""),
        ),
        expect.objectContaining({
          method: mode === "rollback" ? "POST" : "DELETE",
        }),
      ),
    );
  },
);

it.each(["quiet", "now"])(
  "shows the selected %s policy and actual reason for waiting",
  async (queueStart) => {
    const reason = "A local GPU job is still running.";
    open("/private-id/history", {
      [base]: { ...corpus, jobs: ["alpha"] },
      "jobs/alpha": {
        state: "queued",
        queueStart,
        reason,
        queueId: "model-forge:alpha",
      },
    });
    expect(await screen.findByText(reason)).toBeVisible();
    expect(
      screen.getByText(queueStart === "quiet" ? t.quietHours : t.nextOpening),
    ).toBeVisible();
  },
);

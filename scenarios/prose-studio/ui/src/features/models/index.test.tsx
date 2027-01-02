import { renderWithProviders } from "../../test-utils";
import { beforeEach as beforeWorkspaceTest } from "vitest";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
beforeWorkspaceTest(async () => {
  await setLocale("en");
});
import {
  cleanup,
  act,
  fireEvent,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Models } from "./index";

const roles = {
  roles: [
    {
      id: "write.default",
      label: "Default writing",
      description: "Default role",
      local: [
        {
          provider: "on-device",
          resourceRole: "local.text",
          model: "personal-v2",
          status: "available",
        },
      ],
    },
    { id: "write.human", label: "Human voice", description: "Voice role" },
    {
      id: "write.diverse",
      label: "Style exploration",
      description: "Diverse role",
    },
  ],
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Models", () => {
  it("loads governed gateway roles without duplicating parent locality controls", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue({ ok: true, json: () => Promise.resolve(roles) });
    vi.stubGlobal("fetch", fetchMock);
    const onChange = vi.fn();
    renderWithProviders(<Models model="write.default" onChange={onChange} />);
    expect(screen.getByRole("link", { name: en.studioSettings.downloads })).toHaveAttribute("href", "/settings/downloads");
    expect(screen.getByRole("link", { name: en.studioNav.training })).toHaveAttribute("href", "/training");
    expect(
      await screen.findByRole("option", { name: /Human voice/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("checkbox", { name: /Allow research/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("checkbox", { name: /Local only/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByText(/^personal-v2$/)).toBeVisible();
    fireEvent.change(screen.getByLabelText(en.workspace.gatewayRole), {
      target: { value: "write.diverse" },
    });
    expect(onChange).toHaveBeenCalledWith("write.diverse");
  });

  it("sends corpus verification to the v1 model API", async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        Response.json(
          init?.method === "POST" ? { status: "pass", id: "voice" } : roles,
        ),
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Models model="write.human" onChange={vi.fn()} />);
    const path = await screen.findByLabelText(en.workspace.datasetManifestPath);
    fireEvent.change(path, { target: { value: "/data/voice/dataset.json" } });
    fireEvent.click(
      screen.getByRole("button", { name: "Verify rights & files" }),
    );
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/models/datasets/verify"),
        expect.objectContaining({ method: "POST" }),
      ),
    );
    expect(await screen.findByRole("status")).toHaveTextContent(
      "Corpus verified",
    );
  });

  it("creates a corpus only after rights review and records the returned manifest", async () => {
    const fetchMock = vi.fn((url: string, _init?: RequestInit) => {
      if (url.includes("/roles")) return Promise.resolve(Response.json(roles));
      if (url.includes("/report"))
        return Promise.resolve(Response.json({ ready: true }));
      return Promise.resolve(
        Response.json({ file: "/forge/voice/manifest.json" }),
      );
    });
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Models model="write.human" onChange={vi.fn()} />);
    fireEvent.click(screen.getByText(en.workspace.buildACorpusFromMyWriting));
    fireEvent.change(screen.getByLabelText(en.workspace.collectionId), {
      target: { value: "voice-v1" },
    });
    const files = [
      Object.assign(new File(["first sample"], "first.md"), {
        text: () => Promise.resolve("first sample"),
      }),
      Object.assign(new File(["second sample"], "second.txt"), {
        text: () => Promise.resolve("second sample"),
      }),
    ];
    fireEvent.change(screen.getByLabelText(en.workspace.writingSamples), {
      target: { files },
    });
    const build = screen.getByRole("button", {
      name: en.workspace.buildAndVerifyCorpus,
    });
    expect(build).toBeDisabled();
    fireEvent.click(
      screen.getByLabelText(en.workspace.iHaveTheRightsToUseThese),
    );
    expect(build).toBeEnabled();
    fireEvent.click(build);
    await screen.findByRole("status");
    const call = fetchMock.mock.calls.find(([url]) =>
      url.includes("/datasets/build"),
    );
    expect(call).toBeDefined();
    expect(call?.[1]?.body).toEqual(
      JSON.stringify({
        id: "voice-v1",
        reviewed: true,
        samples: ["first sample", "second sample"],
      }),
    );
    expect(
      await screen.findByLabelText(en.workspace.datasetManifestPath),
    ).toHaveValue("/forge/voice/manifest.json");
  });

  it("rejects oversized corpus input before uploading files", async () => {
    const fetchMock = vi.fn((_url: string, _init?: RequestInit) =>
      Promise.resolve(Response.json(roles)),
    );
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Models model="write.human" onChange={vi.fn()} />);
    fireEvent.click(screen.getByText(en.workspace.buildACorpusFromMyWriting));
    fireEvent.change(screen.getByLabelText(en.workspace.collectionId), {
      target: { value: "voice-v1" },
    });
    fireEvent.change(screen.getByLabelText(en.workspace.writingSamples), {
      target: {
        files: [
          new File([new Uint8Array(950001)], "large.md"),
          new File(["ok"], "second.md"),
        ],
      },
    });
    fireEvent.click(
      screen.getByLabelText(en.workspace.iHaveTheRightsToUseThese),
    );
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.buildAndVerifyCorpus }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Select under 950 KB",
    );
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining("/datasets/build"),
      expect.anything(),
    );
  });

  it("inspects a corpus manifest and submits reviewed ingest options", async () => {
    const fetchMock = vi.fn((url: string) => {
      if (url.includes("/roles")) return Promise.resolve(Response.json(roles));
      if (url.includes("/report"))
        return Promise.resolve(Response.json({ inspected: true }));
      return Promise.resolve(Response.json({ status: "ok" }));
    });
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
    fireEvent.change(
      await screen.findByLabelText(en.workspace.datasetManifestPath),
      { target: { value: "/forge/voice/manifest.json" } },
    );
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.inspectCorpus }),
    );
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/models/datasets/inspect"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ file: "/forge/voice/manifest.json" }),
        }),
      ),
    );

    fireEvent.change(screen.getByLabelText(en.workspace.ingestSpecPath), {
      target: { value: "/forge/voice/ingest.json" },
    });
    fireEvent.click(
      screen.getByLabelText(en.workspace.buildImmutableDatasetAfterIngestion),
    );
    const ingest = screen
      .getAllByRole("button")
      .find((button) => button.textContent.trim() === "Ingest corpus");
    expect(ingest).toBeDefined();
    expect(ingest).toBeDisabled();
    fireEvent.click(
      screen.getByLabelText(en.workspace.iReviewedSourceRightsForModelTraining),
    );
    fireEvent.change(screen.getByLabelText(en.workspace.scrubMode), {
      target: { value: "redact" },
    });
    expect(ingest).toBeEnabled();
    fireEvent.click(ingest!);
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/models/datasets/ingest"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            spec: "/forge/voice/ingest.json",
            build: true,
            licenseReviewed: true,
            scrub: "redact",
          }),
        }),
      ),
    );
    expect(await screen.findByRole("status")).toHaveTextContent(
      "Corpus ingested and dataset build requested.",
    );
  });

  it("reports catalog and report loading failures", async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.includes("/roles")
          ? Response.json({ error: "catalog unavailable" }, { status: 503 })
          : Response.json({}),
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    const { rerender } = renderWithProviders(
      <Models model="write.default" onChange={vi.fn()} />,
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "catalog unavailable",
    );
    expect(
      screen.getByLabelText(en.workspace.modelForgeReport),
    ).toHaveTextContent("Report unavailable");

    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(
        url.includes("/report")
          ? Response.json({ error: "report unavailable" }, { status: 502 })
          : Response.json(roles),
      ),
    );
    rerender(<Models model="write.human" onChange={vi.fn()} />);
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.refreshStatus }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "report unavailable",
    );
  });

  function samplePlan(job: string) {
    return {
      job_id: job,
      plan_sha256: "a".repeat(64),
      invocations: [
        {
          engine: "peft-sft",
          args: [
            "--base",
            "/models/qwen-local",
            "--dataset-id",
            "garden",
            "--dataset-split",
            "train",
            "--recipe",
            "lora_sft",
            "--epochs",
            "2",
            "--rank",
            "16",
          ],
        },
      ],
    };
  }
  it("streams Forge job events and closes tracking when the job changes", async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        Response.json(
          init?.method === "POST" ? samplePlan("voice-job-1") : roles,
        ),
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    const streams: Array<{
      url: string;
      onmessage: ((event: MessageEvent<string>) => void) | null;
      onerror: (() => void) | null;
      close: ReturnType<typeof vi.fn>;
    }> = [];
    vi.stubGlobal(
      "EventSource",
      class {
        onmessage: ((event: MessageEvent<string>) => void) | null = null;
        onerror: (() => void) | null = null;
        close = vi.fn();
        constructor(public url: string) {
          streams.push(this);
        }
      },
    );
    renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
    const job = await screen.findByLabelText(en.workspace.qualifiedForgeJobId);
    fireEvent.change(job, { target: { value: "voice-job-1" } });
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.previewPlan }),
    );
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/models/jobs/run"),
        expect.objectContaining({
          body: expect.stringContaining('"dryRun":true'),
        }),
      ),
    );
    await screen.findByText(en.workspace.planSplit);
    fireEvent.change(screen.getByLabelText(en.studioTraining.estimatedDurationInMinutes), {target: {value:"33"}});
    fireEvent.click(screen.getByLabelText(en.studioTraining.allowIdleServersToStepDownSoTheJobCanUseThisMachi));
    fireEvent.click(
      screen.getByLabelText(en.workspace.iReviewedTheQualifiedPlanAndAuthorize),
    );
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.submitTrainingJob }),
    );
    await waitFor(() => expect(streams).toHaveLength(1));
    expect(streams[0]?.url).toContain("/api/v1/models/jobs/voice-job-1/events");
    act(() =>
      streams[0]?.onmessage?.({ data: "queued" } as MessageEvent<string>),
    );
    expect(await screen.findByText(/queued/)).toBeInTheDocument();
    fireEvent.change(job, { target: { value: "voice-job-2" } });
    await waitFor(() => expect(streams[0]?.close).toHaveBeenCalled());
    streams[0]?.onerror?.();
  });

  it("clears approval when a second preview returns the wrong job", async () => {
    const plan = samplePlan("current");
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(Response.json(init?.method === "POST" ? plan : roles)),
      ),
    );
    renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
    fireEvent.change(
      await screen.findByLabelText(en.workspace.qualifiedForgeJobId),
      { target: { value: "current" } },
    );
    const preview = screen.getByRole("button", {
      name: en.workspace.previewPlan,
    });
    const review = screen.getByLabelText(
      en.workspace.iReviewedTheQualifiedPlanAndAuthorize,
    );
    expect(review).toBeDisabled();
    fireEvent.click(preview);
    await waitFor(() => expect(review).toBeEnabled());
    fireEvent.click(review);
    expect(review).toBeChecked();
    plan.job_id = "other";
    fireEvent.click(preview);
    expect(
      await screen.findByText(en.workspace.invalidPlan),
    ).toBeInTheDocument();
    expect(review).not.toBeChecked();
    expect(review).toBeDisabled();
    expect(
      screen.getByRole("button", { name: en.workspace.submitTrainingJob }),
    ).toBeDisabled();
  });
  it("previews a plan and requires explicit review before training submission", async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        Response.json(
          init?.method === "POST" ? samplePlan("job-voice-1") : roles,
        ),
      ),
    );
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal(
      "EventSource",
      class {
        onmessage: ((event: MessageEvent) => void) | null = null;
        onerror: (() => void) | null = null;
        close() {}
      },
    );
    renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
    fireEvent.change(
      await screen.findByLabelText(en.workspace.qualifiedForgeJobId),
      {
        target: { value: "job-voice-1" },
      },
    );
    const submit = screen.getByRole("button", { name: "Submit training job" });
    expect(submit).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Preview plan" }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/models/jobs/run"),
        expect.objectContaining({
          body: expect.stringContaining('"dryRun":true'),
        }),
      ),
    );
    expect(
      (await screen.findByText(en.workspace.planRecipe)).parentElement
        ?.parentElement,
    ).toHaveTextContent("qwen-local");
    fireEvent.change(screen.getByLabelText(en.studioTraining.estimatedDurationInMinutes), {target: {value:"33"}});
    fireEvent.click(screen.getByLabelText(en.studioTraining.allowIdleServersToStepDownSoTheJobCanUseThisMachi));
    fireEvent.click(
      screen.getByRole("checkbox", { name: /I reviewed the qualified plan/ }),
    );
    fireEvent.click(submit);
    await waitFor(() =>
      expect(fetchMock).toHaveBeenLastCalledWith(
        expect.stringContaining("/api/v1/models/jobs/run"),
        expect.objectContaining({
          body: expect.stringContaining(
            "I reviewed the plan and authorize training",
          ),
        }),
      ),
    );
    expect(fetchMock.mock.calls.at(-1)?.[1]?.body).toContain(
      '"planSha256":"' + "a".repeat(64) + '"',
    );
  });
});

it("prepares a job from a verified corpus and invalidates it when the base changes", async () => {
  const file = "/forge/datasets/prose-garden-123/dataset/dataset.json";
  const fetchMock = vi.fn((url: string, _init?: RequestInit) =>
    Promise.resolve(
      Response.json(
        url.endsWith("/roles")
          ? {
              ...roles,
              datasets: [file],
              bases: [
                { id: "local", model: "Local text" },
                { id: "second", model: "Other text" },
              ],
            }
          : url.endsWith("/prepare")
            ? { jobId: "voice-42" }
            : {},
      ),
    ),
  );
  vi.stubGlobal("fetch", fetchMock);
  renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
  await screen.findByRole("option", { name: "Local text" });
  const prepare = screen.getByRole("button", { name: en.workspace.prepareJob });
  expect(prepare).toBeDisabled();
  fireEvent.change(screen.getByLabelText(en.workspace.trainingCorpus), {
    target: { value: file },
  });
  const prepareSelected = screen.getByRole("button", {
    name: en.workspace.prepareJob,
  });
  expect(prepareSelected).toBeEnabled();
  fireEvent.click(prepareSelected);
  await screen.findByDisplayValue(/^voice-42$/);
  expect(fetchMock).toHaveBeenCalledWith(
    expect.stringContaining("/jobs/prepare"),
    expect.objectContaining({ body: JSON.stringify({ file, base: "local" }) }),
  );
  expect(fetchMock.mock.calls.some(([url]) => url.endsWith("/jobs/run"))).toBe(
    false,
  );
  fireEvent.change(screen.getByLabelText(en.workspace.trainingBase), {
    target: { value: "second" },
  });
  expect(screen.queryByDisplayValue(/^voice-42$/)).toBeNull();
  expect(screen.queryByText(/voice-42/)).toBeNull();
  expect(
    screen.getByRole("button", { name: en.workspace.submitTrainingJob }),
  ).toBeDisabled();
});

it("reviews a specific saved version and a document body, resetting rights after edits", async () => {
  const w = en.workspace;
  const builds: string[] = [];
  const selectedDraft = "Selected draft",
    documentText = "Second sample";
  const seen: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init?: RequestInit) => {
      seen.push(url);
      if (url.includes("/runs?view=summary"))
        return Promise.resolve(
          Response.json([
            {
              id: "draft-id",
              summary: true,
              request: { count: 2, message: "Private prompt" },
              createdAt: "2026-01-01",
              status: "done",
            },
          ]),
        );
      if (url.includes("/runs/draft-id?view=sample&version=2"))
        return Promise.resolve(
          Response.json({ text: selectedDraft, generated: true }),
        );
      if (url.includes("/formats/import?view=reader"))
        return Promise.resolve(
          Response.json({ text: documentText, header: "Private contact" }),
        );
      if (url.includes("/datasets/build") && typeof init?.body === "string")
        builds.push(init.body);
      return Promise.resolve(
        Response.json({ ...roles, file: "/forge/selected/dataset.json" }),
      );
    }),
  );
  renderWithProviders(<Models model="write.default" onChange={vi.fn()} />);
  fireEvent.click(screen.getByText(w.buildACorpusFromMyWriting));
  expect(seen.some((path) => path.includes("/runs"))).toBe(false);
  fireEvent.change(screen.getByLabelText(w.collectionId), {
    target: { value: "selected" },
  });
  fireEvent.click(screen.getByRole("button", { name: w.loadWritingSamples }));
  fireEvent.change(await screen.findByLabelText(w.chooseSample), {
    target: { value: "1" },
  });
  fireEvent.click(screen.getByRole("button", { name: w.addSelectedSample }));
  const text = await screen.findByDisplayValue(selectedDraft);
  expect(screen.getByText(w.generatedSample)).toBeVisible();
  expect(seen.filter((path) => path.includes("/runs/"))).toHaveLength(1);
  const rights = screen.getByLabelText(w.iHaveTheRightsToUseThese);
  fireEvent.click(rights);
  fireEvent.change(screen.getByLabelText(w.sampleDocument), {
    target: { files: [new File(["fixture"], "letter.docx")] },
  });
  await screen.findByDisplayValue(documentText);
  expect(rights).not.toBeChecked();
  fireEvent.click(rights);
  fireEvent.change(text, { target: { value: "In my own words" } });
  expect(rights).not.toBeChecked();
  const build = screen.getByRole("button", { name: w.buildAndVerifyCorpus });
  expect(build).toBeDisabled();
  expect(builds).toHaveLength(0);
  fireEvent.click(rights);
  fireEvent.click(build);
  await waitFor(() =>
    expect(builds).toEqual([
      JSON.stringify({
        id: "selected",
        reviewed: true,
        samples: ["In my own words", "Second sample"],
      }),
    ]),
  );
});

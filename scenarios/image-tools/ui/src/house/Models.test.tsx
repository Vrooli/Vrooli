import { Link, useLocation } from "react-router-dom";
import { screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { JobState } from "../api/jobs";
import { VerdictGrade } from "../api/models";
import { readStoredSettings } from "../features/settings/useSettings";
import { ToolkitPage } from "./ToolkitPage";

const api = vi.hoisted(() => ({
  getEvidence: vi.fn(),
  listModels: vi.fn(),
  listOperationModels: vi.fn(),
  provisionModels: vi.fn(),
  offloadModels: vi.fn(),
  getJob: vi.fn(),
  cancelJob: vi.fn(),
  listDefaults: vi.fn(),
  getModelStorage: vi.fn(),
  setModelKeep: vi.fn(),
  installModel: vi.fn(),
  removeModel: vi.fn(),
  setModelEnabled: vi.fn(),
  setDefaultModel: vi.fn(),
  listBlocklist: vi.fn(),
  doctorBackends: vi.fn(),
  ensureBackend: vi.fn(),
  listJobs: vi.fn(),
}));
vi.mock("../api/evidence", () => ({ getEvidence: api.getEvidence }));
vi.mock("../api/models", async (original) => ({
  ...(await original<typeof import("../api/models")>()),
  modelsClient: api,
  listOperationModels: api.listOperationModels,
  getHostSummary: () => Promise.resolve({ host: { hasGpu: true, vramKnown: true, vramTotalGb: 4, ramGb: 16 } }),
}));
vi.mock("../api/jobs", async (original) => ({
  ...(await original<typeof import("../api/jobs")>()),
  jobsClient: api,
}));

const base = { verdicts: [], operations: ["object_removal"], backend: "onnx", sizeMbApprox: 400, enabled: true };
const available = {
  ...base,
  verdict: { evidence: [], grade: VerdictGrade.RECOMMENDED, reason: "In-house test passed" },
};
const installed = { ...base, install: { installed: true, sizeBytes: 50000000n } };
const models = [
  {
    ...installed,
    id: "clay",
    name: "Clay",
    geometry: { nativeWidth: 720, nativeHeight: 480 },
    operations: ["object_removal", "resize"],
    hardware: { cpuCapable: true, minRamGb: 2, speedNote: "Fast on CPU" },
    capabilityLabels: { license: "CC0", commercialUseNotes: "No constraints" },
  },
  { ...installed, id: "tile", name: "Tile", install: { installed: true, sizeBytes: 200000000n } },
  { ...available, id: "blue", name: "Blue" },
  { ...available, id: "amber", name: "Amber", sizeMbApprox: 50 },
  { ...available, id: "giant", name: "Giant", hardware: { gpuRequired: true, minVramGb: 9, minRamGb: 4 } },
  { ...available, id: "heavy", name: "Heavy", hardware: { minRamGb: 24 } },
  { ...base, id: "remote", name: "Cloud", backend: "openrouter" },
  { ...base, id: "managed", name: "Vision", backend: "gateway-vision" },
  { ...base, id: "off", name: "Off model", enabled: false },
  {
    ...base,
    id: "tiny",
    name: "Mini",
    backend: "builtin",
    sizeMbApprox: 0,
    operations: ["probe", "other_operation", "crop", "resize"],
  },
];
const route = "/toolkit?tab=models";
const dialog = () => within(screen.getByRole("dialog"));
beforeEach(() => {
  api.listModels.mockResolvedValue({ models });
  api.listOperationModels.mockImplementation((op: string) =>
    Promise.resolve({
      candidates: models
        .filter((m) => m.operations.includes(op))
        .map((m) => ({
          model: m,
          readyState:
            m.id === "giant" || m.id === "heavy"
              ? "insufficient"
              : !m.enabled
                ? "disabled"
                : "install" in m || !m.sizeMbApprox || m.backend === "gateway-vision"
                  ? "ready"
                  : "needs_model_install",
        })),
    }),
  );
  api.listDefaults.mockResolvedValue({ defaults: [{ operation: "resize", modelId: "clay", source: "user" }] });
  api.listJobs.mockResolvedValue({
    jobs: [{ id: "blue-1", state: JobState.RUNNING, operation: "model_install", request: { modelId: "blue" } }],
  });
  api.getModelStorage.mockResolvedValue({
    report: {
      installedBytes: 250000000n,
      freeBytes: 500000000n,
      headroomBytes: 200000000n,
      candidates: [
        { modelId: "tile", protected: ["kept_by_operator"], bytes: 200000000n },
        { modelId: "clay", protected: [], bytes: 50000000n },
      ],
    },
  });
  api.getEvidence.mockImplementation((_operation: string, id: string) =>
    Promise.resolve({
      model_id: id,
      reason: "Preferred on this machine",
      estimated_seconds: 14,
      setup_bytes: 5300000000,
    }),
  );
});
afterEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
});

it("sorts local and recommended items, identifies blocked installs and filters by operation", async () => {
  api.listModels.mockRejectedValueOnce(new Error("Busy"));
  const { click, user } = page(<ToolkitPage />, route);
  await click(/^Try again$/);
  await click(/^Show them$/);
  expect(screen.getByRole("link", { name: /Downloading/ })).toHaveAttribute("href", "/activity?job=blue-1");
  expect(screen.getByRole("link", { name: /Which one/ })).toHaveAttribute("href", "/toolkit?tab=try");
  expect(screen.getAllByText(/Needs more memory/)).toHaveLength(2);
  expect(screen.getAllByRole("button", { name: /^Get$/ })).toHaveLength(1);
  expect(screen.getByText(/Managed by AI Gateway/)).toBeInTheDocument();
  expect(screen.getByText(/^Online$/)).toBeInTheDocument();
  expect(screen.getByText(/^Built in$/)).toBeInTheDocument();
  const sorted = screen.getAllByRole("button", { name: /^(Tile|Clay|Blue|Amber) / });
  expect(sorted.map((item) => item.textContent.split("Remove")[0])).toEqual(["Tile", "Clay", "Amber", "Blue"]);
  await user.selectOptions(screen.getByRole("combobox"), "resize");
  expect(screen.queryByText(/^Amber$/)).toBeNull();
  await user.selectOptions(screen.getByRole("combobox"), "");
  await user.type(screen.getByRole("searchbox"), "absent");
  expect(screen.getByText(/No matching/)).toBeInTheDocument();
  await user.click(screen.getByRole("switch", { name: /space runs short/ }));
  expect(readStoredSettings().storageWarnings).toBe(false);
});

it("requires successful size lookup before download, including one-time Python storage", async () => {
  api.getEvidence.mockRejectedValueOnce(new Error("No estimate"));
  api.installModel
    .mockRejectedValueOnce(new Error("No space"))
    .mockResolvedValueOnce({ alreadyInstalled: false, jobId: "setup" });
  api.getJob.mockResolvedValue({
    job: { id: "setup", state: JobState.RUNNING, operation: "model_install", progress: 42, resultMeta: {} },
  });
  const { click, user } = page(<ToolkitPage />, route + "&q=amber");
  await click(/^Get$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("No estimate");
  const get = dialog().getByRole("button", { name: /^Get$/ });
  expect(get).toBeDisabled();
  expect(api.installModel).not.toHaveBeenCalled();
  await click(/^Try again$/);
  expect((await screen.findByText(/Extra space for Python/)).parentElement).toHaveTextContent("5.3 GB");
  await user.click(get);
  expect(await screen.findByRole("alert")).toHaveTextContent("No space");
  await user.click(get);
  expect(await screen.findByRole("progressbar")).toHaveValue(42);
  expect(api.installModel).toHaveBeenCalledWith({ id: "amber" });
  expect(dialog().getByRole("link", { name: "Open in Activity" })).toHaveAttribute("href", "/activity?job=setup");
  await click("Close");
  expect(api.cancelJob).not.toHaveBeenCalled();
});

it("keeps a pinned model safe and confirms removal separately", async () => {
  api.setModelKeep.mockRejectedValueOnce(new Error("Busy"));
  const { click, user, workspace } = page(<ToolkitPage />, route);
  expect(await screen.findByRole("button", { name: /Remove Tile/ })).toBeDisabled();
  await click(/^Unpin Tile$/);
  expect(api.setModelKeep).toHaveBeenCalledWith({ id: "tile", keep: false });
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Busy"));
  await click(/^Keep Clay$/);
  expect(api.setModelKeep).toHaveBeenCalledWith({ id: "clay", keep: true });
  await click(/^Remove Clay$/);
  await click(/^Close$/);
  expect(api.removeModel).not.toHaveBeenCalled();
  await click(/^Remove Clay$/);
  await user.click(dialog().getByRole("button", { name: /^Remove$/ }));
  expect(api.removeModel).toHaveBeenCalledWith({ id: "clay" });
});

it("explains automatic choice and switches a default per operation without disabling the model", async () => {
  const { click, user } = page(<ToolkitPage />, route, { expert: true });
  await click(/^Clay /);
  const choice = await screen.findByText(/Preferred on this machine/);
  expect(choice).toHaveTextContent("≈ 14 s");
  expect(choice).toHaveAttribute("dir", "auto");
  expect(dialog().getByText(/CC0/)).toBeInTheDocument();
  expect(dialog().getByText(/720 × 480/)).toHaveAttribute("dir", "ltr");
  expect(dialog().getByText(/Fast on CPU/).tagName).toBe("BDI");
  await click(/^Always use for this tool$/);
  expect(api.setDefaultModel).toHaveBeenCalledWith({ operation: "object_removal", modelId: "clay" });
  await click(/^Clay /);
  await user.selectOptions(dialog().getByRole("combobox"), "resize");
  await click(/^Choose automatically$/);
  expect(api.setDefaultModel).toHaveBeenLastCalledWith({ operation: "resize", modelId: "" });
  expect(api.getEvidence).toHaveBeenCalledWith("resize", "clay", expect.any(AbortSignal));
  expect(api.setModelEnabled).not.toHaveBeenCalled();
  await click(/^Clay /);
  await user.click(dialog().getByRole("switch"));
  expect(api.setModelEnabled).toHaveBeenCalledWith({
    id: "clay",
    enabled: false,
    actor: "operator",
    reason: "Toolkit",
  });
});

it("explains special providers and memory limits without offering impossible downloads", async () => {
  const { click } = page(<ToolkitPage />, route);
  await click(/^Show them$/);
  for (const [name, detail] of [
    [/^Giant /, /9 GB graphics memory/],
    [/^Mini /, /Built in/],
    [/^Cloud /, /Online/],
    [/^Vision /, /AI Gateway/],
    [/^Off model /, /419\.4 MB/],
  ] as const) {
    await click(name);
    expect(dialog().getByText(detail)).toBeInTheDocument();
    expect(dialog().queryByRole("button", { name: /^Get$/ })).toBeNull();
    await click(/^Close$/);
  }
});

it("loads diagnostics only on request and asks before provisioning an expert backend", async () => {
  api.listBlocklist
    .mockRejectedValueOnce(new Error("Unavailable"))
    .mockResolvedValue({ entries: [{ id: "bad", reason: "Invalid weights" }] });
  api.doctorBackends.mockResolvedValue({
    backends: [
      { name: "CPU", available: true, detail: "Local" },
      { name: "CUDA", available: false, remediation: "Install toolkit", hostTool: "cuda" },
    ],
  });
  api.ensureBackend.mockResolvedValue({ detail: "Setup scheduled" });
  const { user, click, workspace } = page(<ToolkitPage />, route, { expert: true });
  expect(api.doctorBackends).not.toHaveBeenCalled();
  await user.click(screen.getByText(/Backends and blocked/));
  await click(/^Try again$/);
  expect(await screen.findByText(/^Invalid weights$/)).toBeInTheDocument();
  await click(/^Set up$/);
  await click(/^Close$/);
  expect(api.ensureBackend).not.toHaveBeenCalled();
  await click(/^Set up$/);
  await click(/^Install cuda$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Setup scheduled"));
  expect(api.ensureBackend).toHaveBeenCalledWith({ tool: "cuda" });
});

it("applies rapid text and tool edits together after opening a model link", async () => {
  const { user } = page(<ToolkitPage />, route + "&q=amber");
  await screen.findByText(/^Amber$/);
  const search = screen.getByRole("searchbox");
  await user.clear(search);
  await user.selectOptions(screen.getByRole("combobox"), "resize");
  expect(search).toHaveValue("");
  expect(screen.getByText(/^Clay$/)).toBeInTheDocument();
  expect(screen.queryByText(/^Amber$/)).toBeNull();
  await user.type(search, "mini");
  expect(screen.queryByText(/^Clay$/)).toBeNull();
  expect(screen.getByText(/^Mini$/)).toBeInTheDocument();
});

it("respects the tool in a direct link and shows a repair before offering that model as a default", async () => {
  api.listOperationModels.mockResolvedValue({
    candidates: [{ model: models[0], readyState: "smoke_failed", fit: { runnable: true, fitClass: "cpu" } }],
  });
  api.provisionModels.mockResolvedValue({ jobId: "repair" });
  api.getJob.mockResolvedValue({
    job: { id: "repair", operation: "model_provision", state: JobState.FAILED, error: "Insufficient space" },
  });
  const { click } = page(<ToolkitPage />, route + "&operation=resize&model=clay", { phone: true });
  expect(await screen.findByText(/Load check failed.*CPU/)).toBeVisible();
  expect(dialog().getByRole("combobox")).toHaveValue("resize");
  expect(dialog().getByRole("button", { name: "Choose automatically" })).toBeEnabled();
  expect(api.provisionModels).not.toHaveBeenCalled();
  await click("Set up");
  expect(api.provisionModels).toHaveBeenCalledWith({ modelIds: ["clay"] });
  expect(await screen.findByRole("alert")).toHaveTextContent("Insufficient space");
  await click("Review setup");
  expect(api.provisionModels).toHaveBeenCalledOnce();
});

it("requires confirmation to verify installed files and refreshes readiness on completion", async () => {
  api.provisionModels.mockResolvedValue({ jobId: "verification" });
  api.getJob.mockResolvedValue({
    job: { id: "verification", operation: "model_provision", state: JobState.SUCCEEDED },
  });
  const { click } = page(<ToolkitPage />, route + "&model=clay");
  await click("Check installation");
  expect(api.provisionModels).not.toHaveBeenCalled();
  await click("Run check");
  expect(api.provisionModels).toHaveBeenCalledWith({ modelIds: ["clay"] });
  await click("Continue");
  expect(await screen.findByRole("button", { name: "Check installation" })).toBeVisible();
  expect(api.listOperationModels.mock.calls.length).toBeGreaterThan(1);
});

it("keeps derived techniques discoverable without unlocking an unproven workflow", async () => {
  api.listOperationModels.mockResolvedValue({
    candidates: [{ model: models[3], readyState: "derived_pipeline_unproven", caveat: "Incomplete workflow" }],
  });
  const { click } = page(<ToolkitPage />, route + "&operation=resize");
  await click(/^Amber /);
  expect(dialog().getByText(available.verdict.reason)).toHaveAttribute("dir", "auto");
  expect(dialog().getByText(/Incomplete workflow/)).toBeVisible();
  expect(dialog().queryByRole("button", { name: "Get" })).toBeNull();
  expect(dialog().queryByRole("button", { name: "Always use for this tool" })).toBeNull();
});

it("only removes individually selected, still eligible models after review", async () => {
  const { user, click } = page(<ToolkitPage />, route);
  await click("Free up space");
  expect(dialog().getAllByRole("checkbox")).toHaveLength(1);
  expect(dialog().getByRole("button", { name: /Review/ })).toBeDisabled();
  await user.click(dialog().getByRole("checkbox", { name: /Clay/ }));
  await click(/Review · 50 MB/);
  expect(api.offloadModels).not.toHaveBeenCalled();
  api.offloadModels.mockResolvedValue({ receipts: [{ modelId: "clay", outcome: "skipped" }] });
  await click(/Remove downloads · 50 MB/);
  expect(api.offloadModels).toHaveBeenCalledWith({ modelIds: ["clay"], apply: true });
  expect(await screen.findByRole("alert")).toHaveTextContent("Clay");
  expect(api.removeModel).not.toHaveBeenCalled();
});

function FromStudio() {
  const location = useLocation();
  if (location.pathname === "/toolkit") return <ToolkitPage />;
  return (
    <Link
      to={route + "&operation=object_removal&model=clay"}
      state={{ studioOperation: "object_removal", studio: "/studio/new?picture=abc%2Bdef&step=2&base=101&model=old" }}
    >
      {location.pathname}
    </Link>
  );
}

it("returns to the same Studio project and step with just the newly chosen model", async () => {
  const { user } = page(<FromStudio />);
  await user.click(screen.getByRole("link"));
  expect(await screen.findByRole("link", { name: "Use in Studio" })).toHaveAttribute(
    "href",
    "/studio/new?picture=abc%2Bdef&step=2&base=101&model=clay",
  );
  expect(api.setDefaultModel).not.toHaveBeenCalled();
});

it("keeps the return link without applying a different operation's model to the draft", async () => {
  const { user, click } = page(<FromStudio />);
  await user.click(screen.getByRole("link"));
  await screen.findByRole("link", { name: "Use in Studio" });
  await user.click(dialog().getByRole("button", { name: "Close" }));
  await user.selectOptions(screen.getByRole("combobox"), "resize");
  await click(/^Clay /);
  expect(await dialog().findByRole("button", { name: "Choose automatically" })).toBeVisible();
  expect(dialog().queryByRole("link", { name: "Use in Studio" })).toBeNull();
  await user.click(dialog().getByRole("button", { name: "Close" }));
  expect(screen.getByRole("link", { name: "Back to Studio" })).toHaveAttribute(
    "href",
    "/studio/new?picture=abc%2Bdef&step=2&base=101&model=old",
  );
});

it("stays on the selected operation through a storage review and never submits a blank list", async () => {
  const { user } = page(<ToolkitPage />, route + "&operation=object_removal&model=amber");
  expect(await screen.findByText(/Space may run short/)).toBeVisible();
  await user.click(dialog().getByRole("button", { name: "Free up space" }));
  expect(dialog().getByRole("button", { name: /Review/ })).toBeDisabled();
  await user.click(dialog().getByRole("button", { name: "Close" }));
  expect(await screen.findByText(/Space may run short/)).toBeVisible();
  expect(screen.getByRole("combobox")).toHaveValue("object_removal");
  expect(api.offloadModels).not.toHaveBeenCalled();
  expect(api.installModel).not.toHaveBeenCalled();
});

it("resumes a running setup, asks before canceling and waits for its terminal state", async () => {
  const task = {
    id: "blue-1",
    state: JobState.RUNNING,
    progress: 43,
    operation: "model_install",
    request: { modelId: "blue" },
    resultMeta: {},
  };
  api.listJobs.mockResolvedValue({ jobs: [task] });
  api.cancelJob.mockImplementationOnce(() => {
    api.listJobs.mockResolvedValue({ jobs: [{ ...task, state: JobState.CANCELED }] });
    return Promise.resolve({});
  });
  const { click, user } = page(<ToolkitPage />, route + "&q=blue", { phone: true });
  await screen.findByRole("link", { name: /Downloading/ });
  await click(/^Blue /);
  expect(dialog().getByRole("progressbar")).toHaveValue(43);
  await click("Cancel job");
  const asking = screen.getByRole("dialog", { name: /Cancel this job/ });
  expect(api.cancelJob).not.toHaveBeenCalled();
  await user.click(within(asking).getByRole("button", { name: "Cancel job" }));
  expect(api.cancelJob).toHaveBeenCalledWith({ id: "blue-1" });
  await click("Review setup");
  expect(await screen.findByText(/Extra space for Python/)).toBeVisible();
  expect(api.installModel).not.toHaveBeenCalled();
});

it("cannot authorize an estimate for a different model", async () => {
  api.getEvidence.mockResolvedValueOnce({ model_id: "tile", model_bytes: 3000000 });
  const { click } = page(<ToolkitPage />, route + "&model=amber");
  expect(await screen.findByRole("alert")).toHaveTextContent(/Refresh/);
  expect(dialog().getByRole("button", { name: "Get" })).toBeDisabled();
  expect(api.installModel).not.toHaveBeenCalled();
  await click("Try again");
  await waitFor(() => expect(dialog().getByRole("button", { name: "Get" })).toBeEnabled());
  expect(api.installModel).not.toHaveBeenCalled();
});

it("keeps a lost terminal result unresolved without a completion mark or a retry", async () => {
  api.provisionModels.mockResolvedValue({ jobId: "lost" });
  api.getJob.mockResolvedValue({
    job: {
      id: "lost",
      operation: "model_provision",
      state: JobState.UNSPECIFIED,
      resultMeta: { outcome_unavailable: "true" },
    },
  });
  const { click } = page(<ToolkitPage />, route + "&model=clay");
  await click("Check installation");
  await click("Run check");
  expect(await screen.findByRole("alert")).toHaveTextContent(/Final status unavailable/);
  expect(dialog().getByRole("link", { name: "Open in Activity" })).toHaveAttribute("href", "/activity?job=lost");
  expect(dialog().queryByRole("button", { name: /Continue|Review setup/ })).toBeNull();
  expect(screen.getByRole("dialog").querySelector(".ht-illustration")).toBeNull();
  expect(api.provisionModels).toHaveBeenCalledOnce();
});

it("cancels an obsolete model preview before switching the model off", async () => {
  let reading: AbortSignal | undefined;
  api.getEvidence.mockImplementationOnce((_op: string, _model: string, signal: AbortSignal) => {
    reading = signal;
    return new Promise<void>(() => undefined);
  });
  const duringChange = vi.fn();
  api.setModelEnabled.mockImplementationOnce(() => {
    duringChange(reading?.aborted);
    return Promise.resolve({});
  });
  const { user } = page(<ToolkitPage />, route + "&model=clay");
  await waitFor(() => expect(reading?.aborted).toBe(false));
  await user.click(dialog().getByRole("switch"));
  await waitFor(() => expect(duringChange).toHaveBeenCalledWith(true));
});

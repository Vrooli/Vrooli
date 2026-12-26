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
  getHostSummary: () => Promise.resolve({ host: { hasGpu: true, vramKnown: true, vramTotalGb: 4, ramGb: 16 } }),
}));
vi.mock("../api/jobs", async (original) => ({
  ...(await original<typeof import("../api/jobs")>()),
  jobsClient: { listJobs: api.listJobs },
}));

const base = { operations: ["object_removal"], backend: "onnx", sizeMbApprox: 400, enabled: true };
const available = { ...base, verdict: { grade: VerdictGrade.RECOMMENDED, reason: "In-house test passed" } };
const installed = { ...base, install: { installed: true, sizeBytes: 50000000n } };
const models = [
  {
    ...installed,
    id: "clay",
    name: "Clay",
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
  api.listDefaults.mockResolvedValue({ defaults: [{ operation: "resize", modelId: "clay", source: "user" }] });
  api.listJobs.mockResolvedValue({
    jobs: [{ state: JobState.RUNNING, operation: "model_install", request: { modelId: "blue" } }],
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
  api.getEvidence.mockResolvedValue({
    reason: "Preferred on this machine",
    estimated_seconds: 14,
    setup_bytes: 5300000000,
  });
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
  expect(screen.getByRole("link", { name: /Getting it/ })).toHaveAttribute("href", "/activity");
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
  api.installModel.mockRejectedValueOnce(new Error("No space")).mockResolvedValueOnce({ alreadyInstalled: false });
  const { click, user, workspace } = page(<ToolkitPage />, route + "&q=amber");
  await click(/^Get$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("No estimate");
  const get = dialog().getByRole("button", { name: /^Get$/ });
  expect(get).toBeDisabled();
  expect(api.installModel).not.toHaveBeenCalled();
  await click(/^Try again$/);
  expect(await screen.findByText(/Extra space for Python/)).toHaveTextContent("5.3 GB");
  await user.click(get);
  expect(await screen.findByRole("alert")).toHaveTextContent("No space");
  await user.click(get);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Download started"));
  expect(api.installModel).toHaveBeenCalledWith({ id: "amber" });
  expect(screen.queryByRole("dialog")).toBeNull();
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
  expect(await screen.findByText(/Preferred on this machine/)).toHaveTextContent("≈ 14 s");
  expect(dialog().getByText(/CC0/)).toBeInTheDocument();
  expect(dialog().getByText(/Fast on CPU/)).toBeInTheDocument();
  await click(/^Always use for this tool$/);
  expect(api.setDefaultModel).toHaveBeenCalledWith({ operation: "object_removal", modelId: "clay" });
  await click(/^Clay /);
  await user.selectOptions(dialog().getByRole("combobox"), "resize");
  await click(/^Choose automatically$/);
  expect(api.setDefaultModel).toHaveBeenLastCalledWith({ operation: "resize", modelId: "" });
  expect(api.getEvidence).toHaveBeenCalledWith("resize", "clay");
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
    [/^Off model /, /400 MB/],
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

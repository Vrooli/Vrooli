import { screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { JobState } from "../api/jobs";
import { ComputerPage, StorageBar } from "./ComputerPage";
import { bytes, type OwnerSettings } from "./data";

const api = vi.hoisted(() => ({
  getHost: vi.fn(),
  listJobs: vi.fn(),
  getStorage: vi.fn(),
  save: vi.fn(),
}));
vi.mock("../api/jobs", async (original) => ({
  ...(await original<typeof import("../api/jobs")>()),
  jobsClient: { listJobs: api.listJobs },
}));
vi.mock("../api/models", () => ({
  getHostSummary: api.getHost,
  modelsClient: {
    listModels: () =>
      Promise.resolve({
        models: [
          { id: "giant", name: "Full-size", hardware: { gpuRequired: true, minVramGb: 24 } },
          { id: "cpu", name: "Small" },
        ],
      }),
    getModelStorage: api.getStorage,
  },
}));
vi.mock("../api/photoLibrary", () => ({
  photoLibraryClient: { listFolders: () => Promise.resolve({ folders: [] }) },
}));

const host = {
  cpuCores: 8,
  ramGb: 48,
  hasGpu: true,
  vramKnown: true,
  vramTotalGb: 8,
  vramFreeGb: 5,
  gpuName: "Drawing card",
};
const report = {
  mode: "reserve_deficit",
  installedBytes: 10000000n,
  freeBytes: 2000n,
  headroomBytes: 0n,
  candidates: [
    { modelId: "in use", bytes: 5000000n, protected: ["pin"] },
    { modelId: "idle model", bytes: 5000000n, protected: [] },
  ],
};
const policy: OwnerSettings = { away: "ask", monthly_usd: 7, adult: false, sell: false, apps: {} };
beforeEach(() => {
  api.getHost.mockResolvedValue({ host });
  api.getStorage.mockResolvedValue({ report });
  api.listJobs.mockResolvedValue({
    jobs: [
      {
        id: "fetch",
        resultMeta: {},
        operation: "model_install",
        request: { modelId: "red" },
        state: JobState.RUNNING,
        progress: 43,
      },
      { id: "work", resultMeta: {}, operation: "test_job", message: "Preparing", state: JobState.QUEUED, progress: 0 },
    ],
  });
  api.save.mockImplementation((body: OwnerSettings) => Response.json(body));
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init: RequestInit) => {
      if (path.endsWith("/ai/spending"))
        return Response.json({
          recorded_usd: 0,
          pending_usd: 0,
          resets_at: "2027-01-01",
          daily_limit_usd: 3,
          default_job_limit_usd: 0.25,
        });
      if (path.endsWith("/models/containment")) return Response.json({ disk: { floor_bytes: 50000000000 } });
      if (init.method === "PUT" && typeof init.body === "string") return api.save(JSON.parse(init.body));
      return Response.json(policy);
    }),
  );
});
afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

it("distinguishes running and incompatible jobs, pinned files and removable storage", async () => {
  const { click, workspace } = page(<ComputerPage />);
  expect(await screen.findByText(host.gpuName)).toBeInTheDocument();
  expect(screen.getByText(/^3 GB$/)).toBeInTheDocument();
  expect(screen.getByRole("progressbar")).toHaveAttribute("value", "43");
  expect(screen.getByText(/^Preparing$/)).toBeInTheDocument();
  expect(screen.getByText(/^Full-size$/)).toBeInTheDocument();
  expect(screen.queryByText(/^Small$/)).toBeNull();
  expect(await screen.findByRole("link", { name: /Review idle model/ })).toHaveAttribute(
    "href",
    "/toolkit?tab=models&model=idle%20model",
  );
  expect(screen.queryByText(/in use ·/i)).toBeNull();
  expect(screen.getByRole("meter")).toHaveAttribute("aria-valuemax", "10002000");
  expect(screen.getByText(/kept free/)).toHaveTextContent(/50 GB/);
  await click(/^Add a folder$/);
  expect(workspace.bringIn).toHaveBeenCalledOnce();
});

it("keeps online permission separate from the cap and confirms a custom dollar amount", async () => {
  const { user, click } = page(<ComputerPage />);
  await click(/^Ask$/);
  expect(api.save).not.toHaveBeenCalled();
  await click(/^Never$/);
  await waitFor(() => expect(api.save).toHaveBeenCalledWith({ ...policy, away: "no" }));
  await click(/^\$10$/);
  expect(screen.getByRole("spinbutton")).toHaveValue(10);
  await click(/^Close$/);
  expect(api.save).toHaveBeenCalledTimes(1);
  await click(/^Set another limit$/);
  const limit = screen.getByRole("spinbutton");
  expect(limit).toHaveValue(7);
  await user.clear(limit);
  await user.type(limit, "9.50");
  await click(/^Apply$/);
  await screen.findByRole("button", { name: /^\$9\.5$/ });
  expect(api.save).toHaveBeenLastCalledWith({ ...policy, away: "no", monthly_usd: 9.5 });
  await click(/^Nothing$/);
  expect(screen.getByRole("spinbutton")).toHaveValue(0);
  await click(/^Apply$/);
  await waitFor(() => expect(api.save).toHaveBeenLastCalledWith({ ...policy, away: "no", monthly_usd: 0 }));
});

it("recovers independent probes and preserves a failed limit in the open sheet", async () => {
  api.getHost
    .mockRejectedValueOnce(new Error("hardware offline"))
    .mockResolvedValueOnce({ host: { ...host, vramKnown: false } });
  api.getStorage.mockRejectedValueOnce(new Error("storage offline"));
  api.save.mockReturnValueOnce(new Response("Owner only", { status: 403 }));
  const { user, click, workspace } = page(<ComputerPage />);
  await screen.findByText(/^hardware offline$/);
  await screen.findByText(/^storage offline$/);
  for (const alert of screen.getAllByRole("alert")) await user.click(within(alert).getByRole("button"));
  expect(await screen.findByText(/Card memory could not/)).toBeInTheDocument();
  expect(await screen.findByRole("meter")).toBeInTheDocument();
  expect(screen.queryByText(/^Full-size$/)).toBeNull();
  await click(/^\$5$/);
  await click(/^Apply$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Owner only");
  expect(workspace.notify).toHaveBeenCalledWith("Owner only");
  expect(screen.getByRole("spinbutton")).toHaveValue(5);
});

it("does not treat CPU-only hardware or empty storage as a failed probe", async () => {
  api.getHost.mockResolvedValueOnce({ host: { ...host, hasGpu: false, vramKnown: false } });
  api.getStorage.mockResolvedValueOnce({
    report: { installedBytes: 0n, freeBytes: 1000n, candidates: [], headroomBytes: 500n },
  });
  const { unmount } = page(<ComputerPage />);
  expect(await screen.findByText(/No card in this computer/)).toBeInTheDocument();
  expect(await screen.findByRole("meter")).toHaveAttribute("aria-valuenow", "0");
  expect(screen.queryByText(/Space is tight/)).toBeNull();
  unmount();
  api.getStorage.mockResolvedValueOnce({ report: { ...report, mode: "normal", headroomBytes: 3n, candidates: [] } });
  page(<StorageBar compact />);
  expect(await screen.findByRole("meter")).toHaveAttribute("aria-valuenow", "10000000");
  expect(bytes(17)).toBe("17 B");
});

it("never recommends removing a model when every installed item is protected", async () => {
  api.getStorage.mockResolvedValueOnce({
    report: { ...report, candidates: report.candidates.filter((item) => item.protected.length > 0) },
  });
  page(<StorageBar />);
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/Free up some storage/));
  expect(screen.queryByRole("link")).toBeNull();
});

it("lets the owner keep the latest limit after a competing settings write", async () => {
  api.save.mockReturnValueOnce(new Response("Out of date", { status: 412 }));
  const { click } = page(<ComputerPage />);
  await click(/^\$10$/);
  await click(/^Apply$/);
  await screen.findByText(/^Current limit$/);
  expect(screen.getByText(/^USD 7$/)).toBeVisible();
  expect(screen.getByRole("spinbutton")).toHaveValue(10);
  await click(/^Keep current limit$/);
  expect(api.save).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("dialog")).toBeNull();
});

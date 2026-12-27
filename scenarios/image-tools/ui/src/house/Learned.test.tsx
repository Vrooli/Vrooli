import { screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { ToolkitPage } from "./ToolkitPage";

const api = vi.hoisted(() => ({
  adapters: vi.fn(),
  listModels: vi.fn().mockResolvedValue({ models: [] }),
  getModelStorage: vi.fn().mockResolvedValue({}),
  listJobs: vi.fn().mockResolvedValue({ jobs: [] }),
  getJob: vi.fn().mockResolvedValue({ job: { id: "work", operation: "adapter_install", state: 2, progress: 25 } }),
  subjects: vi.fn(),
  move: vi.fn(),
  setAdapterEnabled: vi.fn(),
  removeAdapter: vi.fn(),
  installAdapter: vi.fn(),
  inspectAdapterSource: vi.fn(),
  importAdapter: vi.fn(),
  inspectModelSource: vi.fn(),
  importModel: vi.fn(),
  addCustomModel: vi.fn(),
}));
vi.mock("../api/jobs", async (original) => ({
  ...(await original<typeof import("../api/jobs")>()),
  jobsClient: api,
}));
vi.mock("../api/models", () => ({ modelsClient: api, VerdictGrade: { RECOMMENDED: 1 } }));
vi.mock("../api/evidence", () => ({ adaptersClient: api, listAdapters: api.adapters }));
vi.mock("../api/photoLibrary", () => ({
  photoLibraryClient: { listSubjects: api.subjects, thumbnailURL: () => "/cup.webp" },
}));

const styles = "/toolkit?tab=learned";
const sheet = () => within(screen.getByRole("dialog"));
const source = {
  repoId: "gallery/tile",
  license: "CC0",
  kind: { kind: "lora" },
  sizeBytes: 10000000n,
  architecture: { architecture: "photo" },
  proposed: { id: "tile", name: "Tile" },
};
beforeEach(() => {
  api.adapters.mockResolvedValue([
    {
      id: "clay+red",
      name: "Clay",
      kind: "lora",
      architecture: "image",
      sizeMbApprox: 7,
      enabled: true,
      ready: true,
      install: { installed: true },
      capabilityLabels: { license: "CC0", commercialUseNotes: "No constraints" },
    },
    { id: "paper", kind: "lora", architecture: "sketch", sizeMbApprox: 2, enabled: true },
    {
      id: "outline",
      name: "Edge",
      kind: "control",
      sizeMbApprox: 12,
      architecture: "image",
      install: { installed: true },
    },
  ]);
  api.subjects.mockResolvedValue({
    subjects: [
      { id: "1", label: "Teapot", cover_asset_id: "teapot #1" },
      { id: "2", label: "Cup" },
    ],
  });
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, init: RequestInit) => {
      if (init.method === "PUT" && typeof init.body === "string") {
        api.move(JSON.parse(init.body));
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      return Promise.resolve(Response.json({ "clay+red": "Mineral", paper: "Organic" }));
    }),
  );
});
afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

it("loads subjects, styles and helpers independently and filters without losing folders", async () => {
  api.subjects.mockRejectedValueOnce(new Error("Subjects unavailable"));
  api.adapters.mockRejectedValueOnce(new Error("Styles unavailable"));
  vi.mocked(fetch).mockResolvedValueOnce(new Response("Folders unavailable", { status: 503 }));
  const { user, click } = page(<ToolkitPage />, styles);
  await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(3));
  for (const alert of screen.getAllByRole("alert")) await user.click(within(alert).getByRole("button"));
  expect((await screen.findByRole("link", { name: /Teapot/ })).getAttribute("href")).toMatch(
    /^\/studio\/teapot%20%231\?tool=/,
  );
  expect(screen.getByRole("link", { name: /Cup/ })).toHaveAttribute("href", "/collections");
  await click(/^Edge /);
  expect(sheet().queryByRole("link")).toBeNull();
  await click(/^Close$/);
  await user.selectOptions(screen.getByRole("combobox"), "Mineral");
  expect(screen.queryByText(/^paper$/)).toBeNull();
  await click(/^Clay /);
  expect(sheet().getByText(/CC0/)).toHaveTextContent("No constraints");
  expect(sheet().getByRole("link")).toHaveAttribute("href", "/studio/new?tool=text_to_image&adapter=clay%2Bred");
  const name = sheet().getByLabelText(/^Folder name$/);
  expect(name).toHaveValue("Mineral");
  await user.clear(name);
  expect(sheet().getByRole("button", { name: /Remove from folder/ })).toBeEnabled();
  await user.type(name, " Tile ");
  await click(/^Move to folder$/);
  expect(api.move).toHaveBeenCalledWith({ id: "clay+red", folder: "Tile" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.getByText(/^paper$/)).toBeInTheDocument();
  await user.type(screen.getByRole("searchbox"), "oops");
  expect(screen.getByText(/Use Add/)).toBeInTheDocument();
});

it("installs missing adapters, disables existing ones and asks again before removal", async () => {
  api.installAdapter.mockRejectedValueOnce(new Error("Offline")).mockResolvedValueOnce({ alreadyInstalled: true });
  const { click, user, workspace } = page(<ToolkitPage />, styles, { expert: true });
  await click(/^paper /);
  await click(/^Get$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  await click(/^Get$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Already installed"));
  expect(api.installAdapter).toHaveBeenCalledWith({ id: "paper" });
  await click(/^Clay /);
  await user.click(sheet().getByRole("switch"));
  expect(api.setAdapterEnabled).toHaveBeenCalledWith({ id: "clay+red", enabled: false });
  await click(/^Clay /);
  await click(/^Remove$/);
  expect(api.removeAdapter).not.toHaveBeenCalled();
  await click(/^Confirm removal$/);
  expect(api.removeAdapter).toHaveBeenCalledWith({ id: "clay+red" });
});

it("inspects a style before import, resets rights when the source changes and never exposes shared host paths", async () => {
  api.inspectAdapterSource.mockResolvedValue(source);
  api.importAdapter.mockResolvedValue({ jobId: "work" });
  const { click, user, workspace } = page(<ToolkitPage />, styles, { phone: true });
  await click(/^Add$/);
  expect(sheet().getByRole("button", { name: /^Style$/ })).toHaveAttribute("aria-pressed", "true");
  expect(sheet().queryByRole("button", { name: /Local file/ })).toBeNull();
  const link = sheet().getByLabelText(/Hugging Face/);
  await user.type(link, "gallery/tile");
  await click(/^Check online$/);
  expect(api.inspectAdapterSource).toHaveBeenCalledWith({ source: "gallery/tile" });
  expect(api.importAdapter).not.toHaveBeenCalled();
  await user.click(await sheet().findByRole("switch"));
  await user.type(link, "2");
  expect(sheet().queryByRole("switch")).toBeNull();
  await click(/^Check online$/);
  expect(await sheet().findByRole("switch")).not.toBeChecked();
  await user.type(sheet().getByLabelText(/Model family/), " XL");
  await user.type(sheet().getByLabelText(/Identifier/), "-two");
  await user.type(sheet().getByLabelText(/^Name$/), " 2");
  await click(/^Add and download$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Download started"));
  expect(api.importAdapter).toHaveBeenCalledWith({
    id: "tile-two",
    kind: "lora",
    name: "Tile 2",
    architecture: "photo XL",
    source: "gallery/tile2",
    attestCommercialRights: false,
  });
});

it("shows missing terms, inspection errors and a model’s supported tools", async () => {
  api.inspectModelSource
    .mockRejectedValueOnce(new Error("Unknown repository"))
    .mockResolvedValueOnce({ repoId: "set", sizeBytes: 4200n, offeredOperations: ["resize", "unlisted"] });
  api.importModel.mockResolvedValue({ jobId: "" });
  const { user, click, workspace } = page(<ToolkitPage />, styles);
  await click(/^Add$/);
  await click(/^Model$/);
  await user.type(sheet().getByLabelText(/Hugging Face/), "set");
  await click(/^Check online$/);
  expect(await screen.findByRole("alert")).toHaveTextContent("Unknown repository");
  await click(/^Check online$/);
  expect(await screen.findByText(/Terms unknown/)).toBeInTheDocument();
  expect(screen.getByText(/Change the size, unlisted/)).toBeInTheDocument();
  await user.type(sheet().getByLabelText(/Identifier/), "local");
  expect(sheet().getByRole("button", { name: /Add and download/ })).toBeDisabled();
  await user.type(sheet().getByLabelText(/Model family/), "sdxl");
  await click(/^Add and download$/);
  await waitFor(() => expect(workspace.notify).toHaveBeenCalledWith("Added to the toolkit"));
  expect(api.importModel).toHaveBeenCalledWith({
    id: "local",
    name: "",
    architecture: "sdxl",
    source: "set",
    attestCommercialRights: false,
  });
});

it("registers an existing local artifact only for a personal install", async () => {
  const { queryClient, click, user } = page(<ToolkitPage />, styles);
  queryClient.setQueryDefaults(["access"], { gcTime: 60000 });
  queryClient.setQueryData(["access"], { mode: "personal_local" });
  await click(/^Add$/);
  await click(/^Local file$/);
  await user.type(sheet().getByLabelText(/Path on/), "/cups/model");
  await user.selectOptions(sheet().getByRole("combobox", { name: /For tool/ }), "object_removal");
  await user.type(sheet().getByLabelText(/Backend/), "onnx");
  await user.type(sheet().getByLabelText(/Identifier/), "cups");
  await click(/^Add model$/);
  expect(api.addCustomModel).toHaveBeenCalledWith({
    model: { id: "cups", name: "", operations: ["object_removal"], backend: "onnx" },
    localPath: "/cups/model",
  });
  expect(api.inspectModelSource).not.toHaveBeenCalled();
  expect(await screen.findByRole("link", { name: /Open in Toolkit/ })).toHaveAttribute(
    "href",
    "/toolkit?tab=models&model=cups",
  );
});

it("opens the exact style by link and keeps the search on dismissal", async () => {
  const { click } = page(<ToolkitPage />, styles + "&q=paper&adapter=clay%2Bred");
  expect(await screen.findByRole("dialog", { name: "Clay" })).toBeVisible();
  await click("Close");
  expect(screen.getByRole("searchbox")).toHaveValue("paper");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByRole("button", { name: /^paper/ })).toBeVisible();
});

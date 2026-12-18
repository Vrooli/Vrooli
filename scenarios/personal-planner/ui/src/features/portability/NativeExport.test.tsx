import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { API_BASE } from "../../api/client";
import type { ExportJob } from "../../api/portability";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { NativeExport } from "./NativeExport";

const copy = strings.pages.portability.nativeExport;
const root = `${API_BASE}/api/v1/portability/exports/native`;
const queued: ExportJob = { id: "job-1", state: "queued", records: 0, bytes: 0, expires_at: "2099-05-18T19:00:00Z" };
const running: ExportJob = { ...queued, state: "running", records: 1_234 };
const ready: ExportJob = { ...running, state: "ready", records: 10_001, bytes: 2_000_000 };
const canceled: ExportJob = { ...queued, state: "canceled" };
const failed: ExportJob = { ...queued, state: "failed", failure: "generation failed" };
const fetchFailure = () => Response.json({}, { status: 503 });

function registerWorkspace(initialJob: ExportJob | null) {
  let latest = initialJob;
  const lookup = vi.fn(() => Response.json({ job: latest }));
  const prepare = vi.fn((_key: string | null) => {
    latest = queued;
    return Response.json(latest);
  });
  const discard = vi.fn((_url: string) => {
    latest = canceled;
    return Response.json(latest);
  });
  const fetch = vi.fn((url: string, init?: RequestInit) => {
    if (url === root && init?.method === "POST") return Promise.resolve(prepare(new Headers(init.headers).get("X-Planner-Export-Key")));
    if (url === root) return Promise.resolve(lookup());
    if (init?.method === "DELETE") return Promise.resolve(discard(url));
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  return { lookup, prepare, discard, fetch, setLatest: (job: ExportJob) => { latest = job; } };
}

afterEach(() => vi.unstubAllGlobals());

it("prepares in background, polls the active job, and resumes the stored backup with a native download on reopen", async () => {
  const workspace = registerWorkspace(null);
  const user = userEvent.setup();
  const open = renderWithProviders(<NativeExport />);
  expect(screen.getByText(copy.checking)).toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: copy.prepare }));
  expect(await screen.findByText(copy.state.queued)).toBeInTheDocument();
  expect(workspace.prepare).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/^[\da-f]{8}-[\da-f]{4}-4[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/));
  expect(screen.queryByRole("link", { name: copy.download })).toBeNull();
  workspace.setLatest(running);
  expect(await screen.findByText(copy.state.running, undefined, { timeout: 3500 })).toBeVisible();
  expect(screen.getByText(copy.records)).toBeVisible();

  workspace.setLatest(ready);
  open.unmount();
  renderWithProviders(<NativeExport />);
  expect(await screen.findByText(copy.state.ready)).toBeVisible();
  expect(screen.getByText(copy.expires)).toBeVisible();
  expect(screen.getByRole("link", { name: copy.download })).toHaveAttribute("href", `${root}/${ready.id}/download`);
  expect(screen.getByRole("link", { name: copy.download })).toHaveAttribute("download");
  expect(workspace.fetch.mock.calls.map(([url]) => url)).not.toContain(`${root}/${ready.id}/download`);
  expect(workspace.prepare).toHaveBeenCalledTimes(1);

  await user.click(screen.getByRole("button", { name: copy.discard }));
  expect(await screen.findByText(copy.state.canceled)).toBeVisible();
  expect(workspace.discard).toHaveBeenCalledExactlyOnceWith(`${root}/${ready.id}`);
  expect(screen.queryByRole("link", { name: copy.download })).toBeNull();
});

it("can cancel a running backup recovered after reopening", async () => {
  const workspace = registerWorkspace(running);
  renderWithProviders(<NativeExport />);
  await userEvent.setup().click(await screen.findByRole("button", { name: copy.cancel }));
  expect(await screen.findByText(copy.state.canceled)).toBeVisible();
  expect(workspace.discard).toHaveBeenCalledExactlyOnceWith(`${root}/${running.id}`);
  expect(screen.getByRole("button", { name: copy.prepare })).toBeEnabled();
});

it("recovers a failed status lookup and retries an uncertain start with the same command key", async () => {
  const workspace = registerWorkspace(null);
  workspace.lookup.mockImplementationOnce(fetchFailure);
  workspace.prepare.mockImplementationOnce(fetchFailure);
  const user = userEvent.setup();
  renderWithProviders(<NativeExport />);
  expect(await screen.findByRole("alert")).toHaveTextContent(copy.statusError);
  expect(screen.queryByRole("button", { name: copy.prepare })).toBeNull();
  await user.click(screen.getByRole("button", { name: copy.retryStatus }));
  await user.click(await screen.findByRole("button", { name: copy.prepare }));
  expect(await screen.findByRole("alert")).toHaveTextContent(copy.commandError);
  await user.click(screen.getByRole("button", { name: copy.prepare }));
  expect(await screen.findByText(copy.state.queued)).toBeVisible();
  expect(workspace.prepare.mock.calls).toHaveLength(2);
  expect(workspace.prepare.mock.calls[1]).toEqual(workspace.prepare.mock.calls[0]);
});

it("allows a new attempt after a failed job and withholds the download from expired jobs", async () => {
  const workspace = registerWorkspace(failed);
  const open = renderWithProviders(<NativeExport />);
  expect(await screen.findByText(copy.state.failed)).toBeVisible();
  expect(screen.getByRole("button", { name: copy.prepare })).toBeEnabled();
  expect(screen.queryByRole("link", { name: copy.download })).toBeNull();

  workspace.setLatest({ ...ready, expires_at: "2020-05-18T19:00:00Z" });
  open.unmount();
  renderWithProviders(<NativeExport />);
  expect(await screen.findByText(copy.expired)).toBeVisible();
  expect(screen.queryByRole("link", { name: copy.download })).toBeNull();
  expect(screen.getByRole("button", { name: copy.prepare })).toBeEnabled();
});

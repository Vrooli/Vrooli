import { Settings } from "./index";
import { respondToRequests } from "../fetchFixture";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import {
  act,
  cleanup,
  fireEvent,
  screen,
  waitFor,
} from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import Compute from "./Compute";

const inventoryError = "No local inventory";
const issue = "Insufficient GPU memory";
const os = "Linux";
const gpuName = "Remote GPU";
const c = en.studioSettings;
type PanelProps = {
  children: ReactNode;
  startWith: unknown[];
  go: (target: Record<string, string>) => void;
};
const panels = vi.hoisted(() => ({
  open: vi.fn(),
  provider: vi.fn(),
  retry: vi.fn(),
  offers: vi.fn(),
  computers: vi.fn(),
  tasks: vi.fn(),
  ended: vi.fn(),
}));

// The shared panel owns the modal and rental RPCs. Exercise Studio's actual
// inventory queries and callbacks without opening another application.
vi.mock("@vrooli/compute-ui", () => ({
  createComputeClients: () => ({}),
  createDoor: () => ({}),
  ComputeProvider: (props: PanelProps) => {
    panels.provider(props);
    return props.children;
  },
  useCompute: () => ({
    open: panels.open,
    f: { span: (ms: number) => String(ms / 3600000) },
  }),
  useComputers: panels.computers,
  useTasks: panels.tasks,
  useEnded: panels.ended,
  useOffers: () => ({ data: { offers: [] }, refetch: panels.offers }),
  useReview: () => ({}),
}));

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
function mount(url: string) {
  const host = {
    ready: false,
    ramGiB: 32,
    diskGiB: 180,
    vramGiB: 0,
    issues: [issue],
  };
  let first = true;
  respondToRequests((input) => {
    if (input.includes("/settings/integration")) return Response.json({ url });
    if (first) {
      first = false;
      return Response.json(host);
    }
    return Response.json({ ...host, issues: [], vramGiB: 24, ready: true });
  });
  renderWithProviders(
    <MemoryRouter
      initialEntries={["/settings/compute#activity"]}
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
    >
      <Compute />
    </MemoryRouter>,
    { withoutRouter: true },
  );
}
beforeEach(async () => {
  await setLocale("en");
  panels.computers.mockReturnValue({
    data: {
      computers: [
        {
          id: "a",
          name: "Desk",
          thisComputer: true,
          hardware: { os: os },
        },
        { id: "b", name: "Studio PC", hardware: { gpuName: gpuName } },
      ],
    },
  });
  panels.tasks.mockReturnValue({
    data: {
      tasks: [
        {
          id: "t1",
          spec: { title: "Rebuild corpus" },
          computerName: "Studio PC",
        },
      ],
    },
  });
  panels.ended.mockReturnValue({
    data: {
      receipts: [
        { rentalId: "r1", computerName: "Worker", providerName: "Pool" },
      ],
    },
  });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

it("refreshes local readiness and routes pairing, planning, tasks and receipts to their owners", async () => {
  const opened = vi.spyOn(window, "open").mockReturnValue(null);
  mount("https://machines.example/");
  await screen.findByText(issue);
  expect(screen.getByText(c.needsAttention)).toBeVisible();
  expect(screen.getByText(gpuName)).toBeVisible();
  expect(screen.getByText(os)).toBeVisible();
  expect(screen.getByText(c.local)).toBeVisible();
  expect(screen.getByText(c.paired)).toBeVisible();
  click(c.checkAgain);
  await screen.findByText(c.readyForPlanning);
  expect(screen.getByText(/24.0 GiB/)).toBeVisible();
  expect(screen.queryByText(issue)).toBeNull();
  click(c.pairComputer);
  click(c.ownerSignIn);
  click(c.activity);
  fireEvent.click(screen.getAllByRole("button", { name: c.inspect })[1]!);
  click(c.explorePlans);
  click(c.details);
  click(c.receipt);
  expect(panels.open.mock.calls.map(([arg]) => arg)).toEqual([
    { kind: "connect" },
    { kind: "sign-in", reason: "see" },
    { kind: "activity" },
    { kind: "peek", computerId: "b" },
    { kind: "plan" },
    { kind: "task", id: "t1" },
    { kind: "receipt", rentalId: "r1" },
  ]);
  const owner = panels.provider.mock.lastCall?.[0] as PanelProps;
  expect(owner.startWith).toEqual([{ kind: "activity" }]);
  owner.go({ to: "computer", id: "room/a" });
  owner.go({ to: "costs" });
  owner.go({ to: "url", href: "https://billing.example/help" });
  owner.go({ to: "url", href: "file:///tmp/readme" });
  expect(opened.mock.calls).toEqual([
    ["https://machines.example/computers/room%2Fa", "_blank", "noopener"],
    ["https://machines.example/costs", "_blank", "noopener"],
    ["https://billing.example/help", "_blank", "noopener"],
  ]);
  expect(
    screen.getByText(c.credits, { exact: false }).closest("a"),
  ).toHaveAttribute("href", "/settings/credits");
  expect(screen.queryByLabelText(c.destination)).toBeNull();
  fireEvent.click(screen.getByText(c.checkRental));
  expect(await screen.findByLabelText(c.destination)).toBeDisabled();
  click(c.retry);
  expect(panels.offers).toHaveBeenCalledOnce();
});

it("keeps stale machine information and an unavailable manager from looking like an empty inventory", async () => {
  panels.computers.mockReturnValue({
    error: Error("Offline"),
    refetch: panels.retry,
  });
  panels.ended.mockReturnValue({ error: Error("Offline") });
  panels.tasks.mockReturnValue({ error: Error("Offline") });
  const opened = vi.spyOn(window, "open").mockReturnValue(null);
  mount("");
  await screen.findByText(issue);
  expect(screen.getByText(c.receiptsUnavailable)).toBeVisible();
  expect(screen.getByText(c.systemMonitorCouldNotLoadTasks)).toBeVisible();
  click(c.retry);
  expect(panels.retry).toHaveBeenCalledOnce();
  act(() => {
    (panels.provider.mock.lastCall?.[0] as PanelProps).go({ to: "home" });
  });
  expect(await screen.findByText(c.computeManagerIsUnavailable)).toBeVisible();
  expect(opened).not.toHaveBeenCalled();
});

it("distinguishes an empty task and rental history from a failed host check", async () => {
  panels.tasks.mockReturnValue({ data: { tasks: [] } });
  panels.ended.mockReturnValue({ data: { receipts: [] } });
  panels.computers.mockReturnValue({ isPending: true });
  respondToRequests(() =>
    Response.json({ error: inventoryError }, { status: 503 }),
  );
  renderWithProviders(<Compute />);
  expect(await screen.findByText(inventoryError)).toBeVisible();
  expect(screen.getByText(c.lookingForComputers)).toBeVisible();
  expect(screen.getByText(c.noUpcomingTasks)).toBeVisible();
  expect(screen.getByText(c.noCompletedRentals)).toBeVisible();
  await waitFor(() =>
    expect(screen.getByRole("button", { name: c.checkAgain })).toBeEnabled(),
  );
});

it("opens paired computers from the legacy computers bookmark", async () => {
  respondToRequests(() => Response.json({ ready: true, issues: [] }));
  renderWithProviders(
    <MemoryRouter
      initialEntries={["/settings/computers"]}
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
    >
      <Settings />
    </MemoryRouter>,
    { withoutRouter: true },
  );
  expect(await screen.findByText(gpuName)).toBeVisible();
  expect(screen.getByLabelText(c.settingsSection)).toHaveValue("compute");
});

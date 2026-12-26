import { RepairDecision } from "./repairDecision";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, it, expect, vi } from "vitest";
import { request } from "./shops";
import { useShopperWalk } from "./useShopperWalk";
import { ShopperWalk } from "./ShopperWalk";

vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function show(digest?: string) {
  function Visit() {
    const visit = useShopperWalk({
      app: "hidden-app",
      shop: { id: "website", state: "working", version: "1", digest },
    });
    return <ShopperWalk visit={visit} />;
  }
  renderWithProviders(<Visit />);
}

it("waits for a file before querying evidence", () => {
  show();
  expect(request).not.toHaveBeenCalled();
  expect(screen.getAllByText("Not checked")).toHaveLength(6);
});

it("shows what stopped the shopper and never calls missing steps passed", async () => {
  vi.mocked(request).mockResolvedValue({
    disposition: "failed",
    walk: { destinations: ["tracker.invalid"] },
    steps: [
      { id: "finds", decision: { verdict: "got_through" } },
      {
        id: "gets",
        decision: { verdict: "turned_back", reason: "Wrong file" },
      },
    ],
  });
  show("sha256:123");
  expect(await screen.findByText("Wrong file")).toBeTruthy();
  expect(request).toHaveBeenCalledWith(
    "shopper/walk?app=hidden-app&shop=website&platform=linux&version=1&digest=sha256%3A123&include=pictures",
  );
  expect(screen.getAllByText("Got through")).toHaveLength(1);
  expect(screen.getAllByText("Not checked")).toHaveLength(4);
  expect(screen.getByText("tracker.invalid")).toBeTruthy();
});

it("offers a retry when the evidence service is unavailable", async () => {
  vi.mocked(request).mockRejectedValue(new Error("offline"));
  show("sha256:123");
  expect(await screen.findByText("Try again")).toBeTruthy();
  expect(screen.queryByText("Got through")).toBeNull();
});

it("shows only redacted capture references for the selected step", async () => {
  vi.mocked(request).mockResolvedValue({
    steps: [
      {
        id: "opens",
        decision: { verdict: "turned_back", reason: "Warning" },
        evidence: [
          {
            id: "a",
            uri: "device-control://visible",
            redacted: true,
            checksum: "123",
          },
          {
            id: "b",
            uri: "device-control://private",
            redacted: false,
            checksum: "456",
          },
        ],
      },
    ],
  });
  show("sha256:abc");
  const button = await screen.findByRole("button", {
    name: "Opens it. Warning",
  });
  const dialog = document.querySelector("dialog");
  if (!dialog) throw new Error("No evidence dialog");
  dialog.showModal = () => dialog.setAttribute("open", "");
  fireEvent.click(button);
  expect(screen.getByRole("dialog")).toHaveTextContent(
    "device-control://visible",
  );
  expect(screen.getByRole("dialog")).not.toHaveTextContent("private");
});

it("renders only verified PNGs from the opened app, never another step or an external address", async () => {
  const png = "data:image/png;base64,AAAA";
  vi.mocked(request).mockResolvedValue({
    steps: [
      {
        id: "opens",
        decision: { verdict: "got_through" },
        evidence: [
          { id: "visible", redacted: true, checksum: "abc" },
          { id: "secret", redacted: false, checksum: "xyz" },
          { id: "remote", redacted: true, checksum: "def" },
        ],
      },
    ],
    pictures: [
      { capture_id: "visible", png },
      { capture_id: "secret", png },
      { capture_id: "remote", png: "https://example.org/frame.png" },
      { capture_id: "checkout", png },
    ],
  });
  show("sha256:abc");
  const button = await screen.findByRole("button", {
    name: "Opens it. Got through",
  });
  expect(button.querySelector("img")).toHaveAttribute("src", png);
  const dialog = document.querySelector("dialog");
  if (!dialog) throw new Error("Missing evidence dialog");
  dialog.showModal = () => dialog.setAttribute("open", "");
  fireEvent.click(button);
  expect(
    screen.getByRole("img", { name: "Redacted app capture" }),
  ).toHaveAttribute("src", png);
  expect(screen.queryByRole("button", { name: "Next picture" })).toBeNull();
  expect(screen.queryByText("After")).toBeNull();
  fireEvent.click(screen.getByText("Actual size"));
  expect(screen.getByText("Fit picture")).toBeVisible();
});

it("does not infer a leak from download and order totals", async () => {
  vi.mocked(request).mockResolvedValue({
    month: new Date().toISOString().slice(0, 7),
    sales: [{ app: "hidden-app", orders: 2 }],
    activity: [{ app: "hidden-app", downloads: 80, updates: 5 }],
  });
  function Visit() {
    const visit = useShopperWalk({
      app: "hidden-app",
      shop: { id: "website", state: "open" },
    });
    return <ShopperWalk visit={visit} />;
  }
  renderWithProviders(<Visit />);
  expect(await screen.findByText("80")).toBeVisible();
  expect(screen.getAllByText("Not counted")).toHaveLength(4);
  expect(screen.queryByLabelText("Website checkout results")).toBeNull();
});

const repair = { step: "gets", attempt: 1 };
async function inspectFailure(options = {}) {
  vi.mocked(request).mockResolvedValueOnce({
    walk: { id: "walk-7" },
    repair: { ...repair, ...options },
    steps: [
      {
        id: "gets",
        decision: { verdict: "turned_back", reason: "Wrong file" },
      },
    ],
  });
  show("sha256:abc");
  const dialog = document.querySelector("dialog");
  if (!dialog) throw new Error("Missing evidence dialog");
  dialog.showModal = () => dialog.setAttribute("open", "");
  fireEvent.click(
    await screen.findByRole("button", { name: "Gets it. Wrong file" }),
  );
}

it("retries preparation with only the same walk ID and stops at one task", async () => {
  await inspectFailure();
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ ...repair, task_id: "task-9" });
  fireEvent.click(screen.getByText("Fix this"));
  fireEvent.click(await screen.findByText("Try again"));
  expect(await screen.findByText("task-9")).toBeVisible();
  expect(screen.queryByText("Fix this")).toBeNull();
  expect(vi.mocked(request).mock.calls.slice(1)).toEqual([
    ["shopper/repair", { walk_id: "walk-7" }],
    ["shopper/repair", { walk_id: "walk-7" }],
  ]);
});

it.each([
  [{ task_id: "task-7" }, /task-7/],
  [{ exhausted: true }, /All three repair attempts/],
  [{ step: "opens" }, /Wrong file/],
] as const)(
  "withholds duplicate or ineligible repairs for %o",
  async (options, text) => {
    await inspectFailure(options);
    expect(screen.getByRole("dialog")).toHaveTextContent(text);
    expect(screen.queryByText("Fix this")).toBeNull();
    expect(request).toHaveBeenCalledTimes(1);
  },
);

it.each([
  ["repair_approval_pending", /needs your approval/],
  ["repair_refused", /declined the task/],
] as const)(
  "reports the owner decision %s without automatic retries",
  async (code, text) => {
    await inspectFailure();
    vi.mocked(request).mockRejectedValueOnce(new RepairDecision(code));
    fireEvent.click(screen.getByText("Fix this"));
    expect(await screen.findByRole("alert")).toHaveTextContent(text);
    expect(screen.queryByText(/No run started/)).toBeNull();
    expect(
      vi
        .mocked(request)
        .mock.calls.filter(([path]) => path === "shopper/repair"),
    ).toHaveLength(1);
  },
);

it.each(["", "shop.invalid"])(
  "flags incomplete logs even when filtering removes every address (%s)",
  async (host) => {
    vi.mocked(request).mockResolvedValue({
      disposition: "unavailable",
      walk: { destinations_incomplete: true, destinations: host ? [host] : [] },
    });
    show("sha256:123");
    expect(
      await screen.findByText(/Some addresses couldn’t be verified/),
    ).toBeVisible();
    expect(screen.queryByText("Addresses contacted")).toBeNull();
    expect(Boolean(screen.queryByText("Verified addresses only"))).toBe(
      Boolean(host),
    );
  },
);

it("rechecks a repair lookup without preparing another task", async () => {
  const failed = {
    walk: { id: "walk-7" },
    steps: [
      {
        id: "gets",
        decision: { verdict: "turned_back", reason: "Wrong file" },
      },
    ],
  };
  vi.mocked(request)
    .mockResolvedValueOnce({ ...failed, repair_error: true })
    .mockResolvedValueOnce({
      ...failed,
      repair: { ...repair, task_id: "existing-task" },
    });
  show("sha256:abc");
  const dialog = document.querySelector("dialog");
  if (!dialog) throw new Error("Missing evidence dialog");
  dialog.showModal = () => dialog.setAttribute("open", "");
  fireEvent.click(
    await screen.findByRole("button", { name: "Gets it. Wrong file" }),
  );
  fireEvent.click(screen.getByText("Check repair status"));
  expect(await screen.findByText("existing-task")).toBeVisible();
  expect(screen.queryByText("Check repair status")).toBeNull();
  expect(
    vi.mocked(request).mock.calls.map(([path]) => path.split("?")[0]),
  ).toEqual(["shopper/walk", "shopper/walk"]);
});

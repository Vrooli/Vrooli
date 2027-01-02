import { Suspense, useRef } from "react";
import { useLocation } from "react-router-dom";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Workspace } from "./App";
// Load the real route modules during collection. On a cold Vite worker the
// transform can otherwise consume the whole navigation assertion deadline.
import "./nashira/ShopPage";
import "./nashira/PlayPage";
import "./nashira/DeviceCheck";
import { listProfiles } from "./api/profiles";
import { readShops, request, type Shop } from "./nashira/shops";

vi.mock("./api/profiles", async (original) => ({
  ...(await original<typeof import("./api/profiles")>()),
  listProfiles: vi.fn(),
}));
vi.mock("./nashira/shops", async (original) => ({
  ...(await original<typeof import("./nashira/shops")>()),
  readShops: vi.fn(),
  request: vi.fn(),
}));

const profile = {
  id: "vega/desktop",
  scenario: "system-monitor",
  name: "Vega",
  tiers: [2],
  version: 4,
};
const scope = { app: profile.scenario, profile: profile.id };
const store: Shop = {
  id: "play",
  name: "Google Play",
  profile: profile.id,
  building: "awning",
  state: "none",
  actions: [],
  parts: [],
  reviewer: "Google",
  papers: [],
  accepts: ["android"],
  fee: "",
  checked_on: "2026-10-01",
  stop: "Pause",
  back: "Restore",
  review_time: "Varies",
  small_start: "Testers",
  store_page: {
    revision: 6,
    fields: [{ label: "App name", value: "Vega Monitor" }],
    answers: [{ label: "Device data", value: "No" }],
  },
};
const blockedTrial = {
  state: "stopped",
  stop_cause: "launch_timeout",
  version: "1.4.0",
  stable_version: "1.3.0",
  failed: 2,
  admitted: 3,
  opened: 1,
};

// Exercise the actual source screen and its router. Capture the first handoff
// without mounting the destination or starting its network requests.
function Source() {
  const point = useLocation();
  const start = useRef(point.key);
  return point.key === start.current ? (
    <Workspace />
  ) : (
    <output data-testid="handoff">{point.search}</output>
  );
}
function open(query: Record<string, string>, shop: Shop = store) {
  vi.mocked(readShops).mockResolvedValue({
    shops: [shop],
    apps: [{ id: profile.scenario, name: profile.name, description: "Monitoring" }],
  });
  renderWithProviders(
    <Suspense fallback={<p>Loading</p>}>
      <Source />
    </Suspense>,
    { route: "/?" + new URLSearchParams({ ...scope, ...query }).toString() },
  );
}
async function follow(label: string | RegExp) {
  const button = await screen.findByRole("button", { name: label }, { timeout: 3500 });
  fireEvent.click(button);
  const output = await screen.findByTestId("handoff");
  return Object.fromEntries(new URLSearchParams(output.textContent ?? ""));
}
beforeEach(() => {
  vi.mocked(listProfiles).mockResolvedValue([profile]);
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === "office") return { seller: { kind: "me" }, papers: [] };
    if (path.includes("/trial?")) return blockedTrial;
    if (path.startsWith("business/money")) return { sales: [] };
    if (path.startsWith("shopper/walk")) return { disposition: "unknown" };
    return [];
  });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  vi.unstubAllGlobals();
});

it("offers a safe exit for a stale app/profile pair without loading another app’s delivery controls", async () => {
  open({ page: "cloud", app: "web-console" });
  expect(await screen.findByText("Deployment unavailable")).toBeVisible();
  expect(await follow("Choose a deployment")).toEqual({ page: "deploy" });
  expect(request).not.toHaveBeenCalled();
});
it("returns an incompatible cloud link to the app’s deployment picker", async () => {
  open({ page: "cloud" });
  expect(await screen.findByText("Choose another destination")).toBeVisible();
  expect(await follow("Deployment options")).toEqual({ page: "deploy", pick: scope.app });
});
it("returns to the app’s delivery options from its saved checks", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => Response.json({ reviews: [] })),
  );
  open({ page: "checks" });
  await screen.findByText("No build has been reviewed yet", {}, { timeout: 3500 });
  expect(await follow("Deployments")).toEqual({ page: "deploy", pick: scope.app });
});
it("retains both identities on the way to the Google Play page", async () => {
  open({ page: "street", shop: "play" });
  expect(await follow("Prepare Google Play page")).toEqual({
    ...scope,
    page: "street",
    shop: "play",
    part: "store-page",
  });
});
it.each([
  ["Back to Google Play", { page: "street", shop: "play" }],
  ["Edit listing", { page: "listing" }],
] as const)("keeps the Google Play profile through %s", async (label, next) => {
  open({ page: "street", shop: "play", part: "store-page" });
  expect(await screen.findByText("Vega Monitor", {}, { timeout: 3500 })).toBeVisible();
  expect(await follow(label)).toEqual({ ...scope, ...next });
});
it("returns a device reviewer to the original store when the shared check is gone", async () => {
  open({ page: "device-check", shop: "play", check: "expired" });
  await screen.findByText(/This check is unavailable/, {}, { timeout: 3500 });
  expect(await follow(/Back to shop/)).toEqual({
    ...scope,
    page: "street",
    shop: "play",
  });
});
it("scopes the opening checklist to the store", async () => {
  open({ page: "street", shop: "play" });
  expect(await follow("See the opening checklist")).toEqual({
    ...scope,
    page: "street",
    shop: "play",
    part: "preparation",
  });
});
it.each([
  [
    { office_id: "paper:bank" },
    "Review Verify bank",
    { page: "turn", shop: "play", paper: "bank" },
  ],
  [{ field: "pictures" }, "Review listing", { page: "listing", part: "pictures" }],
  [
    { question_id: "device-data" },
    "Review listing",
    { page: "listing", part: "answers" },
  ],
] as const)(
  "routes each outstanding checklist task to its source (%s)",
  async (input, button, next) => {
    const task = {
      who: "you",
      minutes: 5,
      proof: "",
      what: "Verify bank",
      waits_for: "",
      ...input,
    };
    open(
      { page: "street", shop: "play", part: "preparation" },
      { ...store, parts: [task] },
    );
    expect(await follow(button)).toEqual({ ...scope, ...next });
  },
);
it("keeps a stopped Linux rollout attached to its website profile when going to version history", async () => {
  open(
    { page: "street", shop: "website" },
    {
      ...store,
      name: "Website",
      id: "website",
      trial_profile: profile.id,
      state: "ready",
      store_page: undefined,
    },
  );
  expect(
    await screen.findByText("1.4.0 stopped itself", {}, { timeout: 3500 }),
  ).toBeVisible();
  expect(screen.getByText(/Stable version · 1.3.0/)).toBeVisible();
  expect(await follow("Review versions")).toEqual({ ...scope, page: "versions" });
});
it("sends a changed store question to the affected app’s answers", async () => {
  open(
    { page: "street" },
    {
      ...store,
      changes: [
        {
          shop: "play",
          source: "android",
          from: "2026-08-23",
          due: "2026-08-30",
          questions: { tracking: "Tracking?", location: "Location?" },
        },
      ],
    },
  );
  expect(await screen.findByText(/Google Play · 2 new questions/)).toBeVisible();
  expect(await follow("Read them")).toMatchObject({
    app: scope.app,
    page: "listing",
    part: "answers",
  });
});
it("offers a direct return to testing when yesterday’s Play roster is stale", async () => {
  open(
    { page: "street" },
    {
      ...store,
      opening: {
        days: 10,
        date: "2026-05-06",
        steps: [],
        play: {
          people: 11,
          minimum: 12,
          checked: "2026-04-25",
          today: "2026-04-26",
          required: true,
          pending: true,
          since: "2026-04-20",
          access: false,
          duration: 14,
          day: 5,
          reason: "One more tester needed",
        },
      },
    },
  );
  expect(await screen.findByText(/One more tester needed/)).toBeVisible();
  expect(await follow("Review")).toEqual({ ...scope, page: "street", shop: "play" });
});
it("shows only the selected app’s unanswered messages and carries its profile to People", async () => {
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === "office") return { seller: { kind: "me" }, papers: [] };
    if (path === "business/people/pending")
      return [
        { app: scope.app, count: 1, refusals: 1 },
        { app: "foreign", count: 3 },
      ];
    return [];
  });
  open({ page: "street" });
  await screen.findByText(/One message needs an answer/);
  expect(screen.queryByText(/3 messages/)).toBeNull();
  expect(await follow("Read messages")).toEqual({ ...scope, page: "people" });
});

it("keeps task details out of a copied agent link even when profiles are unavailable", async () => {
  vi.mocked(listProfiles).mockRejectedValue(new Error("Profile directory offline"));
  open({ page: "agent", profile: "", subject: "untrusted", issues: "untrusted" });
  expect(await screen.findByRole("heading", { name: "Choose a task" })).toBeVisible();
  expect(screen.queryByText("untrusted")).toBeNull();
  expect(await follow("Choose a deployment")).toEqual({ page: "deploy" });
});

it("recovers from a cloud profile on a store link without creating another profile", async () => {
  vi.mocked(listProfiles).mockResolvedValue([{ ...profile, tiers: [4] }]);
  open({ page: "stores", shop: "mac" });
  expect(await follow("Choose a desktop setup")).toEqual({
    page: "stores", shop: "mac", app: profile.scenario,
  });
});

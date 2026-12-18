import { act, cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { BrowserbaseSettings } from "../pages/BrowserbaseSettings";
import type { Inventory } from "../api/surfaces";
import { scenarioOrigin } from "../api/scenarioOrigin";
import { setOperatorScope } from "../app/operator";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { CapacityOffers } from "./Capacity";
import { Compute } from "./Compute";

const offer = {
  provider: "provider",
  name: "Server Co",
  size: "xs",
  label: "Small",
  regions: ["east", "west"],
  cpus: 2,
  memory_gb: 4,
  slots: 1,
  seconds: 45,
  lease_seconds: 3600,
  review_path: "/request#job?cpuMillis=2000&memoryMib=3072&minutes=60",
};

function fixture() {
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, init?: RequestInit) => {
      const { pathname, search } = new URL(address, location.origin);
      if (init?.method && init.method !== "GET") throw new Error("Unexpected write");
      calls.push(pathname + search);
      const json = (data: unknown) =>
        Promise.resolve(Response.json(data, { headers: { "X-Surface-Scope": "fixture" } }));
      if (pathname.endsWith("/compute"))
        return json({
          manager_url: "http://localhost:22991",
          online: true,
          offers: [offer],
          can_quote: true,
        });
      if (pathname.endsWith("/compute/price"))
        return json({
          estimate: { currency: "USD", monthly_minor: 550, tax: "pre-tax" },
          expires: new Date(Date.now() + 60_000).toISOString(),
          within_cap: false,
          cap_minor: 500,
        });
      return json({ surfaces: [], browserbase: { ready: false } });
    }),
  );
  return calls;
}

beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  act(() => setOperatorScope(null));
  vi.unstubAllGlobals();
});

it("keeps paid options out of irrelevant device types and links to the right review", async () => {
  const calls = fixture();
  const view = renderWithProviders(<CapacityOffers kind="tv" />);
  expect(calls).toHaveLength(0);
  view.rerender(<CapacityOffers kind="browser" />);
  expect(await screen.findByRole("link", { name: /Cloud browser/ })).toHaveAttribute(
    "href",
    "/settings?section=compute&use=browserbase",
  );
  expect(await screen.findByRole("link", { name: /website checks/ })).toHaveAttribute(
    "href",
    "/settings?section=compute&use=checks&host=provider%2Fxs",
  );
  expect(calls.some((path) => path.includes("/price") || path.includes("manage=1"))).toBe(false);
});

it("checks an estimate only on request and drops it when the location changes", async () => {
  const calls = fixture();
  const user = userEvent.setup();
  renderWithProviders(<Compute />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.capacity.checks) }));
  const review = await screen.findByRole("link", { name: /Review in Compute Manager/ });
  expect(review).toHaveAttribute("href", "http://localhost:22991" + offer.review_path);
  expect(calls.some((path) => path.includes("/price"))).toBe(false);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.capacity.checkPrice) }));
  expect(await screen.findByText(i18n.t(strings.capacity.high))).toBeVisible();
  expect(screen.getByText("$5.50")).toBeVisible();
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.capacity.region)), "west");
  expect(screen.queryByText("$5.50")).toBeNull();
  expect(calls.filter((path) => path.includes("/price"))).toEqual([
    "/api/v1/surfaces/compute/price?provider=provider&size=xs&region=east",
  ]);
});

it("rejects unrelated origins and credentials before linking to a sibling", () => {
  for (const origin of [
    "https://example.com",
    "http://localhost:23910?key=private",
    "http://other@localhost:23910",
    "http://localhost:23910/setup",
    location.origin,
  ])
    expect(scenarioOrigin(origin, "compute-manager")).toBeUndefined();
});

it("requires a fresh confirmation to release just one hosted browser", async () => {
  const user = userEvent.setup();
  const close = vi
    .fn()
    .mockResolvedValue(new Response(null, { status: 204, headers: { "X-Surface-Scope": "fixture" } }));
  vi.stubGlobal("fetch", close);
  function panel(control: string) {
    const data: Inventory = {
      browser_providers: ["browserbase"],
      browserbase: { ready: true, deployment: true, approval_id: "approved-account", max_seconds: 120 },
      surfaces: [
        {
          id: "first",
          kind: "browser",
          provider: "browserbase",
          name: "Work",
          availability: "ready",
          driver: "idle",
          capabilities: ["close"],
          control_id: control,
          expires_at: new Date(Date.now() + 120000).toISOString(),
        },
      ],
    };
    return <BrowserbaseSettings inventory={data} connect={() => undefined} />;
  }
  const view = renderWithProviders(panel("old-turn"));
  const end = () => screen.getByRole("button", { name: i18n.t(strings.capacity.endSession) });
  const warning = i18n.t(strings.capacity.endOne, { name: "Work" });
  await user.click(end());
  expect(screen.getByText(warning)).toBeVisible();
  view.rerender(panel("new-turn"));
  expect(screen.queryByText(warning)).toBeNull();
  await user.click(end());
  await user.click(screen.getByRole("button", { name: i18n.t(strings.common.cancel) }));
  expect(close).not.toHaveBeenCalled();
  await user.click(end());
  await user.click(end());
  expect(await screen.findByText(i18n.t(strings.capacity.releaseRequested))).toBeVisible();
  expect(close).toHaveBeenCalledTimes(1);
  expect(close).toHaveBeenCalledWith(
    expect.stringMatching(/\/surfaces\/first\/close$/),
    expect.objectContaining({
      method: "POST",
      body: JSON.stringify({ approval_id: "approved-account", control_id: "new-turn" }),
    }),
  );
});

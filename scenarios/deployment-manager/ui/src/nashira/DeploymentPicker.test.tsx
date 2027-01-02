import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { useLocation } from "react-router-dom";
import { Deploy } from "./Deploy";
import type { Catalog } from "./shops";
import type { DeploymentProfile } from "../api/profiles";

const web = {
  id: "web-console",
  name: "Web Console",
  brand: "Aquila",
  description: "Website",
  cloud: true,
};
const app = {
  id: "system-monitor",
  name: "Vega",
  description: "Monitor",
  plugin: true,
};
const plugin = {
  id: "vega",
  name: "Monitoring",
  scenario: app.id,
  tiers: [2],
  version: 1,
  settings: { delivery_target: "plugin" },
};
const desktop = {
  id: "desktop",
  name: "Desktop",
  scenario: app.id,
  tiers: [2],
  version: 1,
};
const catalog = { shops: [], apps: [web, app] };
const setup: unknown[] = [];
function url() {
  return Object.fromEntries(
    new URLSearchParams(screen.getByTestId("location").textContent ?? ""),
  );
}
function Route() {
  return <output data-testid="location">{useLocation().search}</output>;
}
function mount(
  route: string,
  profiles: DeploymentProfile[] = [],
  available: Catalog = catalog,
  responses: Response[] = [],
  activity: unknown[] = [[]],
) {
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    if (path.endsWith("/shops/activity"))
      return Response.json(activity.shift() ?? []);
    if (path.endsWith("/CreateProfile")) {
      setup.push(await new Response(init.body).json());
      const next = responses.shift();
      if (next) return next;
    }
    throw new Error("Unexpected owner request");
  });
  renderWithProviders(
    <>
      <Deploy profiles={profiles} catalog={available} back={vi.fn()} />
      <Route />
    </>,
    { route: "/?" + route },
  );
}
afterEach(() => {
  cleanup();
  setup.length = 0;
  vi.unstubAllGlobals();
});
const click = (name: RegExp | string) =>
  fireEvent.click(screen.getByRole("button", { name }));

it("finds eligible apps by brand, restores search after backing out and keeps saved apps out of Add", () => {
  mount("page=add", [plugin]);
  const input = screen.getByRole("searchbox");
  expect(screen.queryByText("Vega")).toBeNull();
  fireEvent.change(input, { target: { value: "missing" } });
  fireEvent.keyDown(input, { key: "Enter" });
  expect(screen.getByText(/No matching apps/)).toBeVisible();
  expect(url()).not.toHaveProperty("pick");
  click("Clear search");
  const logo = screen.getByRole("presentation");
  fireEvent.error(logo);
  expect(logo).not.toBeVisible();
  fireEvent.change(input, { target: { value: "aQuiLA" } });
  fireEvent.keyDown(input, { key: "Enter" });
  expect(
    screen.getByRole("heading", { name: "Deploy Web Console" }),
  ).toBeVisible();
  expect(screen.queryByRole("button", { name: /^Cloud/ })).toBeNull();
  click("Pick another app");
  expect(screen.getByRole("searchbox")).toHaveValue("aQuiLA");
  expect(setup).toHaveLength(0);
});

it("keeps saved deployments usable during a directory outage and routes their reviews and versions to the exact profile", () => {
  mount("page=deploy&pick=removed", [plugin], {
    shops: [],
    apps_error: "Directory offline",
  });
  expect(screen.getByText("Directory offline")).toBeVisible();
  expect(screen.getByText(/isn’t in this workspace/)).toBeVisible();
  click(/Monitoring/);
  click("Readiness");
  expect(url()).toEqual({ page: "checks", profile: "vega", app: app.id });
  expect(setup).toHaveLength(0);
});

it("opens the product routes without creating a server or a download profile", () => {
  mount("page=deploy");
  click(/^Web Console/);
  expect(url()).toEqual({ page: "prepare", app: web.id });
  expect(setup).toHaveLength(0);
});
it.each([
  [/^Landing page/, { page: "website" }],
  [/Connect another website/, { page: "website", view: "setup" }],
  [/Set up stores/, { page: "stores", app: web.id }],
])("opens %s from Deploy", (name, route) => {
  mount("page=deploy");
  click(name);
  expect(url()).toEqual(route);
  expect(setup).toHaveLength(0);
});
it("retries the exact plugin setup after a lost reply", async () => {
  mount("page=deploy", [], catalog, [
    Response.json(
      { code: "unavailable", message: "Response lost" },
      { status: 503 },
    ),
    Response.json({
      profile: {
        ...plugin,
        id: "profile-system-monitor-plugin",
        scenario: app.id,
      },
    }),
  ]);
  click(/^Agent plugin/);
  expect(screen.queryByText(web.name)).toBeNull();
  click(/Vega/);
  await screen.findByText("Couldn’t open the plugin");
  click("Try again");
  await waitFor(() =>
    expect(url()).toEqual({
      page: "plugin",
      app: app.id,
      profile: "profile-system-monitor-plugin",
    }),
  );
  expect(setup).toEqual(
    Array(2).fill({ scenario: app.id, name: app.name, preset: "plugin" }),
  );
});

it("refuses another app's saved setup before routing a new plugin", async () => {
  mount("page=deploy&pick=system-monitor", [], catalog, [
    Response.json({
      profile: { ...plugin, id: "profile-other-plugin", scenario: "other" },
    }),
  ]);
  click(/^Agent plugin/);
  expect(
    await screen.findByText(/Couldn’t confirm this app’s setup/),
  ).toBeVisible();
  expect(url()).toEqual({ page: "deploy", pick: app.id });
  expect(setup).toEqual([
    { scenario: app.id, name: app.name, preset: "plugin" },
  ]);
});
it("requires an exact profile for a second plugin, preserving distinct history", () => {
  mount("page=deploy&pick=system-monitor", [
    plugin,
    { ...plugin, name: "Partner", id: "vega-external" },
  ]);
  click(/^Agent plugin.*Package/);
  click(/Partner/);
  expect(url()).toEqual({
    page: "plugin",
    app: app.id,
    profile: "vega-external",
  });
  expect(setup).toHaveLength(0);
});

it.each([
  ["Desktop.*Build", "prepare"],
  ["Choose shops", "plan"],
  ["Versions", "versions"],
])("opens the saved desktop destination from %s", (label, page) => {
  mount("page=deploy&pick=system-monitor", [desktop]);
  click(new RegExp("^" + label));
  expect(url()).toEqual({
    app: app.id,
    page,
    profile: desktop.id,
  });
  expect(setup).toEqual([]);
});

it("keeps the operator on the picker for a malformed activity report and filters foreign rows after retry", async () => {
  const work = {
    kind: "operation",
    app: app.id,
    profile: plugin.id,
    state: "running",
    release: "release",
    stage: "build_package",
    channel: "stable",
    revision: "1.0",
    updated: "2024-01-01T00:00:00Z",
  };
  mount(
    "page=directory",
    [plugin],
    catalog,
    [],
    [
      [work],
      [
        { ...work, id: "one" },
        { ...work, id: "two" },
        { ...work, id: "three" },
        { ...work, kind: "review", id: "readiness", state: "blocked" },
        { ...work, id: "wrong", app: web.id, revision: "foreign" },
      ],
    ],
  );
  expect(
    await screen.findByText("The deployment report is incomplete."),
  ).toBeVisible();
  click("Try again");
  const more = await screen.findByRole("button", { name: "1 more deployment" });
  expect(more).toHaveAttribute("aria-expanded", "false");
  expect(screen.getAllByText(/No recent update/)).toHaveLength(3);
  expect(screen.queryByText(/Readiness blocked/)).toBeNull();
  fireEvent.click(more);
  expect(more).toHaveAttribute("aria-expanded", "true");
  expect(
    screen.getByRole("link", { name: /Readiness blocked/ }),
  ).toHaveAttribute(
    "href",
    "/?app=system-monitor&profile=vega&page=checks&review=readiness",
  );
  expect(screen.queryByText(/foreign/)).toBeNull();
  click("Show less");
  expect(more).toHaveAttribute("aria-expanded", "false");
  expect(screen.getAllByRole("link")).toHaveLength(3);
});

it("names each server and opens its failed operation on the exact target", async () => {
  const profile = {
    ...desktop,
    id: "servers",
    name: "Cloud",
    scenario: web.id,
    tiers: [4],
  };
  const failures = ["east", "west"].map((deployment) => ({
    kind: "operation",
    id: "op-" + deployment,
    release: "release-" + deployment,
    app: web.id,
    profile: profile.id,
    state: "failed",
    channel: "stable",
    deployment,
    revision: "1.0",
    updated: "2026-12-01T00:00:00Z",
  }));
  mount("page=directory", [profile], catalog, [], [failures]);
  for (const item of failures) {
    const link = await screen.findByRole("link", {
      name: new RegExp("Server · " + item.deployment),
    });
    const params = new URL(
      (link as HTMLAnchorElement).href,
      "https://example.invalid",
    ).searchParams;
    expect(params.get("deployment")).toBe(item.deployment);
    expect(params.get("operation_id")).toBe(item.id);
    expect(params.get("environment")).toBe("production");
  }
});

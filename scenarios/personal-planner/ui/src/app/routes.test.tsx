/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-page tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen, within } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { AppRouter, TestAppRouter } from "./routes";

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the dashboard at /", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.today)).toBeInTheDocument();
  });

  it("renders the settings page at /settings", async () => {
    renderWithProviders(<TestAppRouter initialEntries={["/settings"]} />, { withoutRouter: true });
    expect(await screen.findByTestId(selectors.pages.settings)).toBeInTheDocument();
  });

  it("opens a source deep link under the Planner shell", async () => {
    renderWithProviders(<TestAppRouter initialEntries={["/plan/source-intents?source=agent-work&intent=fixture"]} />, { withoutRouter: true });
    expect(await screen.findByRole("link", { name: strings.sourceIntake.back })).toHaveAttribute("href", "/plan");
  });

  it("constructs the production browser router", () => {
    renderWithProviders(<AppRouter />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.today)).toBeInTheDocument();
  });

  it("keeps Today and its plan link inside the Portal gateway", () => {
    const base = "/apps/personal-planner/proxy";
    const proxyWindow = Object.assign(window, {
      __VROOLI_PROXY_INFO__: { generatedAt: "test", primary: { path: base } },
    });
    window.history.replaceState(null, "", `${base}/`);
    try {
      renderWithProviders(<AppRouter />, { withoutRouter: true });
      expect(screen.getByTestId(selectors.pages.today)).toBeInTheDocument();
      const plan = within(screen.getByRole("region", { name: "Current plan" })).getByRole("link");
      expect(plan).toHaveAttribute("href", `${base}/plan`);
    } finally {
      Reflect.deleteProperty(proxyWindow, "__VROOLI_PROXY_INFO__");
      window.history.replaceState(null, "", "/");
    }
  });
});

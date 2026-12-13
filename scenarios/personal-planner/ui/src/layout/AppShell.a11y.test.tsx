/**
 * AppShell accessibility regression test. Renders the full route table through
 * the test-only memory router so axe sees the composition the library shell
 * produces (skip link, navigation landmarks, main) on each Observatory route.
 * Feature-specific states keep their own a11y tests.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { act } from "react";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { setLocale } from "../i18n";
import { TestAppRouter } from "../app/routes";

describe("AppShell accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the shell without axe violations in English", async () => {
    const { container } = renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 200));
    });
    await expectNoA11yViolations(container);
  });

  it.each([
    ["Today", "/", selectors.pages.dashboard],
    ["Plan", "/plan", selectors.pages.plan],
    ["Goals", "/goals", selectors.pages.goals],
    ["Focus", "/focus", selectors.pages.focus],
    ["Review", "/review", selectors.pages.review],
    ["Settings", "/settings", selectors.pages.settings],
  ])("keeps the %s Observatory screen free of axe violations", async (_name, route, pageSelector) => {
    const { container } = renderWithProviders(<TestAppRouter initialEntries={[route]} />, { withoutRouter: true });
    await screen.findByTestId(pageSelector);
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 200));
    });
    await expectNoA11yViolations(container);
  });

  it("exposes one primary navigation landmark, a main region, and a skip link", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });

    expect(screen.getAllByRole("navigation", { name: "Primary navigation" })).toHaveLength(1);
    expect(screen.getByRole("main")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Skip to content" })).toBeInTheDocument();
    // The phone tab bar is a second navigation landmark that the shell hides
    // above the md breakpoint. jsdom has no viewport, so it is present in the
    // DOM but not in the accessibility tree here; its role is asserted by the
    // library's own story contract at phone width.
    expect(screen.getByTestId(selectors.layout.tabs)).toBeInTheDocument();
  });
});

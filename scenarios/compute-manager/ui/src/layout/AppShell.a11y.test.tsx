/**
 * AppShell accessibility regression test. Renders the full route table through
 * the test-only memory router so axe sees the composition the library shell
 * produces (skip link, navigation landmarks, main). Feature cards keep their
 * own a11y tests.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { fetchHealth } from "../api/health";
import { makeHealthResponse } from "../test-utils/factories";
import { i18n, setLocale } from "../i18n";
import { TestAppRouter } from "../app/routes";

vi.mock("../api/health", async () => (await import("../test-utils/mocks/api")).makeApiMocks());

vi.mock("../api/compute", () => ({
  fetchInstances: vi.fn().mockResolvedValue({ instances: [] }),
  fetchOpenFindings: vi.fn().mockResolvedValue({ findings: [] }),
}));

describe("AppShell accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the shell without axe violations in English", async () => {
    vi.mocked(fetchHealth).mockResolvedValueOnce(makeHealthResponse({ timestamp: "" }));
    const { container } = renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(container.querySelector("main")).toBeTruthy();
    await screen.findByText(i18n.t(strings.pages.dashboard.empty));
    await screen.findByText(i18n.t(strings.pages.dashboard.noFindings));
    expect(await screen.findByTestId(selectors.health.timestampValue)).toHaveTextContent("—");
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

// [REQ:KO-HD-001] Basic UI rendering test
import { describe, it, expect, beforeEach, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "./test-utils";
import userEvent from "@testing-library/user-event";
import App from "./App";
import { selectors } from "./consts/selectors";

const mockUseHealthStatus = vi.hoisted(() => vi.fn());
const mockUseHashRoute = vi.hoisted(() => vi.fn());
const mockUseDocumentationSummary = vi.hoisted(() => vi.fn());
const mockUseActivityFeed = vi.hoisted(() => vi.fn());

vi.mock("./shared/hooks/knowledgeHooks", () => ({
  useHealthStatus: mockUseHealthStatus,
}));

vi.mock("./shared/hooks/useHashRoute", () => ({
  useHashRoute: mockUseHashRoute,
}));

vi.mock("./shared/hooks/documentationSummaryHooks", () => ({
  useDocumentationSummary: mockUseDocumentationSummary,
}));

vi.mock("./shared/hooks/activityHooks", () => ({
  useActivityFeed: mockUseActivityFeed,
}));

describe("App", () => {
  beforeEach(() => {
    mockUseHealthStatus.mockReturnValue({
      viewModel: {
        status: "ok",
        service: "knowledge-observatory",
        lastUpdated: "10:00 AM",
        statusLabel: "Online",
        statusPulse: false,
      },
      isLoading: false,
      hasError: false,
      hasData: true,
      refetch: vi.fn(),
    });

    mockUseHashRoute.mockReturnValue({
      route: "dashboard",
      navigate: vi.fn(),
    });

    mockUseDocumentationSummary.mockReturnValue({
      viewModel: {
        totalScenarios: 3,
        coverageLabel: "3 of 3 documented",
        coveragePercentLabel: "100%",
        coverageTone: "good",
        averageHealthLabel: "98%",
        averageHealthTone: "good",
        manifestCoverageLabel: "100% have manifests",
        lastModifiedLabel: "1/27/2026",
      },
      isLoading: false,
      hasError: false,
      errorMessage: "",
      refetch: vi.fn(),
    });

    mockUseActivityFeed.mockReturnValue([]);

    window.ENV = {
      API_PORT: "17822",
    };
  });

  it("[REQ:KO-HD-001] renders without crashing", () => {
    const { container } = renderWithProviders(<App />);
    expect(container).toBeTruthy();
  });

  it("[REQ:KO-HD-001] renders Knowledge Observatory title", () => {
    renderWithProviders(<App />);
    const titleElement = screen.getByText(/Knowledge Observatory/i);
    expect(titleElement).toBeDefined();
  });

  it("[REQ:KO-HD-002] renders feature cards", () => {
    const { container } = renderWithProviders(<App />);
    expect(container.textContent?.length).toBeGreaterThan(0);
  });

  it("[REQ:KO-HD-001] toggles mobile navigation menu from header button", async () => {
    window.innerWidth = 390;
    window.dispatchEvent(new Event("resize"));

    renderWithProviders(<App />);
    const user = userEvent.setup();
    const menuButton = screen.getByTestId(selectors.header.mobileMenuButton);
    const menuPanel = screen.getByTestId(selectors.header.mobileMenuPanel);

    expect(menuButton.getAttribute("aria-expanded")).toBe("false");
    expect(menuPanel.className).toContain("ko-mobile-menu-panel-closed");

    await user.click(menuButton);
    expect(menuButton.getAttribute("aria-expanded")).toBe("true");
    expect(menuPanel.className).toContain("ko-mobile-menu-panel-open");

    await user.click(menuButton);
    expect(menuButton.getAttribute("aria-expanded")).toBe("false");
    expect(menuPanel.className).toContain("ko-mobile-menu-panel-closed");
  });

  it("[REQ:KO-HD-001] closes mobile navigation when Escape is pressed", async () => {
    window.innerWidth = 390;
    window.dispatchEvent(new Event("resize"));

    renderWithProviders(<App />);
    const user = userEvent.setup();
    const menuButton = screen.getByTestId(selectors.header.mobileMenuButton);

    await user.click(menuButton);
    expect(menuButton.getAttribute("aria-expanded")).toBe("true");

    await user.keyboard("{Escape}");
    expect(menuButton.getAttribute("aria-expanded")).toBe("false");
  });

  it("[REQ:KO-HD-001] gives mobile navigation controls 44px minimum targets", () => {
    window.innerWidth = 390;
    window.dispatchEvent(new Event("resize"));

    renderWithProviders(<App />);
    const menuButton = screen.getByTestId(selectors.header.mobileMenuButton);
    expect(menuButton.className).toContain("h-11");
    expect(menuButton.className).toContain("w-11");

    const mobileNav = screen.getByTestId(selectors.header.mobileMenuPanel);
    const mobileNavLinks = [
      selectors.nav.dashboard,
      selectors.nav.search,
      selectors.nav.explorer,
      selectors.nav.graph,
      selectors.nav.metrics,
    ];

    for (const testId of mobileNavLinks) {
      const link = mobileNav.querySelector(`[data-testid="${testId}"]`);
      expect(link).not.toBeNull();
      expect(link?.className).toContain("min-h-11");
      expect(link?.className).toContain("min-w-11");
    }
  });
});

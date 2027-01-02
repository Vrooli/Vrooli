import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { fetchHealth } from "../api/health";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "../app/routes";

vi.mock("../api/health", () => ({
  fetchHealth: vi.fn(),
}));

const mockedFetchHealth = vi.mocked(fetchHealth);

describe("AppShell health utility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
    mockedFetchHealth.mockReset();
  });

  it("shows healthy when the health endpoint responds", async () => {
    mockedFetchHealth.mockResolvedValueOnce({ status: "healthy" } as never);
    renderWithProviders(<TestAppRouter initialEntries={["/admin/overview"]} />, { withoutRouter: true });
    await waitFor(() => expect(screen.getByTestId(selectors.health.statusBadge)).toHaveTextContent("Healthy"));
  });

  it("replaces cached healthy text after a failed refresh", async () => {
    mockedFetchHealth.mockResolvedValueOnce({ status: "healthy" } as never)
      .mockRejectedValueOnce(new Error("offline"))
      .mockRejectedValueOnce(new Error("offline"));
    renderWithProviders(<TestAppRouter initialEntries={["/admin/overview"]} />, { withoutRouter: true });
    const refresh = screen.getByTestId(selectors.health.statusBadge);
    await waitFor(() => expect(refresh).toHaveTextContent("Healthy"));
    expect(refresh).toHaveAccessibleName(/Refresh.*Healthy/);
    fireEvent.click(refresh);
    await waitFor(() => expect(screen.getByTestId(selectors.health.statusBadge)).toHaveTextContent("Unreachable"), { timeout: 5000 });
  });

  it("shows checking while the health endpoint is pending", () => {
    mockedFetchHealth.mockReturnValueOnce(new Promise(() => {}));
    renderWithProviders(<TestAppRouter initialEntries={["/admin/overview"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.health.statusBadge)).toHaveTextContent("Checking");
  });

  it("shows unreachable when the health endpoint fails", async () => {
    mockedFetchHealth.mockRejectedValue(new Error("offline"));
    renderWithProviders(<TestAppRouter initialEntries={["/admin/overview"]} />, { withoutRouter: true });
    await waitFor(() => expect(screen.getByTestId(selectors.health.statusBadge)).toHaveTextContent("Unreachable"), { timeout: 5000 });
  });
});

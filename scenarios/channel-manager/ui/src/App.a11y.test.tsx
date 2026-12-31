import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { renderWithProviders } from "./test-utils";
import { selectors } from "./consts/selectors";
import App from "./App";
import { request } from "./v7/request";

vi.mock("./v7/request", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

it("exposes accessible campaign choices through the served app composition", async () => {
  vi.mocked(request).mockResolvedValue({ revision: 0, state: null });
  const { container } = renderWithProviders(<App />);
  await screen.findByTestId(selectors.pages.dashboard);
  expect(screen.getByRole("heading", { level: 1 })).toBeVisible();
  await expectNoA11yViolations(container);
});

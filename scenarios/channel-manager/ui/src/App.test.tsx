import { renderWithProviders } from "./test-utils";
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { selectors } from "./consts/selectors";
import App from "./App";
import { request } from "./v7/request";

vi.mock("./v7/request", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  window.history.replaceState(null, "", "/");
});

it("opens guided onboarding only after an empty workspace response", async () => {
  vi.mocked(request).mockResolvedValue({ revision: 0, state: null });
  renderWithProviders(<App />);
  expect(screen.getByRole("status")).toHaveTextContent("Loading workspace");
  expect(
    await screen.findByTestId(selectors.pages.dashboard),
  ).toBeInTheDocument();
  expect(request).toHaveBeenCalledTimes(1);
});
it("keeps a failed load separate from a first visit and retries on demand", async () => {
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce({ revision: 0, state: null });
  renderWithProviders(<App />);
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  expect(screen.queryByTestId(selectors.pages.dashboard)).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(
    await screen.findByTestId(selectors.pages.dashboard),
  ).toBeInTheDocument();
});

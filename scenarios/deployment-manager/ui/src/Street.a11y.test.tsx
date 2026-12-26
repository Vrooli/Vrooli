import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import {
  expectNoA11yViolations,
  renderWithProviders,
} from "@vrooli/api-base/testing";
import { listProfiles } from "./api/profiles";
import { readShops, WorkspaceAccessError } from "./nashira/shops";
import App from "./App";

vi.mock("./api/profiles", () => ({ listProfiles: vi.fn() }));
vi.mock("./nashira/shops", async (original) => ({
  ...(await original<typeof import("./nashira/shops")>()),
  readShops: vi.fn(),
  request: vi.fn(async () => ({ seller: { kind: "me" }, papers: [] })),
}));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("names the signed-out workspace and provides an accessible retry", async () => {
  vi.mocked(listProfiles).mockRejectedValue(new Error("Access required"));
  vi.mocked(readShops).mockRejectedValue(new WorkspaceAccessError(true, ""));
  const { container } = renderWithProviders(<App />, { withoutRouter: true });
  expect(
    await screen.findByRole("button", { name: "Check access" }),
  ).toBeEnabled();
  await expectNoA11yViolations(container);
});

it("exposes an accessible first-day street", async () => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.mocked(listProfiles).mockResolvedValue([]);
  vi.mocked(readShops).mockResolvedValue({ shops: [], apps: [] });
  const { container } = renderWithProviders(<App />, { withoutRouter: true });
  await screen.findByText("Your street is empty");
  await expectNoA11yViolations(container);
});

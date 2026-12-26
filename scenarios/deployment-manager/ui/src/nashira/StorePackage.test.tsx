import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { it, expect, vi, afterEach } from "vitest";
import { StorePackage } from "./StorePackage";
import { request } from "./shops";

vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
const receipt = {
  schema: "vrooli.desktop-package.v1",
  app: "hidden",
  shop: "win",
  version: "1.2.3",
  status: "local_only",
  file: "package.msix",
  architecture: "x64",
  bytes: 20,
  identity: "Company.App",
  sha256: "b".repeat(64),
  checks: ["pe_x64", "store_assets", "makeappx"],
  created_at: "2026-01-01T00:00:00Z",
};
function choose(data: unknown) {
  renderWithProviders(<StorePackage app="hidden" shop="win" />);
  fireEvent.change(screen.getByLabelText("Desktop package report"), {
    target: { files: [new File([JSON.stringify(data)], "receipt.json")] },
  });
}
it("shows a local preview, writes only after confirmation and refreshes", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ status: "unverified" })
    .mockResolvedValue(receipt);
  choose(receipt);
  const button = await screen.findByText("Import report");
  expect(request).toHaveBeenCalledTimes(1);
  expect(screen.getByText(receipt.sha256)).toBeTruthy();
  fireEvent.click(button);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/win/packages?app=hidden&version=1.2.3",
      receipt,
    ),
  );
  expect(await screen.findByText(/Local report/)).toBeTruthy();
});
it.each([
  { ...receipt, app: "other" },
  { ...receipt, token: "bogus" },
])("keeps unexpected files local", async (data) => {
  vi.mocked(request).mockResolvedValue({ status: "unverified" });
  choose(data);
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(screen.queryByText("Import report")).toBeNull();
  expect(request).toHaveBeenCalledTimes(1);
});

const refusal = {
  ...receipt,
  shop: "mac",
  architecture: "arm64",
  file: "main-executable",
  status: "gatekeeper_refused",
  checks: ["bundle_identity", "arm64", "developer_id", "hardened_runtime"],
};
it("distinguishes refusal after stapling from a missing notarization ticket", async () => {
  vi.mocked(request).mockResolvedValue({
    ...refusal,
    checks: [...refusal.checks, "stapled"],
  });
  renderWithProviders(<StorePackage app="hidden" shop="mac" />);
  expect(await screen.findByText(/ticket was attached/)).toBeVisible();
  expect(screen.getByText(/No ZIP was produced/)).toBeVisible();
  expect(
    screen.queryByText(/did not confirm a notarization ticket/),
  ).toBeNull();
});
it.each([
  { ...refusal, file: "package.zip" },
  { ...refusal, checks: [...refusal.checks, "gatekeeper"] },
])("rejects contradictory Mac evidence before saving", async (data) => {
  vi.mocked(request).mockResolvedValue({ status: "unverified" });
  renderWithProviders(<StorePackage app="hidden" shop="mac" />);
  fireEvent.change(screen.getByLabelText("Desktop package report"), {
    target: { files: [new File([JSON.stringify(data)], "refusal.json")] },
  });
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.queryByText("Import report")).toBeNull();
  expect(request).toHaveBeenCalledTimes(1);
});

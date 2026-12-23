import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getAppStorageCatalog, type AppStorageCatalog as Catalog } from "../api/deviceControl";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { AppStorageCatalog } from "./AppStorageCatalog";

vi.mock("../api/deviceControl", async (original) => ({
  ...(await original<typeof import("../api/deviceControl")>()),
  getAppStorageCatalog: vi.fn(),
}));

const embedded: Catalog = {
  catalog: {
    version: 1,
    applications: [
      {
        id: "google-chrome",
        names: ["Google Chrome"],
        executables: ["chrome"],
        directories: { linux: ["~/.config/google-chrome"] },
      },
    ],
  },
  source: "embedded",
  generation: 1,
  loaded_at: "2026-12-22T00:00:00Z",
};

beforeEach(async () => {
  await setLocale("en");
  vi.mocked(getAppStorageCatalog).mockResolvedValue(embedded);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

it("shows the declared catalog and refreshes live-reloaded state", async () => {
  vi.mocked(getAppStorageCatalog)
    .mockResolvedValueOnce(embedded)
    .mockResolvedValueOnce({
      ...embedded,
      source: "overlay",
      overlay_path: "/etc/device-control/storage.json",
      generation: 2,
    });
  const user = userEvent.setup();
  renderWithProviders(<AppStorageCatalog />);
  expect(await screen.findByText("google-chrome")).toBeVisible();
  expect(screen.getByText(/Google Chrome, chrome/)).toBeVisible();
  expect(screen.getByText("~/.config/google-chrome")).toBeVisible();
  expect(screen.getByText(/Source: embedded/)).toBeVisible();

  await user.click(screen.getByRole("button", { name: i18n.t(strings.checks.storageRefresh) }));
  expect(await screen.findByText(/\/etc\/device-control\/storage.json/)).toBeVisible();
  expect(screen.getByText(/generation 2/)).toBeVisible();
  expect(getAppStorageCatalog).toHaveBeenCalledTimes(2);
});

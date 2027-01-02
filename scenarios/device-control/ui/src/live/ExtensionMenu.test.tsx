import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { browserExtensions } from "../api/surfaces";
import { setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { ExtensionMenu } from "./ExtensionMenu";

vi.mock("../api/surfaces", async (original) => ({
  ...await original<object>(),
  browserExtensions: vi.fn(),
}));

afterEach(cleanup);

it("opens only connected owner interfaces outside the live browser", async () => {
  await setLocale("en");
  const user = userEvent.setup();
  const base = { permissions: [], host_permissions: [] };
  vi.mocked(browserExtensions).mockResolvedValueOnce({ extensions: [
    { ...base, id: "dc", name: "Device Control", interface_label: "Open Device Control", interface_url: "https://studio.example.test/" },
    { ...base, id: "sm", name: "Secrets Manager", interface_label: "Open vault" },
  ] });
  renderWithProviders(<ExtensionMenu />);
  await user.click(screen.getByRole("button", { name: "Extensions" }));
  const owner = await screen.findByRole("link", { name: "Open Device Control" });
  expect(owner).toHaveAttribute("href", "https://studio.example.test/");
  expect(owner).toHaveAttribute("target", "_blank");
  expect(screen.queryByRole("link", { name: "Open vault" })).toBeNull();
  expect(screen.getByText(/Tunnel Manager/)).toBeVisible();
});

it("distinguishes a confirmed empty session from the owner catalog", async () => {
  await setLocale("en");
  const user = userEvent.setup();
  vi.mocked(browserExtensions).mockResolvedValueOnce({ extensions: [
    { id: "dc", name: "Device Control", scenario: "device-control", permissions: [], host_permissions: [] },
    { id: "sm", name: "Pherkad", scenario: "secrets-manager", permissions: [], host_permissions: [] },
  ] });
  renderWithProviders(<ExtensionMenu context={{ provider: "managed", managed_extensions: {} }} />);
  await user.click(screen.getByRole("button", { name: "Extensions" }));
  expect(await screen.findAllByText("Not loaded in this browser")).toHaveLength(2);
});

it("opens installed popups independently of owner app discovery", async () => {
  await setLocale("en");
  const user = userEvent.setup();
  const session = vi.fn().mockResolvedValue({ image_base64: "YWJj", width: 200, height: 300 });
  const openPopup = vi.fn().mockResolvedValue(session);
  vi.mocked(browserExtensions).mockResolvedValueOnce({ extensions: [
    { id: "reader", name: "Reader", popup: true, permissions: [], host_permissions: [] },
  ] });
  renderWithProviders(<ExtensionMenu context={{ openPopup, managed_extensions: { reader: "1" } }} />);
  await user.click(screen.getByRole("button", { name: "Extensions" }));
  await user.click(await screen.findByRole("button", { name: "Open popup" }));
  expect(openPopup).toHaveBeenCalledWith("reader");
  expect(await screen.findByRole("img", { name: "Reader" })).toHaveAttribute("src", "data:image/png;base64,YWJj");
});

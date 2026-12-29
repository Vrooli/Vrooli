import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { fetchBrowserExtensions, type BrowserExtensionOption } from "../../api/browserExtensions";
import { chromeHosts, requestChromeReload, openChromeExtension } from "./chromeBridge";
import { ExtensionMenu } from "./ExtensionMenu";

vi.mock("./chromeBridge", () => ({ requestChromeReload: vi.fn(), openChromeExtension: vi.fn(), chromeHosts: vi.fn(async () => Response.json({ hosts: [] })) }));

vi.mock("../../api/browserExtensions", async (original) => ({
  ...await original<object>(),
  fetchBrowserExtensions: vi.fn(),
}));

afterEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
});

const vault: BrowserExtensionOption = {
  id: "glkbmfelkldgpbiogkcbagnifkiedgkb",
  name: "Vrooli Secrets Manager",
  description: "Fill approved logins, save credentials and manage your vault.",
  version: "1.0.5",
  scenario: "secrets-manager",
  permissions: ["storage"],
  host_permissions: ["https://*/*"],
  icon: "data:image/svg+xml;base64,PHN2Zy8+",
  interface_url: "https://vault.example.test/vault",
  interface_label: "Open Secrets Manager vault",
  connected: true,
  popup: true,
};

function openMenu() {
  render(<ExtensionMenu />);
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions }));
}

it("renders the catalog in a Chrome-style list and links directly to the owner through its tunnel", async () => {
  let resolveFetch!: (items: BrowserExtensionOption[]) => void;
  const pending = new Promise<BrowserExtensionOption[]>((resolve) => { resolveFetch = resolve; });
  vi.mocked(fetchBrowserExtensions).mockReturnValueOnce(pending);
  openMenu();
  expect(screen.getByRole("dialog").parentElement).toHaveClass("z-wc-menu");
  expect(screen.getByRole("status")).toHaveTextContent(strings.app.loading);

  resolveFetch([vault]);
  const row = await screen.findByRole("button", { name: /^Vrooli Secrets Manager/ });
  expect(within(row).getByText(vault.description ?? "")).toBeVisible();
  expect(row.querySelector("img")).toHaveAttribute("src", vault.icon);
  expect(fetchBrowserExtensions).toHaveBeenCalledWith(expect.any(AbortSignal));

  const link = screen.getByRole("link");
  expect(link).toHaveAttribute("href", vault.interface_url);
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  fireEvent.click(link);
  expect(document.querySelector("iframe")).toBeNull();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it("shows an empty message when no first-party extensions are published", async () => {
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([]);
  openMenu();
  expect(await screen.findByText(strings.workspaceBrowserNavigation.noExtensions)).toBeVisible();
});

it("shows disconnected extensions without opening an unavailable interface", async () => {
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([{
    ...vault,
    connected: false,
    interface_url: undefined,
  }]);
  openMenu();
  const row = await screen.findByRole("button", { name: /^Vrooli Secrets Manager/ });
  expect(row).toBeDisabled();
  expect(screen.getByText(/extensionNotConnected/)).toBeVisible();
  expect(screen.getByText(/extensionRouteHint/)).toBeVisible();
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  const trigger = screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions });
  fireEvent.click(trigger);
  fireEvent.click(trigger);
  expect(await screen.findByRole("link")).toHaveAttribute("href", vault.interface_url);
});

it("shows an alert when the extension catalog cannot be loaded", async () => {
  vi.mocked(fetchBrowserExtensions).mockRejectedValueOnce(new Error("offline"));
  openMenu();
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.workspaceBrowserNavigation.extensionUnavailable);
});

it("retries after a failed load when the menu is reopened", async () => {
  vi.mocked(fetchBrowserExtensions)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce([vault]);
  openMenu();
  expect(await screen.findByRole("alert")).toBeVisible();
  const trigger = screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions });
  fireEvent.click(trigger);
  fireEvent.click(trigger);
  expect(await screen.findByText("Vrooli Secrets Manager")).toBeVisible();
  await waitFor(() => { expect(fetchBrowserExtensions).toHaveBeenCalledTimes(2); });
});

it("opens the actual popup on the explicit connected host, independent of the owner URL", async () => {
  const browse = vi.fn();
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "pc", label: "Studio", online: true, extension_version: "1.9.25", capabilities: ["open-extension"],
      extension_inventory: [{id: vault.id, enabled: true, version: "1.2.0"}] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  vi.mocked(openChromeExtension).mockRejectedValueOnce(new Error("offline"));
  render(<ExtensionMenu onBrowseDesktops={browse} />);
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions }));
  fireEvent.click(await screen.findByRole("button", { name: /Studio · v1.2.0/ }));
  expect(openChromeExtension).toHaveBeenCalledWith("pc", vault.id);
  expect(await screen.findByRole("alert")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensionDesktop }));
  expect(browse).toHaveBeenCalledOnce();
});

it("pins an installed popup across mounts and opens it without a scenario route", async () => {
  // jsdom has no top-layer dialog implementation.
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
  const session = vi.fn().mockResolvedValue({ image_base64: "YWJj", width: 300, height: 200 });
  const openPopup = vi.fn().mockResolvedValue(session);
  vi.mocked(fetchBrowserExtensions).mockResolvedValue([{ ...vault, scenario: undefined, interface_url: undefined }]);
  const menu = <ExtensionMenu context={{ provider: "managed", managed_extensions: { [vault.id]: "1" }, openPopup }} />;
  const view = render(menu);
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions }));
  fireEvent.click(await screen.findByRole("button", { name: /extensionPin/ }));
  view.unmount();
  render(menu);
  fireEvent.click(await screen.findByRole("button", { name: vault.name }));
  expect(openPopup).toHaveBeenCalledWith(vault.id);
  expect(openChromeExtension).not.toHaveBeenCalled();
  const image = await screen.findByRole("img", { name: vault.name });
  expect(session).toHaveBeenCalledWith({ action: "popup_frame" });
  expect(image).toHaveAttribute("src", "data:image/png;base64,YWJj");
  vi.spyOn(image, "getBoundingClientRect").mockReturnValue(new DOMRect(10, 20, 150, 100));
  fireEvent.click(image, { clientX: 50, clientY: 80 });
  const input = screen.getByRole("textbox");
  fireEvent.input(input, { target: { value: "example" } });
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(session).toHaveBeenCalledWith({ action: "popup_key", args: { key: "Enter" } }));
  expect(session).toHaveBeenCalledWith({ action: "popup_click", args: { x: 80, y: 120 } });
  expect(session).toHaveBeenCalledWith({ action: "popup_text", args: { text: "example" } });
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.closeExtension }));
  await waitFor(() => expect(session).toHaveBeenCalledWith({ action: "popup_close" }));
});

it("offers an in-menu update on an old host and reports a busy refusal", async () => {
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "pc", label: "Studio", online: true, extension_version: "1.9.20", compatibility: { status: "update_recommended" } },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([{ ...vault, scenario: "device-control", name: "Device Control" }]);
  vi.mocked(requestChromeReload).mockResolvedValueOnce({ status: "reloadBusy" });
  openMenu();
  fireEvent.click(await screen.findByRole("button", { name: /reloadExtension/ }));
  expect(await screen.findByRole("status")).toHaveTextContent(strings.chromeConnection.reloadBusy);
  expect(screen.getByRole("dialog")).toBeVisible();
});

it("keeps the current agent browser separate from enabled, disabled and unknown desktop installs", async () => {
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "a", label: "Office", online: true, extension_version: "1.9.23", inventory_status: "complete", extension_inventory: [{id: vault.id, version: "1.1.0", enabled: true}] },
    { id: "b", label: "Studio", online: true, extension_version: "1.9.23", inventory_status: "complete", extension_inventory: [] },
    { id: "c", label: "Home", online: true, extension_version: "1.9.23", inventory_status: "partial" },
    { id: "d", label: "Laptop", online: true, extension_version: "1.9.23", inventory_status: "complete", extension_inventory: [{id: vault.id, version: "1.2.0", enabled: false}] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  render(<ExtensionMenu context={{provider: "managed", managed_extensions: {[vault.id]: "1.2.0"}}} />);
  const labels = strings.workspaceBrowserNavigation;
  fireEvent.click(screen.getByRole("button", {name: labels.extensions}));
  expect(await screen.findByText(/Office · v1.1.0/)).toBeVisible();
  expect(screen.getByText(labels.extensionLoaded + " · v1.2.0")).toBeVisible();
  expect(screen.getByText(labels.extensionOther + " · Studio · " + labels.extensionMissing)).toBeVisible();
  expect(screen.getByText(labels.extensionOther + " · Home · " + labels.extensionUnknown)).toBeVisible();
  expect(screen.getByText(labels.extensionOther + " · Laptop · " + labels.extensionDisabled)).toBeVisible();
  expect(screen.getByText(labels.extensionReview)).toBeVisible();
  expect(screen.queryByText(labels.extensionGrant)).toBeNull();
});

it("does not request broader inventory access when every catalog extension has answered", async () => {
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "c", label: "Home", online: true, extension_version: "1.9.25", inventory_status: "partial",
      extension_inventory: [{ id: vault.id, version: "1.2.3", enabled: true }] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  openMenu();
  expect(await screen.findByText(/Home · v1.2.3/)).toBeVisible();
  expect(screen.queryByText(strings.workspaceBrowserNavigation.extensionReview)).toBeNull();
});

it("binds a desktop popup to the selected Chrome session and explains stale shares", async () => {
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "pc", label: "Studio", online: true, extension_version: "1.9.26", capabilities: ["open-extension", "open-shared-extension"],
      extension_inventory: [{id: vault.id, enabled: true, version: "1.2.0"}] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  vi.mocked(openChromeExtension).mockRejectedValueOnce(Object.assign(new Error(), { code: "popup_target_changed" }));
  render(<ExtensionMenu context={{provider: "chrome", targetId: "session-1"}} />);
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions }));
  fireEvent.click(await screen.findByRole("button", { name: /Studio · v1.2.0/ }));
  expect(openChromeExtension).toHaveBeenCalledWith("pc", vault.id, { studio_id: "session-1" });
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.workspaceBrowserNavigation.popupTargetChanged);
});

it.each([true, false])("offers the selected desktop when Chrome popup success is %s", async (success) => {
  const browse = vi.fn();
  const labels = strings.workspaceBrowserNavigation;
  const handle = "a".repeat(48);
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "pc", label: "Office", online: true, extension_version: "1.9.26", capabilities: ["open-extension", "open-shared-extension"],
      extension_inventory: [{id: vault.id, enabled: true, version: "1.2.0"}] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  if (success) vi.mocked(openChromeExtension).mockResolvedValueOnce(undefined);
  else vi.mocked(openChromeExtension).mockRejectedValueOnce(Object.assign(new Error(), { code: "popup_unavailable" }));
  render(<ExtensionMenu context={{provider:"chrome", targetId:handle, paneHandle:handle}} onBrowseDesktops={browse} />);
  fireEvent.click(screen.getByRole("button", { name: labels.extensions }));
  fireEvent.click(await screen.findByRole("button", { name: /Office · v1.2.0/ }));
  expect(openChromeExtension).toHaveBeenCalledWith("pc", vault.id, { pane_handle:handle });
  const status = await screen.findByRole(success ? "status" : "alert");
  expect(status).toHaveTextContent(success ? labels.popupOpenedDesktop : labels.popupUnavailable);
  expect(status).toHaveTextContent("Office");
  expect(browse).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", {name:labels.popupViewDesktop}));
  expect(browse).toHaveBeenCalledWith("Office");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it.each([false, true])("keeps the shared extension inline through a real action (pane %s)", async (pane) => {
  const labels = strings.workspaceBrowserNavigation;
  const handle = "b".repeat(48);
  const target = pane ? {pane_handle:handle} : {studio_id:"studio"};
  vi.mocked(chromeHosts).mockResolvedValueOnce(Response.json({ hosts: [
    { id:"pc", label:"Office", online:true, extension_version:"1.9.28", capabilities:["open-extension","inline-popup"],
      extension_inventory:[{id:vault.id,enabled:true,version:"1.2.8"}] },
  ] }));
  vi.mocked(fetchBrowserExtensions).mockResolvedValueOnce([vault]);
  vi.mocked(openChromeExtension).mockResolvedValueOnce({title:"Harbor", message:"Ready", actions:[{id:"opaque_id",label:"Fill form"}]})
    .mockResolvedValueOnce({title:"Harbor",message:"Filled",actions:[]});
  const browse = vi.fn();
  render(<ExtensionMenu context={{provider:"chrome",targetId:"studio",paneHandle:pane ? handle : undefined}} onBrowseDesktops={browse} />);
  fireEvent.click(screen.getByRole("button", {name:labels.extensions}));
  fireEvent.click(await screen.findByRole("button",{name:new RegExp(labels.extensionOpen)}));
  fireEvent.click(await screen.findByRole("button",{name:"Fill form"}));
  expect(await screen.findByText("Filled")).toBeVisible();
  expect(openChromeExtension).toHaveBeenNthCalledWith(1,"pc",vault.id,target,"open",expect.any(AbortSignal));
  expect(openChromeExtension).toHaveBeenNthCalledWith(2,"pc",vault.id,target,"opaque_id",expect.any(AbortSignal));
  expect(browse).not.toHaveBeenCalled();
  expect(screen.queryByText(labels.popupViewDesktop)).toBeNull();
});

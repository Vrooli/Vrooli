import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { bridgeId, bundledVersion } from "../../../extension-client/bridge";
import { chromeSetup, inviteChrome, listSurfaces, type Surface } from "../api/surfaces";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { ChromeSetup } from "./ChromeSetup";

vi.mock("../api/surfaces", async (original) => ({
  ...(await original<typeof import("../api/surfaces")>()),
  chromeSetup: vi.fn(),
  inviteChrome: vi.fn(),
  listSurfaces: vi.fn(),
}));

const folder = "/workspace with spaces/extension";
const tab: Surface = {
  id: "chrome-a",
  name: "Chrome",
  kind: "browser",
  availability: "ready",
  capabilities: [],
  driver: "idle",
};
const labels = strings.chrome;
const address = "chrome://extensions";
const button = (label: (typeof labels)[keyof typeof labels] | typeof strings.common.cancel) => screen.findByRole("button", { name: i18n.t(label) });
const available = { installed: true, standalone: true, version: 1, extensionVersion: bundledVersion };
const grant = () => ({
  id: tab.id,
  bridge_origin: "http://127.0.0.1:12641",
  pairing_code: "test-only",
  expires_at: new Date(Date.now() + 60000).toISOString(),
});

function setup(installed = true, result = { ok: true }) {
  const send = vi
    .fn()
    .mockImplementation((_id, { type }) =>
      Promise.resolve(type === "VROOLI_BRIDGE_STATUS" ? installed && available : result),
    );
  vi.stubGlobal("chrome", { runtime: { sendMessage: send } });
  const open = vi.fn();
  const view = renderWithProviders(<ChromeSetup open={open} />);
  return { ...view, open, send };
}

beforeEach(async () => {
  await setLocale("en");
  vi.mocked(chromeSetup).mockResolvedValue({ available: true, folder });
  vi.mocked(inviteChrome).mockResolvedValue(grant());
  vi.mocked(listSurfaces).mockResolvedValue({ surfaces: [] });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.resetAllMocks();
});

it("keeps a denied clipboard usable and shows the folder before the native picker opens", async () => {
  const user = userEvent.setup();
  vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("No clipboard"));
  setup(false);
  await user.click(await button(labels.copyAddress));
  expect(await screen.findByText(address, { selector: "code" })).toBeVisible();
  await user.click(await button(labels.next));
  expect(screen.queryByText(folder)).toBeNull();
  fireEvent.blur(window);
  fireEvent.focus(window);
  await user.click(await button(labels.copyFolder));
  expect(await screen.findByText(folder)).toBeVisible();
  await user.click(await button(labels.next));
  expect(await screen.findByText(i18n.t(labels.load))).toBeVisible();
  expect(screen.queryByText(i18n.t(labels.copied))).toBeNull();
  expect(inviteChrome).not.toHaveBeenCalled();
});

it("prepares only on click, cancels unfinished requests, and keeps the code off screen", async () => {
  const { open, send, unmount } = setup();
  const start = await button(labels.share);
  expect(inviteChrome).not.toHaveBeenCalled();
  fireEvent.click(start);
  expect(await screen.findByRole("timer")).toBeVisible();
  expect(screen.getByText(i18n.t(labels.shareTitleExisting))).toBeVisible();
  expect(screen.getByText(i18n.t(labels.sharePrivacy))).toBeVisible();
  expect(document.body.textContent).not.toContain("test-only");
  expect(send).toHaveBeenCalledWith(
    bridgeId,
    expect.objectContaining({ type: "VROOLI_BRIDGE_PREPARE", request_id: tab.id }),
  );
  fireEvent.click(await button(strings.common.cancel));
  expect(send).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_CANCEL", request_id: tab.id });
  send.mockClear();
  fireEvent.click(await button(labels.share));
  await screen.findByRole("timer");
  unmount();
  expect(send).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_CANCEL", request_id: tab.id });
  expect(open).not.toHaveBeenCalled();
});

it("opens a new controlled tab automatically without asking the person to share it", async () => {
  const openTab = vi.fn();
  vi.stubGlobal("open", openTab);
  vi.mocked(listSurfaces).mockResolvedValueOnce({ surfaces: [tab] });
  const { send, open } = setup();
  fireEvent.click(await button(labels.newControlled));
  await waitFor(() => expect(open).toHaveBeenCalledWith(tab.id));
  expect(inviteChrome).toHaveBeenCalledOnce();
  expect(send).toHaveBeenCalledWith(
    bridgeId,
    expect.objectContaining({ type: "VROOLI_BRIDGE_PREPARE", request_id: tab.id, openAgentTab: true }),
  );
  expect(openTab).not.toHaveBeenCalled();
  expect(screen.queryByText(i18n.t(labels.shareTitleNew))).toBeNull();
  expect(screen.queryByText(i18n.t(labels.sharePrivacy))).toBeNull();
  expect(document.body.textContent).not.toContain("test-only");
});

it("shows the agent-tab opt-in steps when Chrome has not allowed controlled tabs yet", async () => {
  const { send, open } = setup();
  send.mockImplementation((_id, { type }) =>
    Promise.resolve(type === "VROOLI_BRIDGE_STATUS" ? available : { ok: true, agentTabsRequired: true }),
  );
  fireEvent.click(await button(labels.newControlled));
  expect(await screen.findByText(i18n.t(labels.agentTabsTitle))).toBeVisible();
  expect(screen.getByText(i18n.t(labels.agentTabsStep1))).toBeVisible();
  expect(screen.getByText(i18n.t(labels.agentTabsStep2))).toBeVisible();
  expect(screen.getByText(i18n.t(labels.agentTabsStep3))).toBeVisible();
  expect(screen.getByText(i18n.t(labels.agentTabsPrivacy))).toBeVisible();
  expect(open).not.toHaveBeenCalled();
  fireEvent.click(await button(strings.common.cancel));
  expect(screen.queryByText(i18n.t(labels.agentTabsTitle))).toBeNull();
});

it("opens the approved tab only, including when the setup window wakes after the deadline", async () => {
  const { open, send } = setup();
  const now = Date.now();
  vi.mocked(listSurfaces).mockImplementationOnce(() => {
    vi.spyOn(Date, "now").mockReturnValue(now + 120000);
    return Promise.resolve({ surfaces: [{ ...tab, id: "other-tab" }, tab] });
  });
  fireEvent.click(await button(labels.share));
  await waitFor(() => expect(open).toHaveBeenCalledWith(tab.id));
  expect(send).not.toHaveBeenCalledWith(bridgeId, expect.objectContaining({ type: "VROOLI_BRIDGE_CANCEL" }));
});

it("does not carry an expired request forward or open another ready tab", async () => {
  const { open } = setup();
  const now = Date.now();
  vi.mocked(listSurfaces).mockImplementationOnce(() => {
    vi.spyOn(Date, "now").mockReturnValue(now + 120000);
    return Promise.resolve({ surfaces: [{ ...tab, id: "other-tab" }] });
  });
  fireEvent.click(await button(labels.share));
  expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(labels.expired));
  expect(await button(labels.share)).toBeEnabled();
  expect(inviteChrome).toHaveBeenCalledOnce();
  expect(open).not.toHaveBeenCalled();
});

it("preserves a busy share and offers an explicit retry", async () => {
  const { open, send } = setup(true, { ok: false });
  fireEvent.click(await button(labels.share));
  expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(labels.busy));
  expect(send).not.toHaveBeenCalledWith(bridgeId, expect.objectContaining({ type: "VROOLI_BRIDGE_CANCEL" }));
  expect(listSurfaces).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
});

it("offers the Chrome Web Store install action without Developer mode instructions", async () => {
  vi.mocked(chromeSetup).mockResolvedValue({
    available: true,
    folder,
    install_mode: "store",
    store_url: "https://chromewebstore.google.com/detail/vrooli/example",
  });
  setup(false);
  const store = await screen.findByRole("link", { name: i18n.t(labels.install) });
  expect(store).toHaveAttribute("href", "https://chromewebstore.google.com/detail/vrooli/example");
  expect(store).toHaveAttribute("target", "_blank");
  expect(await screen.findByText(i18n.t(labels.storeHint))).toBeVisible();
  expect(screen.queryByText(address)).toBeNull();
});

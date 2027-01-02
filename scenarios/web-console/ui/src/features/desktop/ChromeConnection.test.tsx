import { version as bundledVersion } from "../../../../../device-control/extension/manifest.json";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { ChromeConnection } from "./ChromeConnection";
import { bridgeId } from "../../../../../device-control/extension-client/bridge";
import { authenticatedRestFetch } from "../../api/client";
import { discoverRunBrowser } from "./RunBrowserTarget";
import { useHandoffRequestStore } from "../../stores/useHandoffRequestStore";

vi.mock("../../api/client", async (original) => ({ ...await original<object>(), authenticatedRestFetch: vi.fn() }));
vi.mock("./RunBrowserTarget", () => ({ discoverRunBrowser: vi.fn() }));
vi.mock("../../api/notifications", async (original) => ({ ...await original<object>(), fetchScenarioLink: vi.fn().mockResolvedValue("https://device-control.example.org") }));

beforeEach(() => {
  vi.mocked(discoverRunBrowser).mockReset().mockResolvedValue(undefined);
  useHandoffRequestStore.setState({ request: null, nextId: 1 });
});
afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });
function setup(registration = false, extensionVersion?: string, agentTabs = false) {
  vi.stubGlobal("open", vi.fn());
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration, extensionVersion, agentTabs }).mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  const onConnected = vi.fn();
  render(<ChromeConnection sessionId="session" onConnected={onConnected} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  return { sendMessage, onConnected };
}

it("prepares a local extension and only attaches after confirmed sharing", async () => {
  const grant = { pairing_code: "private-example", bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString() };
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json(grant));
  const tab = { mode: "user-attached" } as const;
  vi.mocked(discoverRunBrowser).mockResolvedValueOnce(undefined).mockResolvedValueOnce(tab as Awaited<ReturnType<typeof discoverRunBrowser>>);
  const { sendMessage, onConnected } = setup();
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(window.open).toHaveBeenCalledWith("/chrome-tab.html", "_blank", "noopener,noreferrer");
  expect(window.open).toHaveBeenCalledOnce();
  expect(sendMessage).toHaveBeenLastCalledWith(bridgeId, { type: "VROOLI_BRIDGE_PREPARE", request_id: "session", ...grant });
  expect(document.body.textContent).not.toContain(grant.pairing_code);
});

it("keeps connection material out of an untrusted bridge", async () => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({
    pairing_code: "private-example", bridge_origin: "http://localhost.example.org", expires_at: new Date(Date.now() + 60000).toISOString(),
  }));
  const { sendMessage, onConnected } = setup();
  await screen.findByText("chromeConnection.failed");
  expect(sendMessage).toHaveBeenCalledOnce();
  expect(window.open).not.toHaveBeenCalled();
  expect(onConnected).not.toHaveBeenCalled();
});

it("does not mint a code when Chrome needs installation", async () => {
  vi.stubGlobal("chrome", undefined);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText("chromeConnection.check");
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
});

it("opens the same conversation and devices on the runtime UI port without forwarding tunnel parameters", async () => {
  vi.stubGlobal("location", new URL("https://web-console.itsagitime.com/devices?secret=private"));
  const config = vi.fn().mockResolvedValue(Response.json({ service: "web-console", uiPort: "38921" }));
  vi.stubGlobal("fetch", config);
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ hosts: [] }));
  const { sendMessage } = setup();
  expect(await screen.findByText("chromeConnection.firstSetup")).toBeVisible();
  expect(screen.queryByText("chromeConnection.setup")).toBeNull();
  expect(screen.queryByText("chromeConnection.fresh")).toBeNull();
  const link = await screen.findByRole("link", { name: "chromeConnection.openLocal" });
  expect(config).toHaveBeenCalledWith("/config", expect.anything());
  expect(link).toHaveAttribute("href", "http://localhost:38921/sessions/session/messages?pane=devices&paneSession=session&chromeStart=new-tab");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(sendMessage).not.toHaveBeenCalled();
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts", expect.anything());
});

it("resumes a requested connection when returning from Chrome extension setup", async () => {
  vi.stubGlobal("chrome", undefined);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.focus(window);
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText("chromeConnection.check");
  const sendMessage = vi.fn().mockResolvedValue({ installed: true, version: 1 });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(new Response(null, { status: 409 }));
  fireEvent.focus(window);
  await screen.findByText("chromeConnection.inactive");
  expect(vi.mocked(authenticatedRestFetch).mock.calls.map(([path]) => path)).toEqual([
    "/api/v1/browser/hosts/access", "/api/v1/browser/pane/pair",
  ]);
});

it("returns to the pending conversation after installation without opening or preparing another tab", async () => {
  vi.stubGlobal("chrome", undefined);
  const open = vi.fn();
  vi.stubGlobal("open", open);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText("chromeConnection.check");
  const sendMessage = vi.fn().mockResolvedValue({ installed: true, version: 1 });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ request_id: "pending" }));
  fireEvent.focus(window);
  expect(await screen.findByRole("link", { name: "chromeConnection.messages" })).toHaveAttribute("href", "/sessions/session/messages");
  expect(vi.mocked(authenticatedRestFetch).mock.calls.map(([path]) => path)).toEqual(["/api/v1/browser/hosts/access"]);
  expect(sendMessage).toHaveBeenCalledTimes(1);
  expect(open).not.toHaveBeenCalled();
});

it.each([200, 204])("opens a Messages setup link without preparing a replacement share (access %s)", async status => {
  vi.stubGlobal("location", new URL("http://localhost/?chromeStart=install"));
  vi.stubGlobal("open", vi.fn());
  const sendMessage = vi.fn().mockResolvedValue({ installed: true, version: 1 });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status }));
  render(<ChromeConnection autoStart sessionId="session" onConnected={vi.fn()} disabled={false} />);
  expect(await screen.findByRole("link", { name: "chromeConnection.messages" })).toHaveAttribute("href", "/sessions/session/messages");
  expect(screen.getByText(status === 200 ? "chromeConnection.review" : "chromeConnection.setupExpired")).toBeVisible();
  expect(authenticatedRestFetch).toHaveBeenCalledOnce();
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts/access", expect.anything());
  expect(sendMessage).toHaveBeenCalledOnce();
  expect(window.open).not.toHaveBeenCalled();
});

it("copies the local workspace folder without asking for another saved copy", async () => {
  const path = "/workspace with spaces/scenarios/device-control/extension";
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("showDirectoryPicker", vi.fn());
  const fetchPath = vi.fn().mockResolvedValue(Response.json({ path }));
  vi.stubGlobal("fetch", fetchPath);
  const clipboard = vi.spyOn(await import("../../lib/clipboard"), "copyText").mockResolvedValue(true);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  expect(fetchPath).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText("chromeConnection.copyAddress");
  expect(screen.queryByText(path)).toBeNull();
  expect(fetchPath).toHaveBeenCalledWith("/api/v1/browser/chrome-extension", expect.objectContaining({ mode: "same-origin" }));
  expect(screen.queryByText("chromeConnection.save")).toBeNull();
  fireEvent.click(screen.getByText("chromeConnection.copyAddress"));
  expect(clipboard).toHaveBeenCalledWith("chrome://extensions");
  expect(await screen.findByText("chromeConnection.paste")).toBeVisible();
  fireEvent.focus(window);
  expect(screen.getByText("chromeConnection.paste")).toBeVisible();
  fireEvent(document, new Event("visibilitychange"));
  fireEvent.click(await screen.findByText("chromeConnection.copyFolder"));
  expect(clipboard).toHaveBeenLastCalledWith(path);
  await screen.findByText("chromeConnection.copied");
  expect(fetchPath).toHaveBeenCalledOnce();
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
  clipboard.mockRestore();
});

it("opens the named Google Cloud page only after successful preparation", async () => {
  vi.mocked(discoverRunBrowser).mockResolvedValue(undefined);
  vi.stubGlobal("location", new URL("http://localhost:21233/?chromeStart=google-cloud"));
  vi.stubGlobal("open", vi.fn());
  vi.stubGlobal("chrome", { runtime: { sendMessage: vi.fn()
    .mockResolvedValueOnce({ installed: true, version: 1 }).mockResolvedValue({ ok: true }) } });
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({
    pairing_code: "private", bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString(),
  }));
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  expect(window.open).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("chromeConnection.connectGoogle"));
  const fallback = await screen.findByRole("link", { name: "chromeConnection.openTab" });
  expect(fallback).toHaveAttribute("href", "https://console.cloud.google.com/auth/overview");
  expect(window.open).toHaveBeenCalledWith(fallback.getAttribute("href"), "_blank", "noopener,noreferrer");
});

it("opens an owner-confirmed host tab from a remote console without local extension access", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  const tab = { mode: "user-attached" } as const;
  vi.mocked(discoverRunBrowser).mockResolvedValueOnce(tab as Awaited<ReturnType<typeof discoverRunBrowser>>);
  const { sendMessage, onConnected } = setup();
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(sendMessage).not.toHaveBeenCalled();
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
  expect(screen.queryByText("chromeConnection.openLocal")).toBeNull();
});

it("keeps Chrome setup separate from managed browsers when discovery fails", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 503 })));
  vi.mocked(discoverRunBrowser).mockRejectedValueOnce(new Error("unavailable"));
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByText("chromeConnection.connect"));
  await screen.findByText("chromeConnection.desktop");
  expect(screen.queryByText("chromeConnection.fresh")).toBeNull();
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts", expect.anything());
});

it("links to account settings when browser inventory is restricted", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false}
    inventoryRestricted />);
  fireEvent.click(screen.getByText("chromeConnection.connect"));
  expect(await screen.findByText("chromeConnection.account")).toHaveAttribute("href", "/settings/account");
  expect(screen.queryByText("chromeConnection.fresh")).toBeNull();
});

it.each([
  [true, "http://127.0.0.1:16382", true],
  [false, "http://127.0.0.1:16382", false],
  [true, "http://localhost.example.org", false],
] as const)("limits extension registration to supported local origins (%s, %s)", async (capable, origin, forwarded) => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({
    pairing_code: "private", bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString(),
    registration_origin: origin, registration_code: "registration-secret",
  }));
  const { sendMessage } = setup(capable);
  await screen.findByText("chromeConnection.waiting");
  expect((sendMessage.mock.calls[1]?.[1] as Record<string, unknown>).registration_code).toBe(forwarded ? "registration-secret" : undefined);
  expect((sendMessage.mock.calls[1]?.[1] as Record<string, unknown>).registration_origin).toBe(forwarded ? origin : undefined);
  expect(document.body.textContent).not.toContain("registration-secret");
});

function remoteSetup() {
  localStorage.removeItem("web-console.chromeHost");
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "host-one", label: "Laptop", online: false },
    { id: "host-two", label: "Studio", online: true },
  ] }));
  return setup();
}

it("requests approval on the selected machine and waits for a shared tab", async () => {
  const { onConnected } = remoteSetup();
  const tab = { mode: "user-attached" } as const;
  vi.mocked(discoverRunBrowser).mockResolvedValueOnce(tab as Awaited<ReturnType<typeof discoverRunBrowser>>);
  vi.mocked(authenticatedRestFetch).mockImplementation((path: string) => {
    if (path === "/api/v1/browser/hosts/request") return Promise.resolve(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
    if (path.startsWith("/api/v1/browser/hosts/tabs")) return Promise.resolve(Response.json({ tabs: [{ id: 5, title: "Mail", url: "https://mail.example.com/", active: true }] }));
    return Promise.reject(new Error(`unexpected request ${path}`));
  });
  fireEvent.click(await screen.findByText("chromeConnection.existing"));
  fireEvent.click(await screen.findByRole("button", { name: "Mail" }));
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
    mode: "same-origin", method: "POST",
    body: JSON.stringify({ host_id: "host-two", web_console_session_id: "session", destination: "share-tab", tab_id: 5 }),
  }));
  expect(window.open).not.toHaveBeenCalled();
  expect(document.body.textContent).not.toContain("host-two");
  expect(localStorage.getItem("web-console.chromeHost")).toBe("host-two");
});

it("requires confirmation to forget an offline browser", async () => {
  remoteSetup();
  fireEvent.change(await screen.findByRole("combobox"), { target: { value: "host-one" } });
  expect(screen.getByText("chromeConnection.requestNew").closest("button")).toBeDisabled();
  fireEvent.click(screen.getByText("chromeConnection.forget"));
  expect(authenticatedRestFetch).toHaveBeenCalledOnce();
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 204 }));
  fireEvent.click(screen.getByText("chromeConnection.confirmForget"));
  await screen.findByText("chromeConnection.forgotten");
  expect(screen.queryByText(/Laptop/)).toBeNull();
  expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/forget",
    expect.objectContaining({ body: JSON.stringify({ host_id: "host-one" }) }));
});

it("offers registration with no running agent and prepares the tab automatically when it starts", async () => {
  const offer = { registration_origin: "http://127.0.0.1:18080", registration_code: "a".repeat(64),
    expires_at: new Date(Date.now() + 60000).toISOString() };
  const grant = { pairing_code: "test-only", bridge_origin: "http://localhost:17116", expires_at: offer.expires_at };
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }))
    .mockResolvedValueOnce(Response.json(offer)).mockResolvedValueOnce(Response.json(grant));
  vi.stubGlobal("open", vi.fn());
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true })
    .mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText("chromeConnection.register");
  expect(sendMessage).toHaveBeenLastCalledWith(bridgeId, { type: "VROOLI_BRIDGE_REGISTER", ...offer });
  expect(window.open).not.toHaveBeenCalled();
  expect(document.body.textContent).not.toContain(offer.registration_code);
  await screen.findByText("chromeConnection.waiting", {}, { timeout: 7000 });
  expect(sendMessage).toHaveBeenLastCalledWith(bridgeId, { type: "VROOLI_BRIDGE_PREPARE", request_id: "session", ...grant });
  expect(window.open).toHaveBeenCalledOnce();
}, 10000);

it.each([undefined, "0.2.10", "0.10.0", "malformed"])("offers the workspace update without blocking version %s", async version => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ path: "/workspace/bridge" })));
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
  setup(false, version);
  await screen.findByText("chromeConnection.inactive");
  fireEvent.click(await screen.findByText("chromeConnection.update"));
  expect(await screen.findByText("/workspace/bridge")).toBeVisible();
});

it.each([bundledVersion, "1.10.0", "9.0"])("skips update instructions for version %s", async version => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
  setup(false, version);
  await screen.findByText("chromeConnection.inactive");
  expect(screen.queryByText("chromeConnection.update")).toBeNull();
});

it("restores a lost request once on extension reload without opening a duplicate tab", async () => {
  const grant = { bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString() };
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ ...grant, pairing_code: "first" }))
    .mockResolvedValueOnce(Response.json({ ...grant, pairing_code: "replacement" }));
  const { sendMessage } = setup(false, bundledVersion);
  await screen.findByText("chromeConnection.waiting");
  sendMessage.mockResolvedValueOnce({ reset: true })
    .mockResolvedValueOnce({ installed: true, version: 1, extensionVersion: bundledVersion });
  fireEvent.focus(window);
  await waitFor(() => { expect(sendMessage).toHaveBeenCalledWith(bridgeId, expect.objectContaining({ pairing_code: "replacement" })); });
  await screen.findByText("chromeConnection.waiting");
  sendMessage.mockResolvedValueOnce({ reset: true });
  fireEvent.focus(window);
  await waitFor(() => { expect(sendMessage).toHaveBeenCalledTimes(6); });
  expect(authenticatedRestFetch).toHaveBeenCalledTimes(2);
  expect(window.open).toHaveBeenCalledOnce();
});

it("uses the authenticated host request locally when agent tabs are enabled", async () => {
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }))
    .mockResolvedValueOnce(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
  const { sendMessage } = setup(true, bundledVersion, true);
  fireEvent.click(await screen.findByText("chromeConnection.requestNew"));
  await waitFor(() => {
    expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
      body: JSON.stringify({ host_id: "work", web_console_session_id: "session", destination: "new-tab" }),
    }));
  });
  expect(sendMessage).toHaveBeenCalledOnce();
  expect(window.open).not.toHaveBeenCalled();
});

it("shows the Google Chrome chooser without minting a request until a person chooses", () => {
  vi.stubGlobal("open", vi.fn());
  vi.stubGlobal("chrome", { runtime: { sendMessage: vi.fn() } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  expect(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ })).toBeVisible();
  expect(screen.getByRole("button", { name: /chromeConnection\.connectExistingTab/ })).toBeVisible();
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
  expect(discoverRunBrowser).not.toHaveBeenCalled();
  expect(window.open).not.toHaveBeenCalled();
});

it("shows one browser row instead of a duplicate selector for the same Chrome label", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "stale-offline", label: "Chrome · swarminator", online: false, agent_tabs: false },
    { id: "current-online", label: "Chrome · swarminator", online: true, agent_tabs: false },
  ] }));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.startControlledTab" }));
  expect(await screen.findByText(/chromeConnection\.online · Chrome · swarminator/)).toBeVisible();
  expect(screen.queryByRole("combobox")).toBeNull();
});

it("keeps the chooser cards visible while showing the existing-tab steps below", async () => {
  const grant = { pairing_code: "private-example", bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString() };
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json(grant));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion })
    .mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connectExistingTab" }));
  await screen.findByText("chromeConnection.shareTitleExisting");
  expect(screen.getByRole("button", { name: "chromeConnection.startControlledTab" })).toBeVisible();
  expect(screen.getByRole("button", { name: "chromeConnection.connectExistingTab" })).toBeVisible();
});

it("guides enabling agent tabs instead of falling back to a manual share", async () => {
  const offer = { registration_origin: "http://127.0.0.1:18080", registration_code: "a".repeat(64),
    expires_at: new Date(Date.now() + 60000).toISOString() };
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json(offer));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion })
    .mockResolvedValue({ ok: true });
  vi.stubGlobal("open", vi.fn());
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ }));
  await screen.findByText("chromeConnection.enableAgentTabsTitle");
  expect(screen.getByText("chromeConnection.enableAgentTabsLead")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsStep1")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsStep2")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsStep3")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsPrivacy")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsAuto")).toBeVisible();
  expect(sendMessage).toHaveBeenLastCalledWith(bridgeId, { type: "VROOLI_BRIDGE_REGISTER", ...offer });
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts/offer", expect.anything());
  expect(window.open).not.toHaveBeenCalled();
});

it("starts a Vrooli tab group tab from the chosen Chrome host", async () => {
  const tab = { mode: "user-attached" } as const;
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ hosts: [{ id: "work", label: "Work", online: true, agent_tabs: true }] }))
    .mockResolvedValueOnce(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion, agentTabs: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.stubGlobal("open", vi.fn());
  const onConnected = vi.fn();
  vi.mocked(discoverRunBrowser).mockResolvedValueOnce(undefined).mockResolvedValueOnce(tab as Awaited<ReturnType<typeof discoverRunBrowser>>);
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={onConnected} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ }));
  await waitFor(() => {
    expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
      body: JSON.stringify({ host_id: "work", web_console_session_id: "session", destination: "agent-tab" }),
    }));
  });
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(window.open).not.toHaveBeenCalled();
});

it("shows the redesigned registered Chrome panel when the browser is offline", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "host-one", label: "Chrome · swarminator", online: false, agent_tabs: false },
  ] }));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ }));
  expect(await screen.findByText("chromeConnection.remoteOfflineTitle")).toBeVisible();
  expect(screen.getByText("chromeConnection.remoteOfflineLead")).toBeVisible();
  expect(screen.getByText("chromeConnection.offlineHint")).toBeVisible();
  expect(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ })).toBeDisabled();
  expect(screen.getByRole("button", { name: /chromeConnection\.connectExistingTab/ })).toBeDisabled();
  // Host actions (refresh, reload, forget) live behind the overflow menu.
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.moreActions" }));
  expect(await screen.findByRole("menuitem", { name: /chromeConnection\.refresh/ })).toBeVisible();
  expect(screen.getByRole("menuitem", { name: /chromeConnection\.reloadExtension/ })).toBeVisible();
  expect(screen.getByRole("menuitem", { name: /chromeConnection\.forget/ })).toBeVisible();
});

it("guides agent-tab opt-in when a registered browser has it off", async () => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({
    hosts: [{ id: "work", label: "Work", online: true, agent_tabs: false }],
  }));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion, agentTabs: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ }));
  expect(await screen.findByText("chromeConnection.enableAgentTabsTitle")).toBeVisible();
  expect(screen.getByText("chromeConnection.enableAgentTabsStep2")).toBeVisible();
  expect(screen.getByRole("button", { name: "chromeConnection.checkAgentTabs" })).toBeVisible();
  expect(authenticatedRestFetch).toHaveBeenCalledTimes(1);
});

it("prepares the extension pairing for an existing shared tab and connects when Chrome confirms it", async () => {
  const grant = { pairing_code: "private-example", pairing_origin: "http://localhost:17116",
    bridge_origin: "http://localhost:17116", expires_at: new Date(Date.now() + 60000).toISOString() };
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json(grant));
  const tab = { mode: "user-attached" } as const;
  vi.mocked(discoverRunBrowser)
    .mockResolvedValueOnce(undefined)
    .mockResolvedValueOnce(tab as Awaited<ReturnType<typeof discoverRunBrowser>>);
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion })
    .mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.stubGlobal("open", vi.fn());
  const onConnected = vi.fn();
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={onConnected} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.connectExistingTab/ }));
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/pane/pair",
    expect.objectContaining({ method: "POST", body: JSON.stringify({ web_console_session_id: "session" }) }));
  expect(sendMessage).toHaveBeenLastCalledWith(bridgeId, expect.objectContaining({
    type: "VROOLI_BRIDGE_PREPARE", request_id: "session", pairing_code: "private-example",
  }));
  expect(screen.getByText("chromeConnection.shareTitleExisting")).toBeVisible();
  expect(screen.getByText("chromeConnection.sharePrivacy")).toBeVisible();
  expect(document.body.textContent).not.toContain("private-example");
  expect(window.open).not.toHaveBeenCalled();
});

it("explains when no agent run is available to accept an existing shared tab", async () => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.stubGlobal("open", vi.fn());
  const onConnected = vi.fn();
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={onConnected} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.connectExistingTab/ }));
  expect(await screen.findByText("chromeConnection.existingInactive")).toBeVisible();
  expect(screen.getByRole("button", { name: "chromeConnection.tryAgain" })).toBeVisible();
  expect(onConnected).not.toHaveBeenCalled();
  expect(window.open).not.toHaveBeenCalled();
});

it("lists the machine's open tabs and shares the tab the owner picks", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.stubGlobal("chrome", undefined);
  const tabs = [
    { id: 11, title: "Gmail", url: "https://mail.google.com/", active: false },
    { id: 12, title: "Docs", url: "https://docs.google.com/", active: true },
  ];
  vi.mocked(authenticatedRestFetch).mockImplementation((path: string) => {
    if (path === "/api/v1/browser/hosts") return Promise.resolve(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }));
    if (path === "/api/v1/browser/hosts/request") return Promise.resolve(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
    if (path.startsWith("/api/v1/browser/hosts/tabs")) return Promise.resolve(Response.json({ tabs }));
    return Promise.reject(new Error(`unexpected request ${path}`));
  });
  render(<ChromeConnection mode="connect" autoStart sessionId="session" onConnected={vi.fn()} disabled={false} />);
  await screen.findByText(/chromeConnection\.online · Work/);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connectExistingTab" }));
  const gmail = await screen.findByRole("button", { name: "Gmail" });
  expect(screen.getByRole("button", { name: "Docs" })).toBeVisible();
  fireEvent.click(gmail);
  await waitFor(() => {
    expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
      method: "POST",
      body: JSON.stringify({ host_id: "work", web_console_session_id: "session", destination: "share-tab", tab_id: 11 }),
    }));
  });
  // Picking swaps the list for a clear sharing state that still names the tab,
  // instead of leaving a disabled list with no progress.
  expect(await screen.findByText("chromeConnection.sharingTab")).toBeVisible();
  expect(screen.getByText("Gmail")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Docs" })).toBeNull();
});

it("closes an open Chrome tab from its row button or swipe action", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.stubGlobal("chrome", undefined);
  const tabs = [
    { id: 11, title: "Gmail", url: "https://mail.google.com/", active: false },
    { id: 12, title: "Docs", url: "https://docs.google.com/", active: true },
  ];
  const requests: Array<Record<string, unknown>> = [];
  vi.mocked(authenticatedRestFetch).mockImplementation((path: string, init?: RequestInit) => {
    if (path === "/api/v1/browser/hosts") return Promise.resolve(Response.json({
      hosts: [{ id: "work", label: "Work", online: true, capabilities: ["close-tabs"] }],
    }));
    if (path.startsWith("/api/v1/browser/hosts/tabs")) return Promise.resolve(Response.json({ tabs }));
    if (path === "/api/v1/browser/hosts/request") {
      requests.push(JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>);
      return Promise.resolve(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
    }
    return Promise.reject(new Error(`unexpected request ${path}`));
  });
  render(<ChromeConnection mode="connect" autoStart sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(await screen.findByRole("button", { name: "chromeConnection.connectExistingTab" }));
  await screen.findByRole("button", { name: "Gmail" });
  expect(screen.getByTestId("chrome-tab-11")).toHaveAttribute("data-rcl-pan-x");
  fireEvent.click(screen.getByTestId("chrome-tab-11-close"));
  await waitFor(() => expect(requests).toContainEqual({
    host_id: "work", web_console_session_id: "session", destination: "close-tab", tab_id: 11,
  }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Gmail" })).toBeNull());
  fireEvent.click(screen.getByTestId("chrome-tab-12.action.close"));
  await waitFor(() => expect(requests).toContainEqual({
    host_id: "work", web_console_session_id: "session", destination: "close-tab", tab_id: 12,
  }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Docs" })).toBeNull());
});

it("offers a live view of the owner's shared tab with no agent, straight from the prompt", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("open", vi.fn());
  const tabs = [{ id: 31, title: "News", url: "https://news.example.com/", active: true }];
  const studioId = "11111111-2222-3333-4444-555555555555";
  const onStudioTarget = vi.fn();
  vi.mocked(authenticatedRestFetch).mockImplementation((path: string, init?: RequestInit) => {
    if (path === "/api/v1/browser/hosts") return Promise.resolve(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }));
    if (path.startsWith("/api/v1/browser/hosts/tabs")) return Promise.resolve(Response.json({ tabs }));
    if (path === "/api/v1/browser/hosts/request") {
      const body = JSON.parse(String(init?.body ?? "{}")) as { destination?: string };
      return Promise.resolve(Response.json({
        expires_at: new Date(Date.now() + 60000).toISOString(),
        ...(body.destination === "share-tab" ? { studio_target_id: studioId } : {}),
      }));
    }
    return Promise.reject(new Error(`unexpected request ${path}`));
  });
  render(<ChromeConnection mode="connect" autoStart sessionId="session" onConnected={vi.fn()} onStudioTarget={onStudioTarget} disabled={false} />);
  fireEvent.click(await screen.findByRole("button", { name: "chromeConnection.connectExistingTab" }));
  fireEvent.click(await screen.findByRole("button", { name: "News" }));
  // The owner opens their own live view in the Web Console pane; no agent run
  // and no handoff required.
  const live = await screen.findByRole("button", { name: "chromeConnection.openLiveView" });
  expect(screen.queryByText(/vrooli browser open --backend chrome/)).toBeNull();
  fireEvent.click(live);
  expect(onStudioTarget).toHaveBeenCalledWith(studioId);
});

it("shows the remote tab picker even when the host loads after the click", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
  vi.stubGlobal("chrome", undefined);
  const tabs = [{ id: 21, title: "Inbox", url: "https://mail.example.com/", active: true }];
  vi.mocked(authenticatedRestFetch).mockImplementation((path: string) => {
    if (path === "/api/v1/browser/hosts") return Promise.resolve(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }));
    if (path === "/api/v1/browser/hosts/request") return Promise.resolve(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
    if (path.startsWith("/api/v1/browser/hosts/tabs")) return Promise.resolve(Response.json({ tabs }));
    return Promise.reject(new Error(`unexpected request ${path}`));
  });
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  // No host is loaded yet, so this takes the load-then-request path.
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connectExistingTab" }));
  expect(await screen.findByRole("button", { name: "Inbox" })).toBeVisible();
});

it("starts a controlled tab without a running agent and offers a copyable handoff prompt", async () => {
  vi.stubGlobal("location", new URL("http://localhost:21233/devices"));
  vi.stubGlobal("open", vi.fn());
  const sendMessage = vi.fn()
    .mockResolvedValueOnce({ installed: true, version: 1, registration: true, standalone: true, extensionVersion: bundledVersion, agentTabs: true })
    .mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  vi.mocked(authenticatedRestFetch).mockImplementation(async (path: string) => {
    if (path === "/api/v1/browser/hosts") return Response.json({ hosts: [{ id: "work", label: "Work", online: true, agent_tabs: true }] });
    if (path === "/api/v1/browser/hosts/request") return Response.json({ pending: true, expires_at: new Date(Date.now() + 60000).toISOString() });
    if (path.startsWith("/api/v1/browser/hosts/pending")) return Response.json({ pending: true });
    throw new Error(`unexpected request ${path}`);
  });
  const clipboard = vi.spyOn(await import("../../lib/clipboard"), "copyText").mockResolvedValue(true);
  render(<ChromeConnection mode="connect" sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.startControlledTab/ }));
  expect(await screen.findByText("chromeConnection.pendingTitle")).toBeVisible();
  expect(screen.getByText("chromeConnection.pendingNewLead")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.copyPrompt" }));
  expect(await screen.findByRole("button", { name: "chromeConnection.copiedPrompt" })).toBeVisible();
  expect(clipboard).toHaveBeenCalledWith("chromeConnection.agentPromptNew");
  fireEvent.click(screen.getByRole("button", { name: /chromeConnection\.handoff/ }));
  expect(useHandoffRequestStore.getState().request?.payload).toBe("chromeConnection.agentPromptNew");
  expect(sendMessage).toHaveBeenCalledWith(bridgeId, expect.objectContaining({ type: "VROOLI_BRIDGE_STATUS" }));
  clipboard.mockRestore();
});

it("offers a private download and complete setup guidance when a folder picker is unavailable", async () => {
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("showDirectoryPicker", undefined);
  const download = vi.spyOn(await import("./chromeBridgeFiles"), "downloadChromeBridge").mockResolvedValue(undefined);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  const getFiles = await screen.findByRole("button", { name: "chromeConnection.download" });
  expect(screen.getByText("chromeConnection.permissionHint")).toBeVisible();
  expect(screen.queryByText("chromeConnection.chooseFolder")).toBeNull();
  fireEvent.click(getFiles);
  expect(await screen.findByText("chromeConnection.extract")).toBeVisible();
  expect(download).toHaveBeenCalledWith(bundledVersion);
  expect(await screen.findByText("chromeConnection.copyAddress")).toBeVisible();
  expect(screen.queryByText("chromeConnection.save")).toBeNull();
  expect(authenticatedRestFetch).not.toHaveBeenCalled();
  download.mockRestore();
});

it("offers the Chrome Web Store install action and detects installation automatically", async () => {
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({
    path: "/workspace/extension",
    install_mode: "store",
    store_url: "https://chromewebstore.google.com/detail/vrooli/example",
  })));
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  const store = await screen.findByRole("link", { name: "chromeConnection.install" });
  expect(store).toHaveAttribute("href", "https://chromewebstore.google.com/detail/vrooli/example");
  expect(screen.getByText("chromeConnection.storeHint")).toBeVisible();
  expect(screen.queryByText("chrome://extensions")).toBeNull();
});

it("asks an online registered Chrome host to reload its extension", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ hosts: [{ id: "work", label: "Work", online: true, extension_version: "1.6.3" }] }))
    .mockResolvedValueOnce(Response.json({
      status: "reloaded", extension_version: "1.6.4", protocol_versions: ["1"],
      capabilities: ["host-poll"], compatibility: { status: "compatible" },
    }));
  vi.stubGlobal("chrome", undefined);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  const reload = await screen.findByRole("button", { name: "chromeConnection.reloadExtension" });
  expect(screen.getByText(/v1\.6\.3/)).toBeVisible();
  fireEvent.click(reload);
  await waitFor(() => {
    expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/reload", expect.objectContaining({
      method: "POST",
      body: JSON.stringify({ host_id: "work" }),
    }));
  });
  expect(await screen.findByText("chromeConnection.reloaded")).toBeVisible();
});

it("reports a busy refusal and an unconfirmed reload without claiming success", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }))
    .mockResolvedValueOnce(Response.json({ code: "host_busy", status: "refused" }, { status: 409 }))
    .mockResolvedValueOnce(Response.json({ status: "reconnecting" }, { status: 202 }));
  vi.stubGlobal("chrome", undefined);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  fireEvent.click(await screen.findByRole("button", { name: "chromeConnection.reloadExtension" }));
  expect(await screen.findByText("chromeConnection.reloadBusy")).toBeVisible();
  fireEvent.click(await screen.findByRole("button", { name: "chromeConnection.reloadExtension" }));
  expect(await screen.findByText("chromeConnection.reconnecting")).toBeVisible();
  expect(screen.queryByText("chromeConnection.reloaded")).toBeNull();
});

it("only stops the current share after the owner confirms reload", async () => {
  vi.stubGlobal("location", new URL("https://console.example.org/devices"));
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("confirm", vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true));
  const sharing = (id: string) => Response.json({ code: "host_busy", reason: "sharing", confirmation_id: id }, { status: 409 });
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({ hosts: [{ id: "work", label: "Work", online: true }] }))
    .mockResolvedValueOnce(sharing("first"))
    .mockResolvedValueOnce(sharing("second"))
    .mockResolvedValueOnce(Response.json({ status: "reloaded" }));
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  const reload = await screen.findByRole("button", { name: "chromeConnection.reloadExtension" });
  fireEvent.click(reload);
  expect(await screen.findByText("chromeConnection.reloadCancelled")).toBeVisible();
  fireEvent.click(reload);
  expect(await screen.findByText("chromeConnection.reloaded")).toBeVisible();
  expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/reload", expect.objectContaining({
    body: JSON.stringify({ host_id: "work", stop_share_id: "second" }),
  }));
});

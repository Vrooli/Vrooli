import { version as bundledVersion } from "../../../../../scenario-to-extension/templates/selected-tab-bridge/manifest.json";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { ChromeConnection } from "./ChromeConnection";
import { bridgeId } from "./chromeBridge";
import { authenticatedRestFetch } from "../../api/client";
import { discoverRunBrowser } from "./RunBrowserTarget";

vi.mock("../../api/client", async (original) => ({ ...await original<object>(), authenticatedRestFetch: vi.fn() }));
vi.mock("./RunBrowserTarget", () => ({ discoverRunBrowser: vi.fn() }));

beforeEach(() => { vi.mocked(discoverRunBrowser).mockReset().mockResolvedValue(undefined); });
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
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
  fireEvent.focus(window);
  await screen.findByText("chromeConnection.inactive");
  expect(authenticatedRestFetch).toHaveBeenCalledOnce();
});

it("copies the local workspace folder without asking for another saved copy", async () => {
  const path = "/workspace with spaces/scenarios/scenario-to-extension/templates/selected-tab-bridge";
  vi.stubGlobal("chrome", undefined);
  vi.stubGlobal("showDirectoryPicker", vi.fn());
  const fetchPath = vi.fn().mockResolvedValue(Response.json({ path }));
  vi.stubGlobal("fetch", fetchPath);
  const clipboard = vi.spyOn(await import("../../lib/clipboard"), "copyText").mockResolvedValue(true);
  render(<ChromeConnection sessionId="session" onConnected={vi.fn()} disabled={false} />);
  expect(fetchPath).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "chromeConnection.connect" }));
  await screen.findByText(path);
  expect(fetchPath).toHaveBeenCalledWith("/api/v1/browser/chrome-extension", expect.objectContaining({ mode: "same-origin" }));
  expect(screen.queryByText("chromeConnection.save")).toBeNull();
  fireEvent.click(screen.getByText("chromeConnection.copyAddress"));
  expect(clipboard).toHaveBeenCalledWith("chrome://extensions");
  fireEvent.click(screen.getByText("chromeConnection.copyFolder"));
  expect(clipboard).toHaveBeenLastCalledWith(path);
  await screen.findByText("chromeConnection.copied");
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
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
  fireEvent.click(await screen.findByText("chromeConnection.existing"));
  await waitFor(() => { expect(onConnected).toHaveBeenCalledWith(tab); });
  expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
    mode: "same-origin", method: "POST",
    body: JSON.stringify({ host_id: "host-two", web_console_session_id: "session", destination: "existing" }),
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

it.each([undefined, "0.2.10"])("offers the workspace update without blocking version %s", async version => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ path: "/workspace/bridge" })));
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(new Response(null, { status: 409 }));
  setup(false, version);
  await screen.findByText("chromeConnection.inactive");
  fireEvent.click(await screen.findByText("chromeConnection.update"));
  expect(await screen.findByText("/workspace/bridge")).toBeVisible();
});

it.each([bundledVersion, "0.10.0", "9.0"])("skips update instructions for version %s", async version => {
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
  await waitFor(() => expect(authenticatedRestFetch).toHaveBeenLastCalledWith("/api/v1/browser/hosts/request", expect.objectContaining({
    body: JSON.stringify({ host_id: "work", web_console_session_id: "session", destination: "new-tab" }),
  })));
  expect(sendMessage).toHaveBeenCalledOnce();
  expect(window.open).not.toHaveBeenCalled();
});

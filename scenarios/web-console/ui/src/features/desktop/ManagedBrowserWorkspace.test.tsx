import { afterEach, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { getAccessToken } from "../../lib/auth";
import { listFleet, type Fleet } from "../../api/machines";
import { ManagedBrowserWorkspace } from "./ManagedBrowserWorkspace";

vi.mock("../../lib/auth", () => ({ getAccessToken: vi.fn().mockResolvedValue(null) }));
vi.mock("@vrooli/surface-presentation", async (load) => ({
  ...await load<typeof import("@vrooli/surface-presentation")>(),
  createPresentation: () => ({ follow() {}, clear() {}, destroy() {} }),
}));
vi.mock("../../api/machines", async (load) => ({
  ...await load<typeof import("../../api/machines")>(),
  listFleet: vi.fn(),
}));

const defaultBrowser = { id: "browser-default", name: "Default browser", availability: "offline", driver: "idle" };
const secondBrowser = { id: "browser-second", name: "New browser", availability: "offline", driver: "idle" };

afterEach(() => {
  vi.unstubAllGlobals();
  vi.mocked(getAccessToken).mockResolvedValue(null);
  localStorage.clear();
  sessionStorage.clear();
});

async function openAddOptions(target = "Default browser") {
  await screen.findByRole("button", { name: target });
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.switch }));
  const add = await screen.findByRole("button", { name: strings.workspaceTargetPicker.title.add });
  await waitFor(() => expect(add).toBeEnabled());
  fireEvent.click(add);
}

async function idleSurface(device = false) {
  const surface = device
    ? await screen.findByRole("button", { name: strings.nativeDeviceWorkspace.liveFrame })
    : await screen.findByRole("group", { name: "Live browser surface" });
  await waitFor(() => expect(surface).toHaveAttribute("tabindex", "0"));
  return surface;
}

async function selectTargetCommand(name: string) {
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetHeader.options }));
  fireEvent.click(await screen.findByRole("menuitem", { name }));
}

it("accepts a website during startup and opens it once the default target is confirmed", async () => {
  let finishOpening!: (response: Response) => void;
  const opening = new Promise<Response>((resolve) => { finishOpening = resolve; });
  const blank = { ...defaultBrowser, availability: "ready", url: "about:blank", control_id: "idle-control" };
  const claim = { ...blank, driver: "human", lease_id: "startup-lease", control_id: "human-control",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return opening;
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/open-address")) {
      expect(new Headers(options.headers).has("X-Browser-Target-Lease")).toBe(false);
      expect(JSON.parse(String(options.body))).toEqual({ url: "https://example.com/", control_id: "idle-control" });
      return Response.json({ ...claim, url: "https://example.com/" });
    }
    return new Response(null, { status: 404 });
  });
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("fetch", fetch);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  try {
    render(<ManagedBrowserWorkspace onClose={() => undefined} />);
    const address = screen.getByRole("textbox", { name: strings.workspaceBrowserNavigation.url });
    fireEvent.change(address, { target: { value: "example.com" } });
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.go }));
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/open-address"))).toBe(false);
    finishOpening(Response.json(blank));
    await waitFor(() => expect(screen.getByRole("textbox", { name: strings.workspaceBrowserNavigation.url })).toHaveValue("https://example.com/"));
    expect(fetch.mock.calls.filter(([url]) => url.endsWith("/open-address"))).toHaveLength(1);
    expect(fetch.mock.calls.filter(([url]) => url.endsWith("/claim") || url.endsWith("/navigate")).map(([url, opts]) => [url,opts.body])).toEqual([]);
  } finally {
    canvas.mockRestore();
  }
});

it("opens a website from the blank Device Control start page using a confirmed browser lease", async () => {
  const blank = { ...defaultBrowser, is_default: true, availability: "ready", url: "about:blank" };
  const claimed = { ...blank, driver: "human", control_id: "browser-owner", lease_id: "browser-lease",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(blank);
    if (url.endsWith("/claim")) return Response.json(claimed);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/navigate")) {
      expect(new Headers(options.headers).get("X-Browser-Target-Lease")).toBe("browser-lease");
      const destination = JSON.parse(String(options.body));
      if (destination.operation === "go-back") return Response.json({ url: "about:blank" });
      expect(destination.url).toBe("https://example.com/");
      return Response.json({ url: destination.url });
    }
    throw new Error(`Unexpected browser call ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  try {
    render(<ManagedBrowserWorkspace onClose={() => undefined} />);
    expect(await screen.findByRole("heading", { name: strings.workspaceBrowserNavigation.openTitle })).toBeVisible();
    expect(screen.getByRole("heading", { name: strings.workspaceBrowserNavigation.openTitle }).parentElement).toHaveTextContent("Device Control · Default profile");
    expect(screen.queryByRole("img", { name: "Live browser frame" })).not.toBeInTheDocument();
    const address = screen.getByRole("textbox", { name: strings.workspaceBrowserNavigation.url });
    fireEvent.change(address, { target: { value: "javascript:alert(1)" } });
    expect(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.go })).toBeDisabled();
    fireEvent.change(address, { target: { value: "example.com" } });
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.go }));
    await waitFor(() => expect(screen.getByRole("textbox", { name: strings.workspaceBrowserNavigation.url })).toHaveValue("https://example.com/"));
    expect(await screen.findByRole("img", { name: "Live browser frame" })).toBeVisible();
    const header = screen.getByTestId("managed-browser-workspace").querySelector("header")!;
    expect(within(header).getByRole("textbox", { name: strings.workspaceBrowserNavigation.url })).toBeVisible();
    expect(within(header).getByRole("button", { name: strings.workspaceTargetCommand.agentActivity })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Live" })).not.toBeInTheDocument();
    await selectTargetCommand(strings.workspaceTargetCommand.pageBack);
    expect(await screen.findByRole("heading", { name: strings.workspaceBrowserNavigation.openTitle })).toBeVisible();
    expect(screen.getByRole("button", { name: strings.workspaceTargetCommand.forward })).toBeVisible();
    expect(fetch.mock.calls.filter(([url]) => url.endsWith("/claim"))).toHaveLength(1);
  } finally {
    canvas.mockRestore();
  }
});

it("opens one fresh isolated browser without changing the saved default or claiming a target", async () => {
  const preference = "web-console.browser-workspace.browser-source";
  localStorage.setItem(preference, "profile:existing");
  const writes: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/client-failures")) return new Response(null, { status: 204 });
    if (options.method === "POST") {
      writes.push(url);
      expect(url).toMatch(/\/browser\/targets$/);
      expect(options.body).toBe(JSON.stringify({ name: "Browser" }));
      expect(new Headers(options.headers).get("Idempotency-Key")).toBeTruthy();
      return Response.json({ ...secondBrowser, name: "Isolated browser", availability: "ready", url: "about:blank" });
    }
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(null, { status: 503 });
    return Response.json({ targets: [] });
  }));
  render(<ManagedBrowserWorkspace startInPicker onClose={vi.fn()} />);
  const fresh = await screen.findByRole("button", { name: strings.workspaceTargetPicker.freshBrowser });
  await waitFor(() => { expect(fresh).toBeEnabled(); });
  expect(writes).toHaveLength(0);
  fireEvent.click(fresh);
  await screen.findByRole("button", { name: "Isolated browser" });
  expect(writes).toHaveLength(1);
  expect(localStorage.getItem(preference)).toBe("profile:existing");
});

it("creates a distinct browser from a saved workspace profile and shows its origin", async () => {
  const profile = { id: "saved-profile", name: "QA browser" };
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/browser/targets/profiles")) return Response.json({ profiles: [profile] });
    if (url.endsWith("/browser/targets") && options.method === "POST") {
      expect(JSON.parse(String(options.body))).toEqual({ session_profile_id: profile.id });
      return Response.json({ ...secondBrowser, name: "Profile copy", session_profile_name: profile.name, availability: "ready", url: "about:blank" });
    }
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(null, { status: 503 });
    throw new Error(`Unexpected browser call ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  await openAddOptions();
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.add.savedProfile }));
  const profiles = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.browserProfiles });
  fireEvent.click(await within(profiles).findByRole("button", { name: profile.name }));
  await screen.findByRole("button", { name: "Profile copy" });
  expect(screen.getByRole("heading", { name: strings.workspaceBrowserNavigation.openTitle }).parentElement).toHaveTextContent("Device Control · From QA browser");
  expect(localStorage.getItem("web-console.browser-workspace.browser-source")).toBe("profile:" + profile.id);
});

it("offers paired machine desktops and waits for the browser lease to release before opening one", async () => {
  const ready = { ...defaultBrowser, availability: "ready" };
  const claimed = { ...ready, driver: "human", control_id: "browser-owner", lease_id: "browser-lease",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const grant = { summary: "Read", effects: [], appCount: 0, coversAllApps: false, scopes: [], preset: "" };
  const fleet: Fleet = {
    machines: [
      { target: { id: "local", kind: "local", label: "This computer", available: true }, grant, heartbeatAgeSeconds: 0, manageable: false },
      { target: { id: "bridge-node:studio", node_id: "studio", kind: "bridge-node", label: "Studio PC", available: false }, grant,
        heartbeatAgeSeconds: 360, manageable: true },
    ],
    joinRequests: [], presets: [], status: "ready", message: "", recoveryAction: "",
    controlPlane: { reachable: true, endpoint: "", detail: "", consoleUrl: "" },
  };
  vi.mocked(listFleet).mockResolvedValue(fleet);
  let state = ready;
  let finishRelease: (value: Response) => void = () => undefined;
  const release = new Promise<Response>((resolve) => { finishRelease = resolve; });
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(ready);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [state] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/state")) return Response.json(state);
    if (url.endsWith("/claim")) { state = claimed; return Response.json(claimed); }
    if (url.endsWith("/release")) {
      expect(new Headers(options.headers).get("X-Browser-Target-Lease")).toBe("browser-lease");
      state = ready;
      return release;
    }
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const open = vi.fn();
  const result = render(<ManagedBrowserWorkspace onClose={vi.fn()} onOpenMachineDesktop={open} />);
  try {
    fireEvent.keyDown(await idleSurface(), { key: "Enter" });
    await screen.findByRole("button", { name: strings.workspaceTargetCommand.browserKeyboard });
    await openAddOptions();
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.machine, description: strings.workspaceTargetPicker.add.machineDescription }));
    const dialog = screen.getByRole("region", { name: strings.workspaceTargetPicker.title.machine });
    const machine = await within(dialog).findByRole("button", { name: "Studio PC" });
    expect(within(dialog).queryByRole("button", { name: "This computer" })).not.toBeInTheDocument();
    fireEvent.click(machine);
    await waitFor(() => expect(fetch.mock.calls.some(([url]) => url.endsWith("/release"))).toBe(true));
    expect(machine).toBeDisabled();
    expect(open).not.toHaveBeenCalled();
    finishRelease(new Response(null, { status: 204 }));
    const workspace = screen.getByTestId("managed-browser-workspace");
    await waitFor(() => expect(open).toHaveBeenCalledWith("bridge-node:studio", workspace));
    await waitFor(() => expect(screen.queryByRole("region", { name: strings.workspaceTargetPicker.title.machine })).not.toBeInTheDocument());
    expect(within(workspace).getByRole("button", { name: "Default browser" })).toBeVisible();
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("keeps Android setup instructions hidden when Device Control is unavailable", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/physical")) return new Response(null, { status: 503 });
    throw new Error(`Unexpected request ${url}`);
  }));
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  await openAddOptions();
  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetPicker.title.physical }));
  expect(await screen.findByText(strings.workspaceTargetError.physicalDiscoveryFailed)).toBeVisible();
  expect(screen.queryByRole("region", { name: "Set up a new Android device" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: strings.workspaceTargetPicker.action.back })).toBeEnabled();
});

it("starts a configured emulator, keeps the picker open on refusal and opens the confirmed device on retry", async () => {
  const profile = { id: "aquila_api36", name: "Aquila Android" };
  const emulator = { id: "android-durable", name: profile.name, kind: "emulator", availability: "ready", driver: "idle" };
  let attempts = 0;
  let complete: (result: Response) => void = () => undefined;
  const boot = new Promise<Response>((resolve) => { complete = resolve; });
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 640, close() {} })));
  const calls = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/emulators")) return Response.json({ emulators: [profile] });
    if (url.endsWith("/emulators/aquila_api36/boot")) {
      expect(options.method).toBe("POST");
      return attempts++ === 0 ? new Response(null, { status: 503 }) : boot;
    }
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/state")) return Response.json(emulator);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    await openAddOptions();
    const add = await screen.findByRole("button", { name: strings.workspaceTargetPicker.title.emulator });
    await waitFor(() => expect(add).toBeEnabled());
    fireEvent.click(add);
    const start = await screen.findByRole("button", { name: `${strings.workspaceTargetPicker.action.start} Aquila Android` });
    await waitFor(() => expect(start).toBeEnabled());
    fireEvent.click(start);
    expect(await screen.findByText(strings.workspaceTargetError.emulatorNotReady)).toBeVisible();
    fireEvent.click(start);
    expect(await screen.findByText(strings.workspaceTargetPicker.loading.waitingForEmulator)).toBeVisible();
    expect(start).toBeDisabled();
    complete(Response.json({ state: "ready", target: emulator }));
    expect(await screen.findByRole("region", { name: strings.nativeDeviceWorkspace.liveDevice })).toBeVisible();
    expect(screen.getByRole("button", { name: "Aquila Android" })).toBeVisible();
    expect(calls.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(false);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("leaves the browser selected when an emulator finishes booting after the picker is dismissed", async () => {
  let complete: (response: Response) => void = () => undefined;
  const boot = new Promise<Response>((resolve) => { complete = resolve; });
  const calls = vi.fn(async (url: string) => {
    if (url.endsWith("/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/emulators")) return Response.json({ emulators: [{ id: "aquila", name: "Aquila Android" }] });
    if (url.endsWith("/emulators/aquila/boot")) return boot;
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  await openAddOptions();
  const add = await screen.findByRole("button", { name: strings.workspaceTargetPicker.title.emulator });
  await waitFor(() => expect(add).toBeEnabled());
  fireEvent.click(add);
  const start = await screen.findByRole("button", { name: `${strings.workspaceTargetPicker.action.start} Aquila Android` });
  await waitFor(() => expect(start).toBeEnabled());
  fireEvent.click(start);
  expect(await screen.findByText(strings.workspaceTargetPicker.loading.waitingForEmulator)).toBeVisible();
  fireEvent.keyDown(screen.getByTestId("workspace-target-picker"), { key: "Escape" });
  await waitFor(() => expect(screen.queryByTestId("workspace-target-picker")).not.toBeInTheDocument());
  expect(screen.getByRole("button", { name: "Default browser" })).toBeVisible();
  await act(async () => {
    complete(Response.json({ state: "ready", target: { id: "android-stable", name: "Aquila Android", kind: "emulator", availability: "ready", driver: "idle" } }));
  });
  expect(screen.getByRole("button", { name: "Default browser" })).toBeVisible();
  expect(calls.mock.calls.some(([url]) => url.includes("/device/targets/android-stable/"))).toBe(false);
});

it("opens emulator setup directly from an offline emulator", async () => {
  const profile = { id: "aquila", name: "Aquila Android" };
  const emulator = { id: "android-stable", name: profile.name, kind: "emulator", availability: "offline", driver: "idle" };
  localStorage.setItem("web-console.browser-workspace.last-target", `native:${emulator.id}`);
  const calls = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/android-stable/state")) return Response.json(emulator);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [emulator] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/emulators")) return Response.json({ emulators: [profile] });
    if (url.endsWith("/emulators/aquila/boot")) {
      expect(options.method).toBe("POST");
      return Response.json({ state: "ready", target: { ...emulator, availability: "ready" } });
    }
    if (url.endsWith("/frame")) return new Response(null, { status: 503 });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  expect(await screen.findByText(strings.nativeDeviceWorkspace.status.emulatorOffline)).toBeVisible();
  const recover = await screen.findByRole("button", { name: strings.nativeDeviceWorkspace.action.startEmulator });
  await waitFor(() => expect(recover).toBeEnabled());
  fireEvent.click(recover);
  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.emulator });
  const start = await within(picker).findByRole("button", { name: `${strings.workspaceTargetPicker.action.start} Aquila Android` });
  await waitFor(() => expect(start).toBeEnabled());
  fireEvent.click(start);
  await waitFor(() => expect(picker).not.toBeInTheDocument());
  expect(screen.getByRole("button", { name: profile.name })).toBeVisible();
  expect(calls.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(false);
});

it("lets the user choose a browser while the shared target and Android inventory are still pending", async () => {
  let finishShared: (response: Response) => void = () => undefined;
  let finishDevices: (response: Response) => void = () => undefined;
  const shared = new Promise<Response>((resolve) => { finishShared = resolve; });
  const devices = new Promise<Response>((resolve) => { finishDevices = resolve; });
  const calls = vi.fn(async (url: string) => {
    if (url.endsWith("/workspace/sessions/thread/target")) return shared;
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return devices;
    if (url.endsWith("/browser-default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "thread" }} />);

  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetPicker.emptyState.browse }));
  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
  expect(await within(picker).findByText(strings.workspaceTargetPicker.loading.more)).toBeVisible();
  const browser = within(picker).getByRole("button", { name: "Default browser" });
  expect(browser).toBeEnabled();
  fireEvent.click(browser);
  await waitFor(() => expect(picker).not.toBeInTheDocument());

  await act(async () => {
    finishShared(Response.json({ target: { provider: "device", id: "previous-target" } }));
    finishDevices(Response.json({ targets: [] }));
  });
  expect(screen.getByRole("button", { name: "Default browser" })).toBeVisible();
  expect(calls.mock.calls.some(([url]) => url.endsWith("/previous-target/state"))).toBe(false);
});

it("shows known devices while discovery reconciles and adds newly found devices to the open picker", async () => {
  const tv = { id: "tv", name: "Smart TV", kind: "device", device_class: "tv", availability: "ready", driver: "idle" };
  const phone = { id: "phone", name: "Desk phone", kind: "device", availability: "ready", driver: "idle" };
  let deviceReads = 0;
  let finishScan: (response: Response) => void = () => undefined;
  let finishRunLookup: (response: Response) => void = () => undefined;
  const scan = new Promise<Response>((resolve) => { finishScan = resolve; });
  const runLookup = new Promise<Response>((resolve) => { finishRunLookup = resolve; });
  const calls = vi.fn(async (url: string) => {
    if (url.endsWith("/workspace/sessions/thread/target")) return Response.json({ target: null });
    if (url.endsWith("/browser/pane/sessions")) return runLookup;
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return deviceReads++ === 0
      ? Response.json({ targets: [tv], discovery_pending: true })
      : scan;
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "thread" }} />);

  await waitFor(() => expect(deviceReads).toBe(1));
  await act(async () => finishRunLookup(Response.json({ sessions: [] })));
  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
  expect(await within(picker).findByRole("button", { name: tv.name })).toBeEnabled();
  expect(within(picker).queryByText(strings.workspaceTargetPicker.loading.more)).not.toBeInTheDocument();
  expect(within(picker).queryByRole("button", { name: phone.name })).not.toBeInTheDocument();

  await act(async () => finishScan(Response.json({ targets: [tv, phone] })));
  expect(await within(picker).findByRole("button", { name: phone.name }, { timeout: 2_000 })).toBeEnabled();
  expect(deviceReads).toBe(2);
});

it("checks an existing boot after a reload without starting a second emulator", async () => {
  const profile = { id: "aquila", name: "Aquila Android" };
  const target = { id: "running-android", name: profile.name, kind: "emulator", availability: "ready", driver: "idle" };
  sessionStorage.setItem("web-console.browser-workspace.emulator-boot", profile.id);
  const calls = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/emulators")) return Response.json({ emulators: [profile] });
    if (url.endsWith("/emulators/aquila/boot")) {
      expect(options.method).toBeUndefined();
      return Response.json({ state: "ready", target });
    }
    if (url.endsWith("/state")) return Response.json(target);
    if (url.endsWith("/frame")) return new Response(null, { status: 503 });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  await openAddOptions();
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.emulator }));
  await waitFor(() => expect(screen.getByRole("button", { name: profile.name })).toBeVisible());
  expect(calls.mock.calls.filter(([url]) => url.endsWith("/boot"))).toHaveLength(1);
  expect(sessionStorage.getItem("web-console.browser-workspace.emulator-boot")).toBeNull();
});

it("opens the default without a conversation and creates and reopens a distinct target", async () => {
  const calls: { method: string; path: string; key?: string | null }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, options: RequestInit) => {
    const path = url.slice(url.indexOf("/browser/targets") + "/browser/targets".length);
    const method = options.method ?? "GET";
    calls.push({ method, path, key: new Headers(options.headers).get("Idempotency-Key") });
    if (path === "/default/open") return Response.json(defaultBrowser);
    if (path === "" && method === "GET") return Response.json({ targets: [defaultBrowser] });
    if (path === "" && method === "POST") return Response.json(secondBrowser, { status: 201 });
    if (path === "/browser-second/open") return Response.json(secondBrowser);
    throw new Error(`Unexpected browser call ${method} ${path}`);
  }));
  const first = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  await openAddOptions();
  const create = await screen.findByRole("button", { name: strings.workspaceTargetPicker.add.newBrowser });
  await waitFor(() => expect(create).toBeEnabled());
  fireEvent.click(create);
  await waitFor(() => expect(screen.getByRole("region", { name: "Browser & devices" })).toBeInTheDocument());
  await waitFor(() => expect(screen.getByRole("button", { name: strings.workspaceTargetHeader.browser + " · COND", expanded: undefined })).toBeEnabled());
  await waitFor(() => expect(screen.getByRole("region", { name: "Browser & devices" })).toHaveFocus());
  expect(calls.find((call) => call.path === "" && call.method === "POST")?.key).toBeTruthy();
  first.unmount();

  render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.browser + " · COND" })).toBeEnabled();
  expect(calls.filter((call) => call.path === "/browser-second/open")).toHaveLength(1);
  expect(calls.filter((call) => call.path === "/default/open")).toHaveLength(1);
});

it("restores each conversation's shared target with a fresh signed-in client", async () => {
  const emulator = { id: "shared-emulator", name: "Shared emulator", kind: "emulator", availability: "offline", driver: "idle" };
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes("/workspace/sessions/")) {
      expect(options.method ?? "GET").toBe("GET");
      expect(options.credentials).toBe("same-origin");
      expect(options.cache).toBe("no-store");
      expect(new Headers(options.headers).get("Authorization")).toBe("Bearer synthetic-owner");
    }
    if (url.endsWith("/workspace/sessions/browser%2Fthread/target")) return Response.json({
      target: { provider: "browser", id: secondBrowser.id },
    });
    if (url.endsWith("/workspace/sessions/device-thread/target")) return Response.json({
      target: { provider: "device", id: emulator.id },
    });
    if (url.endsWith("/browser-second/open")) return Response.json(secondBrowser);
    if (url.endsWith("/shared-emulator/state")) return Response.json(emulator);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.mocked(getAccessToken).mockResolvedValue("synthetic-owner");
  vi.stubGlobal("fetch", fetch);

  const first = render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "browser/thread" }} />);
  expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.browser + " · COND" })).toBeEnabled();
  first.unmount();
  expect(localStorage.getItem("web-console.browser-workspace.last-target")).toBe(secondBrowser.id);

  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "device-thread" }} />);
  expect(await screen.findByRole("button", { name: emulator.name })).toBeEnabled();
  expect(screen.getByText(strings.nativeDeviceWorkspace.status.emulatorOffline)).toBeVisible();
  expect(fetch.mock.calls.filter(([url]) => url.endsWith("/browser-second/open"))).toHaveLength(1);
  expect(fetch.mock.calls.some(([url]) => url.endsWith("/default/open"))).toBe(false);
});

it.each([
  { result: "unattached", sessionStatus: 200, targetStatus: undefined },
  { result: "denied", sessionStatus: 403, targetStatus: undefined },
  { result: "missing", sessionStatus: 404, targetStatus: undefined },
  { result: "stale provider mapping", sessionStatus: 200, targetStatus: 404 },
  { result: "provider access revoked", sessionStatus: 200, targetStatus: 403 },
])("offers the picker when the conversation is $result without opening a local last target", async ({ sessionStatus, targetStatus }) => {
  const key = "web-console.browser-workspace.last-target";
  localStorage.setItem(key, "other-conversation-global-target");
  localStorage.setItem(`${key}.wc-session`, "old-local-link");
  const fetch = vi.fn(async (url: string) => {
    if (url.endsWith("/workspace/sessions/wc-session/target")) return sessionStatus === 200
      ? Response.json({ target: targetStatus ? { provider: "browser", id: "formerly-shared" } : null })
      : new Response(null, { status: sessionStatus });
    if (url.endsWith("/formerly-shared/open")) return new Response(null, { status: targetStatus });
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "wc-session" }} />);

  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
  expect(await within(picker).findByRole("button", { name: "Default browser" })).toBeEnabled();
  expect(within(picker).queryByRole("button", { name: strings.workspaceTargetHeader.agentBrowser })).not.toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(fetch.mock.calls.filter(([url]) => url.endsWith("/open")).map(([url]) => url.split("/").at(-2))).toEqual(
    targetStatus ? ["formerly-shared"] : [],
  );
  expect(localStorage.getItem(key)).toBe("other-conversation-global-target");
});

it("retries a failed association lookup without opening a target until the service responds", async () => {
  let attempts = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/workspace/sessions/wc-session/target")) return attempts++ === 0
      ? new Response(null, { status: 503 })
      : Response.json({ target: { provider: "browser", id: secondBrowser.id } });
    if (url.endsWith("/browser-second/open")) return Response.json(secondBrowser);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  }));
  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "wc-session" }} />);
  expect(await screen.findByText("Could not check the target shared with this conversation.")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.emptyState.retryShared }));
  expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.browser + " · COND" })).toBeEnabled();
});

it.each(["google-cloud", "new-tab", "install"])("keeps the Chrome picker open for %s with a running managed browser", async destination => {
  vi.stubGlobal("location", new URL("http://localhost/?chromeStart=" + destination));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => url.endsWith("/browser/pane/sessions")
    ? Response.json({ sessions: [{ pane_handle: "a".repeat(48), mode: "managed" }] })
    : Response.json({ targets: [] })));
  render(<ManagedBrowserWorkspace onClose={vi.fn()} conversation={{ id: "wc-session" }} />);
  if (destination === "install") {
    expect(await screen.findByRole("button", { name: strings.chromeConnection.download })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.action.backToTargets }));
    expect(await screen.findByRole("button", { name: strings.workspaceTargetPicker.chrome })).toBeVisible();
    expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.agentBrowser })).toBeVisible();
  } else {
    expect(await screen.findByText(destination === "google-cloud" ? "chromeConnection.connectGoogle" : "chromeConnection.startControlledTab")).toBeVisible();
    expect(screen.getByRole("region", { name: strings.workspaceTargetPicker.chrome })).toBeVisible();
  }
});

it("shows the service setup failure until conversation discovery recovers", async () => {
  const message = "Browser viewing is not configured. Ask the workspace operator to check browser service permissions.";
  vi.stubGlobal("fetch", vi.fn(async (url: string) => url.endsWith("/browser/pane/sessions")
    ? Response.json({ message, code: "dependency_unavailable", category: "dependency" }, { status: 503 })
    : Response.json({ targets: [] })));
  const props = { startInPicker: true, onClose: vi.fn(), conversation: { id: "wc-session" } };
  const { rerender } = render(<ManagedBrowserWorkspace {...props} agentBrowserReady={false} />);
  expect(await screen.findByText(message)).toBeVisible();
  rerender(<ManagedBrowserWorkspace {...props} agentBrowserReady />);
  expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.agentBrowser })).toBeVisible();
  expect(screen.queryByText(message)).not.toBeInTheDocument();
});

it.each([403, 503])("reports browser discovery failure %i and refreshes without leaving the picker", async status => {
  let failed = true;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/browser/pane/sessions")) return failed
      ? new Response(null, { status })
      : Response.json({ sessions: [{ pane_handle: "a".repeat(48), mode: "managed" }] });
    return Response.json({ targets: [] });
  }));
  render(<ManagedBrowserWorkspace preferAgentBrowser onClose={vi.fn()} conversation={{ id: "wc-session" }} />);
  const message = status === 403 ? strings.workspaceTargetError.inventoryRestricted : strings.workspaceTargetError.agentLookupFailed;
  expect(await screen.findByText(message)).toBeVisible();
  failed = false;
  const refresh = screen.getByRole("button", { name: strings.workspaceTargetPicker.action.refresh });
  await waitFor(() => expect(refresh).toBeEnabled());
  fireEvent.click(refresh);
  expect(await screen.findByRole("button", { name: strings.workspaceTargetHeader.agentBrowser })).toBeVisible();
  expect(screen.queryByText(message)).not.toBeInTheDocument();
});

it("keeps a finished, unjoined run in the normal target picker", async () => {
  const fetch = vi.fn(async (url: string, request: RequestInit) => {
    if (url.endsWith("/workspace/sessions/wc-session/target")) return Response.json({ target: null });
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/browser/pane/sessions")) {
      expect(JSON.parse(String(request.body))).toEqual({ web_console_session_id: "wc-session" });
      return Response.json({ sessions: [], run_finished: true });
    }
    if (url.endsWith("/browser-default/open")) return Response.json(defaultBrowser);
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const onClose = vi.fn();
  render(<ManagedBrowserWorkspace onClose={onClose} conversation={{ id: "wc-session" }} />);

  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
  expect(within(picker).queryByRole("button", { name: strings.workspaceTargetHeader.agentBrowser })).not.toBeInTheDocument();
  fireEvent.click(within(picker).getByRole("button", { name: "Default browser" }));
  await waitFor(() => expect(picker).not.toBeInTheDocument());
  expect(await screen.findByRole("button", { name: "Default browser" })).toBeVisible();
  expect(onClose).not.toHaveBeenCalled();
  expect(fetch.mock.calls.filter(([url]) => url.endsWith("/browser-default/open"))).toHaveLength(1);
});

it.each(["managed", "user_attached"])("identifies the current browser by its verified mode (%s)", async mode => {
  class Socket extends EventTarget {
    static OPEN = 1;
    static CONNECTING = 0;
    readyState = 0;
    close() { this.readyState = 3; }
    send() {}
  }
  vi.stubGlobal("WebSocket", Socket);
  const restoring = mode === "user_attached";
  if (restoring) localStorage.setItem("web-console.browser-workspace.browser-source", "auto");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/browser/pane/sessions")) return Response.json({ sessions: [{ pane_handle: "a".repeat(48), mode }] });
    if (restoring && url.endsWith("/workspace/sessions/wc-session/target")) return Response.json({ target: { provider: "browser", id: "old-browser" } });
    if (url.endsWith("/workspace/sessions/wc-session/target")) return Response.json({ target: null });
    return Response.json({ targets: [] });
  }));
  render(<ManagedBrowserWorkspace onClose={vi.fn()} conversation={{ id: "wc-session" }} />);
  const shared = mode === "user_attached";
  const name = shared ? strings.workspaceTargetHeader.sharedChrome : strings.workspaceTargetHeader.agentBrowser;
  const selector = await screen.findByRole("button", { name });
  const header = screen.getByRole("banner");
  expect(within(header).getByRole("textbox")).toBeVisible();
  expect(header.querySelector(".wc-address-pill")).toContainElement(selector);
  await userEvent.setup().click(selector);
  expect((await screen.findByRole("menuitem", { name })).querySelector('[aria-current="true"]')).toBeVisible();
  expect(screen.getByRole("menuitem", { name: strings.workspaceTargetHeader.browserSettings })).toBeVisible();
  expect(Boolean(screen.queryByRole("menuitem", { name: strings.chromeConnection.connect }))).toBe(!shared);
});

it("opens an owner-confirmed live run browser inside the same viewer and switches to a durable target", async () => {
  class ObserverSocket extends EventTarget {
    static OPEN = 1;
    static CONNECTING = 0;
    readyState = 0;
    close() { this.readyState = 3; }
    send() {}
  }
  vi.stubGlobal("WebSocket", ObserverSocket);
  const browser = { ...defaultBrowser, attached_conversations: [{ id: "another-session", label: "Planning session" }] };
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/workspace/sessions/wc-session/target")) return Response.json({ target: null });
    if (url.endsWith("/browser/pane/sessions")) return Response.json({
      sessions: [{ pane_handle: "a".repeat(48), mode: "managed", can_control: true }],
    });
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [browser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/browser-default/open")) return Response.json(browser);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    throw new Error(`Unexpected request ${url}`);
  }));
  const onClose = vi.fn();
  render(<ManagedBrowserWorkspace preferAgentBrowser onClose={onClose} conversation={{ id: "wc-session", name: "Current conversation" }}
    canOpenSourceConversation={(id) => id === "another-session"} />);
  const workspace = screen.getByRole("region", { name: "Browser & devices" });
  expect(await within(workspace).findByLabelText("Live browser surface")).toBeInTheDocument();
  expect(fetch).not.toHaveBeenCalledWith(expect.stringMatching(/(browser|device)\/targets$/), expect.anything());
  const options = within(workspace).getByRole("button", { name: strings.workspaceTargetHeader.options });
  fireEvent.click(options);
  expect(await screen.findByRole("menuitem", { name: strings.workspaceTargetCommand.attachedTo })).toBeVisible();
  fireEvent.click(options);
  expect(localStorage.getItem("web-console.browser-workspace.last-target")).toBeNull();
  fireEvent.click(within(workspace).getByRole("button", { name: strings.workspaceTargetPicker.title.switch }));
  const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.switch });
  const run = await within(picker).findByRole("button", { name: strings.workspaceTargetHeader.agentBrowser, description: `${strings.workspaceTargetPicker.kind.browser} ${strings.workspaceTargetPicker.status.activeRun} ${strings.workspaceTargetPicker.attachment.activeRun} Current conversation` });
  expect(run).toHaveAttribute("aria-current", "true");
  const target = within(picker).getByRole("button", { name: "Default browser", description: `${strings.workspaceTargetPicker.kind.browser} ${strings.workspaceTargetPicker.status.offline} ${strings.workspaceTargetPicker.attachment.shared} Planning session` });
  await waitFor(() => expect(target).toBeEnabled());
  fireEvent.click(target);
  await waitFor(() => expect(picker).not.toBeInTheDocument());
  expect(await within(workspace).findByRole("button", { name: "Default browser" })).toBeVisible();
  await selectTargetCommand(strings.workspaceTargetCommand.sharedWith);
  expect(onClose).toHaveBeenCalledWith({ mode: "messages", sessionId: "another-session" });
});

it("guides physical Android discovery and preserves the target while the operator authorizes or unlocks it", async () => {
  const phone = { id: "android-stable-phone", name: "Desk phone", kind: "device", driver: "idle" };
  const unauthorized = { ...phone, availability: "offline", connection_issue: "authorization_required" };
  const asleep = { ...phone, availability: "ready", screen_state: "off", lock_state: "locked", can_observe: false, can_control: false };
  let connected = false;
  let unlocked = false;
  let recovery = 0;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 640, close() {} })));
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/workspace/sessions/owned-thread/target")) return Response.json({
      target: { provider: "browser", id: defaultBrowser.id },
    });
    if (url.endsWith("/browser-default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/physical")) return Response.json({ targets: connected ? [unauthorized] : [], discovery_available: true });
    if (url.endsWith("/android-stable-phone/reconnect")) {
      expect(options.method).toBe("POST");
      expect(options.body).toBeUndefined();
      expect(new Headers(options.headers).has("X-Device-Target-Lease")).toBe(false);
      return recovery++ === 0 ? Response.json(unauthorized) : Response.json(asleep);
    }
    if (url.endsWith("/android-stable-phone/state")) return Response.json(unlocked
      ? { ...phone, availability: "ready", screen_state: "on", lock_state: "unlocked", can_observe: true, can_control: true }
      : asleep);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "owned-thread" }} />);
  try {
    await openAddOptions();
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.physical }));
    expect(await screen.findByText(strings.workspaceTargetPicker.physical.empty)).toBeVisible();
    expect(screen.getByText(strings.workspaceTargetPicker.physical.setupStep1)).toBeVisible();
    connected = true;
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.physical.checkForDevices }));
    fireEvent.click(await screen.findByRole("button", { name: `${strings.workspaceTargetPicker.action.check} Desk phone` }));
    expect(await screen.findByText(strings.workspaceTargetError.androidApprovalRequired)).toBeVisible();
    expect(localStorage.getItem("web-console.browser-workspace.last-target")).toBe(defaultBrowser.id);
    fireEvent.click(screen.getByRole("button", { name: `${strings.workspaceTargetPicker.action.check} Desk phone` }));
    expect(await screen.findByText(strings.nativeDeviceWorkspace.status.wakeDeviceToContinue)).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.nativeDeviceWorkspace.action.wakeUnlock })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.targetScreenshotHistory.liveWithStatus })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Control device" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.workspaceTargetCommand.shareWithName })).not.toBeInTheDocument();
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/frame"))).toBe(false);
    unlocked = true;
    fireEvent.click(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.action.checkDevice }));
    await idleSurface(true);
    expect(localStorage.getItem("web-console.browser-workspace.last-target")).toBe("native:android-stable-phone");
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(false);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it.each([
  { name: "Desk phone", lockState: "locked", wakeLabel: strings.nativeDeviceWorkspace.action.wakeUnlock, deviceClass: undefined },
  { name: "Living room TV", lockState: "unlocked", wakeLabel: strings.nativeDeviceWorkspace.action.wakeTV, deviceClass: "tv" },
])("prepares the selected $name and waits for a verified frame before offering control", async ({ name, lockState, wakeLabel, deviceClass }) => {
  const device = { id: "android-prepare-test", name, kind: "device", driver: "idle", availability: "ready", device_class: deviceClass };
  const asleep = { ...device, screen_state: "off", lock_state: lockState, can_prepare: true, can_observe: false, can_control: false };
  const awake = { ...device, screen_state: "on", lock_state: "unlocked", can_observe: true, can_control: true };
  let current = asleep;
  let complete: (response: Response) => void = () => undefined;
  localStorage.setItem("web-console.browser-workspace.last-target", `native:${device.id}`);
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 640, close() {} })));
  const fetch = vi.fn(async (url: string, request: RequestInit) => {
    if (url.endsWith(`/${device.id}/state`)) return Response.json(current);
    if (url.endsWith(`/${device.id}/history`)) return Response.json({ checkpoints: [] });
    if (url.endsWith(`/${device.id}/ready`)) {
      expect(request.method).toBe("POST");
      expect(request.body).toBeUndefined();
      expect(new Headers(request.headers).has("X-Device-Target-Lease")).toBe(false);
      return new Promise<Response>((resolve) => { complete = resolve; });
    }
    if (url.endsWith(`/${device.id}/frame`)) return new Response(new Uint8Array([1]));
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    const wake = await screen.findByRole("button", { name: wakeLabel });
    if (deviceClass === "tv") expect(screen.getByText(strings.nativeDeviceWorkspace.status.tvStandby)).toBeVisible();
    expect(fetch.mock.calls.every(([url]) => !/\/(ready|frame|claim)$/.test(url))).toBe(true);
    fireEvent.click(wake);
    expect(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.action.preparingDevice })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Control device" })).not.toBeInTheDocument();
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.endsWith("/ready"))).toHaveLength(1));
    // The device proxy reports state conflicts without asserting lease ownership.
    const conflict = "The target is not in a state that allows this action";
    await act(async () => { complete(Response.json({ code: "target_state_conflict", error: conflict }, { status: 409 })); });
    expect(await screen.findByText(conflict)).toBeVisible();
    expect(screen.getByRole("button", { name: strings.targetScreenshotHistory.liveWithStatus })).toBeVisible();
    fireEvent.click(await screen.findByRole("button", { name: wakeLabel }));
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.endsWith("/ready"))).toHaveLength(2));
    current = { ...awake, can_prepare: false };
    await act(async () => { complete(Response.json(current)); });
    await idleSurface(true);
    expect(screen.getByLabelText(strings.nativeDeviceWorkspace.liveFrame)).toBeVisible();
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(false);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("keeps decoded frame geometry after releasing its bitmap", async () => {
  const ready = { ...defaultBrowser, availability: "ready" };
  const drawImage = vi.fn();
  const context = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => {
    const bitmap = {
      width: 800,
      height: 600,
      close: () => { bitmap.width = 0; bitmap.height = 0; },
    };
    return bitmap;
  }));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => url.endsWith("/frame")
    ? new Response(new Uint8Array([1]), { headers: { "Content-Type": "image/jpeg" } })
    : Response.json(ready)));
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    await waitFor(() => expect(screen.getByRole("img", { name: "Live browser frame" })).toHaveAttribute("width", "800"));
    expect(drawImage).toHaveBeenCalled();
  } finally {
    result.unmount();
    context.mockRestore();
  }
});

it("hides stale browser pixels and control during an outage until a new live frame arrives", async () => {
  const ready = { ...defaultBrowser, availability: "ready", provider: "chrome", url: "https://example.test/" };
  const claimed = { ...ready, driver: "human", control_id: "before-outage", lease_id: "old-browser-lease",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  let online = true;
  let current = ready;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/default/open")) return Response.json(ready);
    if (url.endsWith("/browser-default/open")) throw new Error("Recovery must not reopen the tab");
    if (url.endsWith("/claim")) {
      current = claimed;
      return Response.json(claimed);
    }
    if (url.endsWith("/state")) return online ? Response.json(current) : new Response(null, { status: 503 });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return online ? new Response(new Uint8Array([1])) : new Response(null, { status: 503 });
    throw new Error(`Unexpected request ${url}`);
  }));
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    const take = await idleSurface();
    const frame = screen.getByLabelText("Live browser frame");
    expect(frame).toBeVisible();
    fireEvent.keyDown(take, { key: "Enter" });
    const keyboard = await screen.findByRole("button", { name: strings.workspaceTargetCommand.browserKeyboard });
    expect(screen.queryByText(strings.workspaceTargetPicker.status.youHaveControl)).toBeNull();
    online = false;
    expect(await screen.findByText(strings.workspaceTargetError.browserFramesRetrying, {}, { timeout: 2000 })).toBeVisible();
    expect(screen.queryByText(strings.workspaceTargetPicker.status.browserUnavailable)).toBeNull();
    expect(screen.queryByText(strings.workspaceTargetError.browserFramesUnavailable)).toBeNull();
    expect(screen.queryByText(strings.workspaceTargetPicker.status.ready)).not.toBeInTheDocument();
    expect(keyboard).not.toBeInTheDocument();
    expect(screen.queryByText(strings.workspaceTargetPicker.status.youHaveControl)).not.toBeInTheDocument();
    expect(frame).not.toBeVisible();
    online = true;
    fireEvent(window, new Event("online"));
    await idleSurface();
    expect(await screen.findByRole("button", { name: strings.workspaceTargetCommand.browserKeyboard })).toBeVisible();
    expect(screen.queryByText(strings.workspaceTargetError.browserFramesRetrying)).toBeNull();
    expect(vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith("/browser-default/open"))).toHaveLength(0);
    expect(frame).toBeVisible();
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("shows an unavailable device while its provider cannot confirm live frames", async () => {
  const device = { id: "android-scratch", name: "Android", kind: "emulator", availability: "ready", driver: "idle" };
  const claimed = { ...device, driver: "human", control_id: "prior-device-turn", lease_id: "prior-device-lease",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  localStorage.setItem("web-console.browser-workspace.last-target", `native:${device.id}`);
  let online = true;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 640, close() {} })));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/state")) return online ? Response.json(device) : new Response(null, { status: 503 });
    if (url.endsWith("/claim")) return Response.json(claimed);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return online ? new Response(new Uint8Array([1])) : new Response(null, { status: 503 });
    throw new Error(`Unexpected request ${url}`);
  }));
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    fireEvent.keyDown(await idleSurface(true), { key: "Enter" });
    await screen.findByText(strings.workspaceTargetPicker.status.youHaveControl);
    expect(screen.getByText(strings.workspaceTargetPicker.status.youHaveControl)).toBeVisible();
    online = false;
    expect(await screen.findByText(strings.workspaceTargetPicker.status.deviceUnavailable)).toBeVisible();
    expect(screen.queryByText(strings.workspaceTargetPicker.status.youHaveControl)).not.toBeInTheDocument();
    expect(screen.getByLabelText(strings.nativeDeviceWorkspace.liveFrame)).not.toBeVisible();
    expect(screen.getByRole("button", { name: strings.targetScreenshotHistory.liveWithStatus })).toBeVisible();
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("reopens a stalled TV preview with a fresh stream on retry", async () => {
  const target = { id: "android-tv-recovery", name: "TV", kind: "device", device_class: "tv", availability: "ready",
    driver: "idle", screen_state: "on", lock_state: "unlocked", can_observe: true, can_control: true };
  localStorage.setItem("web-console.browser-workspace.last-target", `native:${target.id}`);
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 640, height: 360, close() {} })));
  let streamAttempts = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/state")) return Response.json(target);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(null, { status: 503 });
    if (url.endsWith("/frame-stream")) {
      streamAttempts++;
      const record = new Uint8Array(13);
      const header = new DataView(record.buffer);
      header.setUint32(0, 1);
      header.setUint32(4, 1920);
      header.setUint32(8, 1080);
      return new Response(new ReadableStream({
        start: (stream) => { if (streamAttempts > 1) stream.enqueue(record); },
      }), { headers: { "Content-Type": "application/octet-stream" } });
    }
    throw new Error(`Unexpected request ${url}`);
  }));
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    expect(streamAttempts).toBe(0);
    fireEvent.click(await screen.findByRole("button", { name: strings.nativeDeviceWorkspace.action.retryLiveView }, { timeout: 2_500 }));
    await idleSurface(true);
    expect(streamAttempts).toBe(2);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it.each(["managed", "chrome"])("copies the exact %s browser without sending control to a fallback session", async (provider) => {
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  const user = userEvent.setup();
  const ready = { ...defaultBrowser, provider, availability: "ready", control_id: "idle-turn", url: "https://example.com/private" };
  const requests = vi.fn(async (url: string) => {
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    return Response.json(ready);
  });
  vi.stubGlobal("fetch", requests);
  try {
    render(<ManagedBrowserWorkspace onClose={vi.fn()} handoffConversation={{ id: "unrelated", name: "Other" }} />);
    await user.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareBrowser }));
    expect(screen.queryByRole("button", { name: strings.workspaceTargetCommand.shareWithName })).toBeNull();
    await user.click(await screen.findByRole("button", { name: strings.chromeConnection.copyPrompt }));
    expect(await navigator.clipboard.readText()).toBe(provider === "chrome" ? `vrooli browser open --backend chrome --shared-tab ${ready.id}` : `${strings.workspaceTargetCommand.shareBrowserPrompt}\ndevice-control browser attach --session ${ready.id} --json`);
    expect(requests.mock.calls.some(([url]) => url.endsWith("/share"))).toBe(false);
    expect(requests.mock.calls.filter(([url]) => url.endsWith("/share-target"))).toHaveLength(provider === "chrome" ? 1 : 0);
  } finally {
    canvas.mockRestore();
  }
});

it("shares only with the open conversation and returns to the confirmed interrupted conversation", async () => {
  const ready = { ...defaultBrowser, availability: "ready", control_id: "idle-turn" };
  const agent = { ...ready, driver: "agent", control_id: "agent-turn", agent_run_id: "run-a" };
  const human = { ...ready, driver: "human", control_id: "human-turn", return_to_run_id: "run-a",
    return_actor_label: "Aquila test", return_actor_session_id: "owned-thread",
    lease_id: "human-lease", lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const returned = { ...agent, control_id: "returned-turn" };
  const calls: { action: string; selection: unknown; lease: string | null }[] = [];
  let current = ready;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  vi.stubGlobal("fetch", vi.fn(async (url: string, options: RequestInit) => {
    const action = url.split("/").at(-1)!;
    if (action === "target") return Response.json({ target: { provider: "browser", id: ready.id } });
    if (action === "frame") return new Response(new Uint8Array([1]));
    if (action === "history") return Response.json({ checkpoints: [] });
    if (action === "open" || action === "state") return Response.json(current);
    calls.push({ action, selection: JSON.parse(String(options.body)), lease: new Headers(options.headers).get("X-Browser-Target-Lease") });
    if (action === "share") current = agent;
    else if (action === "take-control") current = human;
    else if (action === "return") current = returned;
    else throw new Error(`Unexpected browser action: ${action}`);
    return Response.json(current);
  }));
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "owned-thread", name: "Aquila test" }} />);
  try {
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareBrowser }));
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareWithName }));
    expect(await screen.findByText(strings.workspaceTargetPicker.status.agentDriving)).toBeVisible();
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.takeControl }));
    await screen.findByRole("button", { name: strings.workspaceTargetCommand.returnToName });
    result.rerender(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "owned-thread", name: "Aquila test" }} handoffConversation={{ id: "another-thread", name: "Another agent" }} />);
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.returnToName }));
    expect(await screen.findByText(strings.workspaceTargetPicker.status.agentDriving)).toBeVisible();
    expect(calls).toEqual([
      { action: "share", selection: { control_id: "idle-turn", web_console_session_id: "owned-thread" }, lease: null },
      { action: "take-control", selection: { control_id: "agent-turn" }, lease: null },
      { action: "return", selection: { control_id: "human-turn", web_console_session_id: "owned-thread", run_id: "run-a" }, lease: "human-lease" },
    ]);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it.each(["browser", "emulator"])("reviews the %s checkpoint with compact agent attribution and returns to Live with End", async (kind) => {
  const user = userEvent.setup();
  const native = kind === "emulator";
  const target = native ? { id: "emulator-avd-test", name: "Android", kind } : defaultBrowser;
  if (native) localStorage.setItem("web-console.browser-workspace.last-target", `native:${target.id}`);
  const liveRole = native ? "region" : "group";
  const liveName = native ? strings.nativeDeviceWorkspace.liveDevice : "Live browser surface";
  const firstLabel = new RegExp(native ? strings.targetScreenshotHistory.action.agentConnected : strings.targetScreenshotHistory.action.navigation);
  const secondLabel = new RegExp(`${native ? strings.targetScreenshotHistory.action.tap : strings.targetScreenshotHistory.action.click} · ${strings.targetScreenshotHistory.status.withheld}`);
  const runId = "12345678-1234-4321-8123-123456789abc";
  const laterRunId = "87654321-1234-4321-8123-123456789abc";
  const agent = { ...target, availability: "ready", control_id: "agent-turn", driver: "agent", agent_run_id: runId };
  const first = { id: "first", agent_run_id: runId, action: native ? "attach" : "navigate", captured_at: "2026-11-28T16:00:00Z",
    width: 800, height: 600, availability: "available" };
  const second = { ...first, id: "second", agent_run_id: laterRunId, action: native ? "tap" : "click",
    captured_at: "2026-11-28T16:00:02Z", availability: "withheld" };
  let checkpoints = [first];
  let historyDenied = false;
  const create = vi.fn(() => "blob:owned-checkpoint");
  const revoke = vi.fn();
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = create;
    static revokeObjectURL = revoke;
  });
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  const fetch = vi.fn(async (url: string) => {
    if (url.endsWith("/history")) return historyDenied ? new Response(null, { status: 403 }) : Response.json({ checkpoints });
    if (url.endsWith("/history/first") || url.endsWith("/frame")) return new Response(new Uint8Array([1]), { headers: { "Content-Type": native ? "image/png" : "image/jpeg" } });
    return Response.json(agent);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    const activity = await screen.findByRole("button", { name: native ? strings.targetScreenshotHistory.title : strings.workspaceTargetCommand.agentActivity });
    fireEvent.click(activity);
    fireEvent.click(await screen.findByRole("button", { name: firstLabel }));
    expect(await screen.findByRole("img", { name: strings.targetScreenshotHistory.review.savedTargetScreen })).toHaveAttribute("src", "blob:owned-checkpoint");
    expect(screen.getByText(strings.workspaceTargetPicker.status.agentDriving)).toBeVisible();
    const review = within(screen.getByRole("figure", { name: strings.targetScreenshotHistory.review.figure }));
    expect(review.getByText(firstLabel)).toBeVisible();
    expect(review.getByRole("time")).toHaveAttribute("datetime", first.captured_at);
    const runDisclosure = review.getByText(strings.targetScreenshotHistory.actor.agentRun);
    expect(runDisclosure).toBeVisible();
    expect(review.getByText(runId)).not.toBeVisible();
    runDisclosure.focus();
    expect(runDisclosure).toHaveFocus();
    await user.click(runDisclosure);
    expect(review.getByText(runId)).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.workspaceTargetCommand.takeControl })).not.toBeInTheDocument();
    expect(screen.queryByRole(liveRole, { name: liveName })).not.toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "Android navigation" })).not.toBeInTheDocument();

    checkpoints = [first, second];
    const unavailable = await screen.findByRole("button", { name: secondLabel }, { timeout: 3_000 });
    expect(screen.getByRole("button", { name: firstLabel })).toHaveAttribute("aria-pressed", "true");
    expect(create).toHaveBeenCalledTimes(1);
    fireEvent.click(unavailable);
    expect(await screen.findByText(strings.targetScreenshotHistory.error.withheldByPolicy)).toBeVisible();
    expect(review.getByText(strings.targetScreenshotHistory.actor.agentRun)).toBeVisible();
    expect(review.queryByText(runId)).not.toBeInTheDocument();
    expect(review.getByText(laterRunId)).not.toBeVisible();
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/history/second"))).toBe(false);
    fireEvent.keyDown(unavailable, { key: "End" });
    if (native) expect(screen.getByRole("button", { name: strings.targetScreenshotHistory.live })).toHaveFocus();
    else {
      await waitFor(() => expect(screen.queryByRole("dialog", { name: strings.targetScreenshotHistory.title })).not.toBeInTheDocument());
      await waitFor(() => expect(activity).toHaveFocus());
    }
    expect(screen.getByRole(liveRole, { name: liveName })).toBeVisible();
    expect(screen.getByRole("button", { name: strings.workspaceTargetCommand.takeControl })).toBeVisible();
    expect(revoke).toHaveBeenCalledWith("blob:owned-checkpoint");

    if (!native) fireEvent.click(activity);
    fireEvent.click(await screen.findByRole("button", { name: secondLabel }));
    const reselected = within(screen.getByRole("figure", { name: strings.targetScreenshotHistory.review.figure }));
    await user.click(reselected.getByText(strings.targetScreenshotHistory.actor.agentRun));
    expect(reselected.getByText(laterRunId)).toBeVisible();
    historyDenied = true;
    await waitFor(() => expect(reselected.getByRole("status")).toHaveTextContent(strings.targetScreenshotHistory.empty.historyUnavailable), { timeout: 3_000 });
    expect(reselected.queryByText(strings.targetScreenshotHistory.actor.agentRun)).not.toBeInTheDocument();
    expect(reselected.queryByText(laterRunId)).not.toBeInTheDocument();
    expect(reselected.queryByRole("time")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: firstLabel })).not.toBeInTheDocument();
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("distinguishes a missing screenshot image from an expired entry and keeps keyboard access to Live", async () => {
  const user = userEvent.setup();
  const checkpoint = { id: "old", agent_run_id: "agent-run", action: "click", captured_at: "2026-11-28T16:00:00Z",
    width: 800, height: 600, availability: "available" };
  let checkpoints = [checkpoint];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/history")) return Response.json({ checkpoints });
    if (url.endsWith("/history/old")) return new Response(null, { status: 404 });
    return Response.json(defaultBrowser);
  }));
  render(<ManagedBrowserWorkspace onClose={() => undefined} />);

  const activity = await screen.findByRole("button", { name: strings.workspaceTargetCommand.agentActivity });
  await user.click(activity);
  const saved = await screen.findByRole("button", { name: new RegExp(strings.targetScreenshotHistory.action.click) });
  await user.click(saved);
  expect(await screen.findByText(strings.targetScreenshotHistory.error.screenshotUnavailable)).toBeVisible();
  expect(saved).toHaveFocus();
  expect(screen.queryByRole("img", { name: strings.targetScreenshotHistory.review.savedTargetScreen })).not.toBeInTheDocument();

  checkpoints = [];
  expect(await screen.findByText(strings.targetScreenshotHistory.error.expired, {}, { timeout: 3_000 })).toBeVisible();
  expect(saved).not.toBeInTheDocument();
  const live = screen.getByRole("button", { name: new RegExp(strings.targetScreenshotHistory.live) });
  expect(live).toHaveFocus();
  expect(live).toHaveAttribute("aria-pressed", "false");
  await user.keyboard("{Enter}");
  await waitFor(() => expect(screen.queryByRole("dialog", { name: strings.targetScreenshotHistory.title })).not.toBeInTheDocument());
  await waitFor(() => expect(activity).toHaveFocus());
  expect(screen.queryByRole("figure", { name: strings.targetScreenshotHistory.review.figure })).not.toBeInTheDocument();
});

it("opens the selected emulator, uses the owner lease and remembers it across viewer openings", async () => {
  const emulator = { id: "android-a01b02c03d04e05f", name: "Aquila Android", kind: "emulator", availability: "ready", driver: "idle", can_control: true, can_observe: true };
  const claimed = { ...emulator, driver: "human", control_id: "owner-lease-id", lease_id: "owner-lease-token",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const releases: (string | null)[] = [];
  const taps: unknown[] = [];
  let finishClaim!: (value: Response) => void;
  const claimResponse = new Promise<Response>((resolve) => { finishClaim = resolve; });
  let state = emulator;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 1080, height: 2400, close() {} })));
  const openStudio = vi.fn();
  vi.stubGlobal("open", openStudio);
  const calls = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/external-url?scenario=device-control")) return Response.json({ url: "https://studio.example.test" });
    if (url.endsWith("/browser/targets/default/open")) return Response.json(defaultBrowser);
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [defaultBrowser] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [emulator] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/state")) return Response.json(state);
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]), { headers: { "Content-Type": "image/png" } });
    if (url.endsWith("/claim")) {
      state = claimed;
      return claimResponse;
    }
    if (url.endsWith("/input")) {
      expect(new Headers(options.headers).get("X-Device-Target-Lease")).toBe("owner-lease-token");
      taps.push(JSON.parse(String(options.body)));
      return Response.json({});
    }
    if (url.endsWith("/release")) {
      releases.push(new Headers(options.headers).get("X-Device-Target-Lease"));
      state = emulator;
      return new Response(null, { status: 204 });
    }
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  const close = vi.fn();
  const first = render(<ManagedBrowserWorkspace onClose={close} />);
  try {
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetPicker.title.switch }));
    const choice = await screen.findByRole("button", { name: "Aquila Android", description: `${strings.workspaceTargetPicker.kind.emulator} ${strings.workspaceTargetPicker.status.connected}` });
    fireEvent.click(choice);
    expect(await screen.findByRole("region", { name: strings.nativeDeviceWorkspace.liveDevice })).toBeVisible();
    // The canvas is mounted but hidden until the first frame has decoded.
    const frame = await screen.findByLabelText(strings.nativeDeviceWorkspace.liveFrame);
    await waitFor(() => expect(frame).toBeVisible(), { timeout: 3000 });
    const control = await idleSurface(true);
    await selectTargetCommand(strings.workspaceTargetHeader.openStudio);
    expect(openStudio).toHaveBeenCalledWith("https://studio.example.test/devices/" + emulator.id, "_blank", "noopener,noreferrer");
    expect(calls.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(false);
    vi.spyOn(control, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 108, 240));
    for (const type of ["pointerdown", "pointerup"]) {
      const event = new MouseEvent(type, { bubbles: true, clientX: 36, clientY: 84, button: 0 });
      Object.defineProperties(event, { pointerId: { value: 1 }, isPrimary: { value: true } });
      fireEvent(control, event);
    }
    await waitFor(() => expect(calls.mock.calls.some(([url]) => url.endsWith("/claim"))).toBe(true));
    expect(taps).toEqual([]);
    await act(async () => { finishClaim(Response.json(claimed)); });
    await waitFor(() => expect(taps).toEqual([{ kind: "tap", x: 360, y: 840, width: 1080, height: 2400 }]));
    expect(await screen.findByText(strings.workspaceTargetPicker.status.youHaveControl)).toBeVisible();
    await selectTargetCommand(strings.workspaceTargetCommand.releaseControl);
    await waitFor(() => expect(releases).toEqual(["owner-lease-token"]));
    await idleSurface(true);
    first.unmount();

    render(<ManagedBrowserWorkspace onClose={close} />);
    expect(await screen.findByRole("region", { name: strings.nativeDeviceWorkspace.liveDevice })).toBeVisible();
    expect(calls.mock.calls.filter(([url]) => url.endsWith("/browser/targets/default/open"))).toHaveLength(1);
  } finally {
    canvas.mockRestore();
  }
});

it("shares Android with the selected conversation, takes it back, and returns the exact prior run", async () => {
  const id = "emulator-avd-00000000000000000000000000000001";
  localStorage.setItem("web-console.browser-workspace.last-target", `native:${id}`);
  const ready = { id, name: "Workspace Android", kind: "emulator", availability: "ready", driver: "idle", control_id: "idle-epoch" };
  const agent = { ...ready, driver: "agent", control_id: "agent-epoch", agent_run_id: "run-a" };
  const human = { ...ready, driver: "human", control_id: "human-epoch", return_to_run_id: "run-a",
    lease_id: "human-token", lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  let current = ready;
  const calls: { action: string; selection: unknown; lease: string | null }[] = [];
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 320, height: 640, close() {} })));
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    const action = url.split("/").at(-1)!;
    if (url.endsWith("/workspace/sessions/owned-session/target")) return Response.json({ target: { provider: "device", id } });
    if (action === "frame-stream") {
      const record = new Uint8Array(13);
      const header = new DataView(record.buffer);
      header.setUint32(0, 1);
      header.setUint32(4, 960);
      header.setUint32(8, 1920);
      return new Response(new ReadableStream({ start: (stream) => stream.enqueue(record) }), {
        headers: { "Content-Type": "application/octet-stream" },
      });
    }
    if (action === "history") return Response.json({ checkpoints: [] });
    if (action === "state") return Response.json(current);
    calls.push({ action, selection: JSON.parse(String(options.body)), lease: new Headers(options.headers).get("X-Device-Target-Lease") });
    if (action === "input") return new Response(null, { status: 204 });
    if (action === "share" || action === "return") current = agent;
    else if (action === "take-control") current = human;
    else throw new Error(`Unexpected Android action ${action}`);
    return Response.json(current);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined}
    conversation={{ id: "owned-session" }} handoffConversation={{ id: "owned-session", name: "Aquila test" }} />);
  try {
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareWithName }));
    const take = await screen.findByRole("button", { name: strings.workspaceTargetCommand.takeControl });
    await waitFor(() => expect(take).toBeEnabled());
    expect(screen.getByText(strings.workspaceTargetPicker.status.agentDriving)).toBeVisible();
    expect(screen.getByRole("button", { name: strings.nativeDeviceWorkspace.back })).toBeDisabled();
    fireEvent.click(take);
    expect(await screen.findByText(strings.workspaceTargetPicker.status.youHaveControl)).toBeVisible();
    const back = screen.getByRole("button", { name: strings.nativeDeviceWorkspace.back });
    const home = screen.getByRole("button", { name: strings.nativeDeviceWorkspace.home });
    await waitFor(() => expect(back).toBeEnabled());
    fireEvent.click(back);
    await waitFor(() => expect(home).toBeEnabled());
    fireEvent.click(home);
    await waitFor(() => expect(home).toBeEnabled());
    const frame = screen.getByLabelText(strings.nativeDeviceWorkspace.liveFrame);
    vi.spyOn(frame, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, width: 160, height: 320 } as DOMRect);
    const pointer = (type: string, x: number, y: number) => {
      const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: y, button: 0 });
      Object.defineProperties(event, { pointerId: { value: 1 }, isPrimary: { value: true } });
      fireEvent(frame, event);
    };
    pointer("pointerdown", 40, 230);
    pointer("pointerup", 40, 70);
    await waitFor(() => expect(calls.filter(({ action }) => action === "input")).toHaveLength(3));
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/frame"))).toBe(false);
    fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.returnToAgent }));
    expect(await screen.findByText(strings.workspaceTargetPicker.status.agentDriving)).toBeVisible();
    expect(back).toBeDisabled();
    expect(localStorage.getItem("web-console.browser-workspace.last-target.owned-session")).toBeNull();
    expect(calls).toEqual([
      { action: "share", selection: { control_id: "idle-epoch", web_console_session_id: "owned-session" }, lease: null },
      { action: "take-control", selection: { control_id: "agent-epoch" }, lease: null },
      { action: "input", selection: { kind: "back" }, lease: "human-token" },
      { action: "input", selection: { kind: "home" }, lease: "human-token" },
      { action: "input", selection: { kind: "swipe", x: 240, y: 1380, end_x: 240, end_y: 420,
        width: 960, height: 1920, duration_ms: expect.any(Number) }, lease: "human-token" },
      { action: "return", selection: { control_id: "human-epoch", web_console_session_id: "owned-session", run_id: "run-a" }, lease: "human-token" },
    ]);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it.each(["browser", "emulator"])("magnifies the observed %s frame without requesting control", async (kind) => {
  const native = kind === "emulator";
  const target = native ? { id: "android-inspection", name: "Android", kind } : defaultBrowser;
  if (native) localStorage.setItem("web-console.browser-workspace.last-target", `native:${target.id}`);
  const agent = { ...target, availability: "ready", driver: "agent", control_id: "agent-turn",
    agent_run_id: "active-agent", actor_label: "Navigation agent" };
  const user = userEvent.setup();
  const leaveWorkspace = vi.fn();
  const draw = vi.fn();
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext")
    .mockReturnValue({ drawImage: draw } as unknown as CanvasRenderingContext2D);
  const initialFrame = { width: native ? 320 : 1280, height: native ? 640 : 720, close() {} };
  const nextFrame = { width: initialFrame.height, height: initialFrame.width, close() {} };
  let displayedFrame = initialFrame;
  let frameUnavailable = false;
  vi.stubGlobal("createImageBitmap", vi.fn(async () => displayedFrame));
  const fetch = vi.fn(async (url: string, _options: RequestInit) => {
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return frameUnavailable ? new Response(null, { status: 503 }) : new Response(new Uint8Array([1]));
    return Response.json(agent);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={leaveWorkspace} />);
  try {
    await waitFor(() => {
      expect(screen.getByLabelText(native ? strings.nativeDeviceWorkspace.liveFrame : "Live browser frame")).toBeVisible();
    });
    const trigger = screen.getByRole("button", { name: strings.workspaceTargetHeader.options });
    await selectTargetCommand(strings.workspaceTargetCommand.inspectLive);
    const inspection = within(await screen.findByRole("dialog", { name: strings.liveScreenInspection.title }));
    expect(inspection.getByText(strings.workspaceTargetPicker.status.agentDrivingNamed)).toBeVisible();
    expect(inspection.getByText(strings.liveScreenInspection.readOnly)).toBeVisible();
    const mirror = inspection.getByLabelText(strings.liveScreenInspection.magnifiedLiveFrame);
    expect(mirror).toHaveAttribute("width", String(initialFrame.width));
    await user.click(inspection.getByRole("button", { name: strings.liveScreenInspection.zoomIn }));
    expect(inspection.getByLabelText("Live zoom")).toHaveTextContent("150%");
    await user.click(inspection.getByRole("button", { name: strings.liveScreenInspection.fitScreen }));
    expect(inspection.getByLabelText("Live zoom")).toHaveTextContent(strings.liveScreenInspection.fit);

    displayedFrame = nextFrame;
    await waitFor(() => expect(mirror).toHaveAttribute("width", String(nextFrame.width)));
    expect(draw).toHaveBeenCalledWith(nextFrame, 0, 0);
    fireEvent.pointerDown(mirror, { pointerId: 1, pointerType: "touch" });
    fireEvent.pointerUp(mirror, { pointerId: 1, pointerType: "touch" });
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog", { name: strings.liveScreenInspection.title })).not.toBeInTheDocument());
    expect(trigger).toHaveFocus();
    expect(screen.getByText(strings.workspaceTargetPicker.status.agentDrivingNamed)).toBeVisible();
    await selectTargetCommand(strings.workspaceTargetCommand.inspectLive);
    frameUnavailable = true;
    const unavailable = within(await screen.findByRole("dialog", { name: strings.liveScreenInspection.title }));
    expect(await unavailable.findByText(strings.liveScreenInspection.unavailable)).toBeVisible();
    expect(unavailable.queryByLabelText(strings.liveScreenInspection.magnifiedLiveFrame)).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog", { name: strings.liveScreenInspection.title })).not.toBeInTheDocument());
    expect(screen.getByRole("region", { name: "Browser & devices" })).toHaveFocus();
    expect(leaveWorkspace).not.toHaveBeenCalled();
    expect(fetch.mock.calls.filter(([url, options]) => options.method === "POST" && url !== "/api/v1/client-failures").map(([url]) => url))
      .toEqual(native ? [] : [expect.stringMatching(/\/default\/open$/)]);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("waits for owner-confirmed portrait geometry before sending browser input", async () => {
  const ready = { ...defaultBrowser, availability: "ready", url: "https://example.com/" };
  const claimed = {
    ...ready, driver: "human", control_id: "human-epoch", lease_id: "human-receipt",
    lease_expires_at: new Date(Date.now() + 30_000).toISOString(),
  };
  let portrait: { width: number; height: number } | undefined;
  let nextFrameIsPortrait = false;
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => nextFrameIsPortrait && portrait
    ? { width: portrait.width * 2, height: portrait.height * 2, close() {} }
    : { width: 1280, height: 720, close() {} }));
  const calls = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(ready);
    if (url.endsWith("/claim") || url.endsWith("/state")) return Response.json(claimed);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) {
      const frame = nextFrameIsPortrait && portrait ? portrait : { width: 1280, height: 720 };
      return new Response(new Uint8Array([1]), { headers: {
        "X-Browser-Frame-Width": String(frame.width), "X-Browser-Frame-Height": String(frame.height),
      } });
    }
    if (url.endsWith("/viewport")) {
      expect(options.method).toBe("POST");
      expect(new Headers(options.headers).get("X-Browser-Target-Lease")).toBe(claimed.lease_id);
      portrait = JSON.parse(String(options.body));
      expect(portrait!.width).toBeLessThan(portrait!.height);
      return Response.json(portrait);
    }
    if (url.endsWith("/input")) return Response.json({});
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  const result = render(<ManagedBrowserWorkspace onClose={() => undefined} />);
  try {
    const address = await screen.findByRole("textbox", { name: strings.workspaceBrowserNavigation.url });
    expect(address).not.toHaveAttribute("readonly");
    expect(screen.queryByRole("button", { name: strings.workspaceTargetCommand.fitToPhone })).not.toBeInTheDocument();
    fireEvent.keyDown(await idleSurface(), { key: "Enter" });
    const surface = screen.getByRole("group", { name: "Live browser surface" });
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    await selectTargetCommand(strings.workspaceTargetCommand.fitToPhone);
    expect(await screen.findByText("Resizing browser…")).toBeVisible();
    expect(surface).toHaveAttribute("aria-disabled", "true");
    fireEvent.keyDown(surface, { key: "A" });
    expect(calls.mock.calls.some(([url]) => url.endsWith("/input"))).toBe(false);

    nextFrameIsPortrait = true;
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetHeader.options }));
    expect(await screen.findByRole("menuitem", { name: strings.workspaceTargetCommand.desktopView })).toBeEnabled();
    expect(address).not.toHaveAttribute("readonly");
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it.each([
  ["browser_handoff_requires_turn", 403, strings.workspaceTargetError.browserNeedsTurn],
  ["browser_handoff_requires_origin", 422, strings.workspaceTargetError.browserOpenSiteBeforeSharing],
  ["permission_denied", 403, "Browser policy refused sharing"],
] as const)("shows owner-specific recovery for %s", async (code, status, message) => {
  const ready = { ...defaultBrowser, availability: "ready", control_id: "idle-turn" };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url.endsWith("/target")) return Response.json({ target: { provider: "browser", id: ready.id } });
    if (url.endsWith("/share")) return Response.json({ code, error: "Browser policy refused sharing" }, { status });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    return Response.json(ready);
  }));
  render(<ManagedBrowserWorkspace onClose={() => undefined} conversation={{ id: "thread", name: "Research" }} />);
  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareBrowser }));
  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetCommand.shareWithName }));
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByText(strings.workspaceTargetPicker.status.agentDriving)).toBeNull();
  canvas.mockRestore();
});

it("removes private inventory after access is revoked without trying to open a personal browser", async () => {
  let revoked = false;
  const requests = vi.fn(async (url: string) => {
    if (revoked) return new Response(null, { status: 403 });
    return Response.json({ targets: url.endsWith("/browser/targets") ? [defaultBrowser] : [] });
  });
  vi.stubGlobal("fetch", requests);
  render(<ManagedBrowserWorkspace startInPicker onClose={vi.fn()} />);
  const browser = await screen.findByRole("button", { name: "Default browser" });
  const refresh = screen.getByRole("button", { name: strings.workspaceTargetPicker.action.refresh });
  await waitFor(() => expect(refresh).toBeEnabled());
  revoked = true;
  fireEvent.click(refresh);
  await waitFor(() => expect(browser).not.toBeInTheDocument());
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.workspaceTargetError.inventoryRestricted);
  const inventory = requests.mock.calls.map(([url]) => new URL(url, window.location.href));
  expect(inventory.filter(({ pathname }) => pathname === "/api/v1/external-url").map(({ search }) => search))
    .toEqual(["?scenario=device-control"]);
  expect(inventory.filter(({ pathname }) => !["/api/v1/client-failures", "/api/v1/external-url"].includes(pathname) && !pathname.endsWith("/targets"))).toEqual([]);
});

it("takes an agent-driven browser on first tap and applies one click under the confirmed lease", async () => {
  let grant!: (response: Response) => void;
  const takeover = new Promise<Response>(resolve => { grant = resolve; });
  const agent = { ...defaultBrowser, availability: "ready", driver: "agent", control_id: "agent-turn", agent_run_id: "active-agent" };
  const claimed = { ...agent, driver: "human", lease_id: "human-lease", control_id: "human-turn",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext")
    .mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 1280, height: 720, close() {} })));
  const fetch = vi.fn(async (url: string, _options: RequestInit) => {
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/take-control")) return takeover;
    if (url.endsWith("/claim")) return Response.json(claimed);
    return Response.json(agent);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace onClose={() => {}} />);
  try {
    const surface = await screen.findByLabelText("Live browser surface");
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    const take = await screen.findByRole("button", { name: strings.workspaceTargetCommand.takeControl });
    expect(take.closest(".wc-browser-toolbar-shortcuts")).toBeNull();
    const overlay = await screen.findByTestId("agent-presentation");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 640, 360));
    const tap = { pointerId: 1, isPrimary: true, button: 0, clientX: 30, clientY: 40 };
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    fireEvent.keyDown(surface, { key: "a" });
    fireEvent.keyUp(surface, { key: "a" });
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/input"))).toBe(false);
    grant(Response.json(claimed));
    const inputs = () => fetch.mock.calls.filter(([url]) => url.endsWith("/input"));
    await waitFor(() => expect(inputs()).toHaveLength(2));
    expect(JSON.parse(String(inputs()[1]![1].body))).toMatchObject({ type: "keyboard", key: "a" });
    expect(fetch.mock.calls.find(([url]) => url.endsWith("/take-control"))?.[1].body).toBe(JSON.stringify({ control_id: "agent-turn" }));
    expect(JSON.parse(String(fetch.mock.calls.find(([url]) => url.endsWith("/input"))?.[1].body))).toMatchObject({ action: "click", x: 60, y: 80 });
    expect(screen.getByRole("button", { name: strings.workspaceTargetCommand.releaseControl })).toBeVisible();
    expect(take).not.toBeInTheDocument();
    expect(overlay).not.toBeInTheDocument();
    fireEvent.focus(window);
    fireEvent(document, new Event("visibilitychange"));
    fireEvent(window, new Event("online"));
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.endsWith("/claim"))).toHaveLength(1));
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("drives an owner Chrome share with atomic clicks, never a held button", async () => {
  const chrome = { id: "studio-chrome-share", name: strings.workspaceTargetPicker.chrome, provider: "chrome", availability: "ready", driver: "idle" };
  const claimed = { ...chrome, driver: "human", lease_id: "chrome-lease", control_id: "chrome-control",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 390, height: 844, close() {} })));
  const fetch = vi.fn(async (url: string, _options: RequestInit) => {
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [chrome] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/studio-chrome-share/open")) return Response.json(chrome);
    if (url.endsWith("/studio-chrome-share/state")) return Response.json(chrome);
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]), { headers: { "X-Browser-Frame-Width": "390", "X-Browser-Frame-Height": "844" } });
    if (url.endsWith("/claim")) return Response.json(claimed);
    if (url.endsWith("/input")) return Response.json({ status: "ok" });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace startInPicker onClose={() => undefined} />);
  try {
    const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
    fireEvent.click(within(picker).getByRole("button", { name: strings.workspaceTargetPicker.chrome }));
    const surface = await screen.findByLabelText("Live browser surface");
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 390, 844));
    const tap = { pointerId: 1, isPrimary: true, button: 0, clientX: 40, clientY: 60 };
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.endsWith("/input"))).toHaveLength(1));
    fireEvent.pointerDown(surface, { ...tap, pointerId: 2, clientX: 80, clientY: 120 });
    fireEvent.pointerUp(surface, { ...tap, pointerId: 2, clientX: 80, clientY: 120 });
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.endsWith("/input"))).toHaveLength(2));
    const actions = fetch.mock.calls.filter(([url]) => url.endsWith("/input"))
      .map(([, options]) => JSON.parse(String(options.body)).action);
    // The shared tab is driven like a personal attached tab: one atomic click
    // per gesture, never a pointer button held across two requests.
    expect(actions).toEqual(["click", "click"]);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("shows one address bar for an owner Chrome share and navigates it through the target route", async () => {
  const chrome = { id: "studio-chrome-nav", name: strings.workspaceTargetPicker.chrome, provider: "chrome", availability: "ready", driver: "idle", control_id: "chrome-control" };
  const claimed = { ...chrome, driver: "human", lease_id: "chrome-lease", lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 390, height: 844, close() {} })));
  const fetch = vi.fn(async (url: string, _options: RequestInit) => {
    if (url.endsWith("/browser/targets")) return Response.json({ targets: [chrome] });
    if (url.endsWith("/device/targets")) return Response.json({ targets: [] });
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/studio-chrome-nav/open")) return Response.json(chrome);
    if (url.endsWith("/studio-chrome-nav/state")) return Response.json(chrome);
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]), { headers: { "X-Browser-Frame-Width": "390", "X-Browser-Frame-Height": "844" } });
    if (url.endsWith("/claim")) return Response.json(claimed);
    if (url.endsWith("/navigate")) return Response.json({ url: "https://example.com/" });
    throw new Error(`Unexpected request ${url}`);
  });
  vi.stubGlobal("fetch", fetch);
  const result = render(<ManagedBrowserWorkspace startInPicker onClose={() => undefined} />);
  try {
    const picker = await screen.findByRole("region", { name: strings.workspaceTargetPicker.title.targets });
    fireEvent.click(within(picker).getByRole("button", { name: strings.workspaceTargetPicker.chrome }));
    const surface = await screen.findByLabelText("Live browser surface");
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    expect(result.container.querySelector(".wc-browser-toolbar-status")).toBeNull();
    // The managed pane owns the single address bar; the shared tab must not stack
    // a second, non-functional one over the live stream.
    const address = await screen.findByRole("textbox");
    expect(screen.getAllByRole("textbox")).toHaveLength(1);
    fireEvent.change(address, { target: { value: "https://example.com/" } });
    fireEvent.submit(address.closest("form")!);
    // A shared Chrome tab has no open-address route; navigation must use the
    // ordinary navigate route so the address bar can actually resolve.
    await waitFor(() => expect(fetch.mock.calls.some(([url]) => url.endsWith("/navigate"))).toBe(true));
    expect(fetch.mock.calls.some(([url]) => url.endsWith("/open-address"))).toBe(false);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("opens Studio from the signed-in picker without claiming or exporting a target", async () => {
  const open = vi.fn();
  const calls = vi.fn((url: string, options?: RequestInit) => {
    if (url.endsWith("/browser/targets")) return Promise.resolve(Response.json({ targets: [
      { ...defaultBrowser, id: "2151a60b-d1d5-4d4a-9206-456b5fcff9a1", availability: "ready" },
    ] }));
    if (url.endsWith("/device/targets")) return Promise.resolve(Response.json({ targets: [] }));
    if (url.endsWith("/external-url?scenario=device-control")) return Promise.resolve(Response.json({ url: "https://studio.example.test" }));
    throw new Error(`unexpected ${options?.method ?? "GET"} request: ${url}`);
  });
  vi.stubGlobal("open", open);
  vi.stubGlobal("fetch", calls);
  vi.mocked(getAccessToken).mockResolvedValue("signed-in");
  render(<ManagedBrowserWorkspace startInPicker onClose={vi.fn()} />);
  const launch = await screen.findByRole("button", { name: strings.workspaceTargetHeader.openStudio });
  expect(open).not.toHaveBeenCalled();
  fireEvent.click(launch);
  expect(open).toHaveBeenCalledWith("https://studio.example.test/live", "_blank", "noopener,noreferrer");
  expect(calls.mock.calls.every(([, options]) => (options?.method ?? "GET") === "GET")).toBe(true);
});

it("opens Studio from the desktop picker only through an explicit private launch", async () => {
  const open = vi.fn();
  const link = "http://abc23.localhost:49152/_vrooli/open#ABC23";
  const launches: RequestInit[] = [];
  const calls = vi.fn((url: string, options?: RequestInit) => {
    if (url.endsWith("/browser/targets") || url.endsWith("/device/targets")) return Promise.resolve(Response.json({ targets: [] }));
    if (url.endsWith("/private-browser/device-control") && options?.method === "POST") {
      launches.push(options);
      return Promise.resolve(Response.json({ url: link }));
    }
    throw new Error(`unexpected ${options?.method ?? "GET"} request: ${url}`);
  });
  vi.stubGlobal("desktop", { auth: { getLocalSessionToken: vi.fn().mockResolvedValue("local-proof") } });
  vi.stubGlobal("open", open);
  vi.stubGlobal("fetch", calls);
  render(<ManagedBrowserWorkspace startInPicker onClose={vi.fn()} />);
  const launch = await screen.findByRole("button", { name: strings.workspaceTargetHeader.openStudio });
  expect(launches).toHaveLength(0);
  await waitFor(() => { expect(launch).toBeEnabled(); });
  fireEvent.click(launch);
  await waitFor(() => { expect(open).toHaveBeenCalledWith(link, "_blank", "noopener,noreferrer"); });
  expect(launches).toHaveLength(1);
  expect(new Headers(launches[0]?.headers).get("X-Vrooli-Local-Session")).toBe("local-proof");
  expect(calls.mock.calls.some(([url]) => url.includes("external-url"))).toBe(false);
});

it("opens Studio directly from an empty local picker without signing in or creating a target", async () => {
  const open = vi.fn();
  const calls = vi.fn((url: string, options?: RequestInit) => {
    if (url.endsWith("/external-url?scenario=device-control")) return Promise.resolve(Response.json({ url: "http://localhost:31617" }));
    if (url.endsWith("/browser/targets") || url.endsWith("/device/targets")) return Promise.resolve(Response.json({ targets: [] }));
    throw new Error(`unexpected ${options?.method ?? "GET"} request: ${url}`);
  });
  vi.stubGlobal("open", open);
  vi.stubGlobal("fetch", calls);
  vi.mocked(getAccessToken).mockResolvedValue(null);
  render(<ManagedBrowserWorkspace startInPicker onClose={vi.fn()} />);
  const launch = await screen.findByRole("button", { name: strings.workspaceTargetHeader.openStudio });
  expect(open).not.toHaveBeenCalled();
  fireEvent.click(launch);
  expect(open).toHaveBeenCalledWith("http://localhost:31617/live", "_blank", "noopener,noreferrer");
  for (const [, options] of calls.mock.calls) {
    expect(options?.method ?? "GET").toBe("GET");
    expect(new Headers(options?.headers).has("Authorization")).toBe(false);
  }
});

it("returns to the pane options from the picker's leading arrow instead of closing", async () => {
  const calls = vi.fn((url: string) => {
    if (url.endsWith("/browser/targets") || url.endsWith("/device/targets")) return Promise.resolve(Response.json({ targets: [] }));
    throw new Error(`unexpected request: ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  vi.mocked(getAccessToken).mockResolvedValue(null);
  const onClose = vi.fn();
  const onBackToPaneOptions = vi.fn();
  render(<ManagedBrowserWorkspace startInPicker onClose={onClose} onBackToPaneOptions={onBackToPaneOptions} />);

  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetPicker.action.closePicker }));

  expect(onBackToPaneOptions).toHaveBeenCalledTimes(1);
  expect(onClose).not.toHaveBeenCalled();
});

it("still closes the pane from the picker's leading arrow when no pane options handler is given", async () => {
  const calls = vi.fn((url: string) => {
    if (url.endsWith("/browser/targets") || url.endsWith("/device/targets")) return Promise.resolve(Response.json({ targets: [] }));
    throw new Error(`unexpected request: ${url}`);
  });
  vi.stubGlobal("fetch", calls);
  vi.mocked(getAccessToken).mockResolvedValue(null);
  const onClose = vi.fn();
  render(<ManagedBrowserWorkspace startInPicker onClose={onClose} />);

  fireEvent.click(await screen.findByRole("button", { name: strings.workspaceTargetPicker.action.closePicker }));

  expect(onClose).toHaveBeenCalledTimes(1);
});

it("opens real tab history under one grant and traverses by entry ID, including repeated URLs", async () => {
  const ready = { ...defaultBrowser, availability: "ready", url: "https://example.test/", driver: "idle" };
  const claimed = { ...ready, driver: "human", lease_id: "history-grant", control_id: "history-control",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  let outdated = false;
  const moves: unknown[] = [];
  const requests = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(ready);
    if (url.endsWith("/claim") || url.endsWith("/state")) return Response.json(claimed);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame-stream")) return new Response(null, {status: 404});
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/navigation-history") || url.endsWith("/navigate")) {
      expect(new Headers(options.headers).get("X-Browser-Target-Lease")).toBe("history-grant");
      if (outdated) return Response.json({ code: "history_extension_outdated", error: "Conflict" }, { status: 409 });
      if (url.endsWith("/navigation-history")) return Response.json({ currentIndex: 2,
        entries: ["Older", "Previous", "Current", "Next"].map((title, i) => ({ title, url: ready.url, id: String(i + 1) })) });
      const move = JSON.parse(String(options.body));
      moves.push(move);
      if (move.operation === "go-back") return Response.json({ code: "navigation_unavailable", error: "Conflict" }, { status: 409 });
      return Response.json({ url: ready.url });
    }
    throw new Error("Unexpected request " + url);
  });
  vi.stubGlobal("fetch", requests);
  const result = render(<ManagedBrowserWorkspace onClose={vi.fn()} />);
  try {
    await idleSurface();
    const back = screen.getByRole("button", { name: strings.workspaceBrowserNavigation.back });
    fireEvent.contextMenu(back);
    const older = await screen.findByRole("menuitem", { name: "Older" });
    expect(screen.getAllByRole("menuitem").map(item => item.textContent)).toEqual(["Previous", "Older"]);
    expect(moves).toHaveLength(0);
    fireEvent.click(older);
    await waitFor(() => expect(moves).toEqual([{ operation: "traverse", entryId: "1" }]));
    const forward = screen.getByRole("button", { name: strings.workspaceTargetCommand.forward });
    await waitFor(() => expect(forward).toBeEnabled());
    fireEvent.contextMenu(forward);
    const next = await screen.findByRole("menuitem", { name: "Next" });
    fireEvent.keyDown(next, { key: "Escape" });
    expect(screen.queryByRole("menuitem")).toBeNull();
    fireEvent.click(back);
    expect(await screen.findByText(strings.workspaceBrowserNavigation.noEarlier)).toBeVisible();
    outdated = true;
    fireEvent.contextMenu(back);
    const guidance = await screen.findByText(strings.workspaceBrowserNavigation.historyExtensionOutdated);
    expect(guidance).toBeVisible();
    fireEvent.keyDown(guidance, { key: "Escape" });
    fireEvent.click(back);
    expect(await screen.findByText(strings.workspaceBrowserNavigation.historyExtensionOutdated)).toBeVisible();
    expect(requests.mock.calls.filter(([url]) => url.endsWith("/claim"))).toHaveLength(1);
  } finally {
    result.unmount();
    canvas.mockRestore();
  }
});

it("uses the current managed target lease for opening, viewing and closing the real popup", async () => {
  const ready = { ...defaultBrowser, availability: "ready", url: "https://example.test/", managed_extensions: { reader: "2" } };
  const claimed = { ...ready, driver: "human", lease_id: "popup-grant", control_id: "popup-control",
    lease_expires_at: new Date(Date.now() + 60_000).toISOString() };
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 800, height: 600, close() {} })));
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
  const actions: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith("/default/open")) return Response.json(ready);
    if (url.endsWith("/claim") || url.endsWith("/state")) return Response.json(claimed);
    if (url.endsWith("/history")) return Response.json({ checkpoints: [] });
    if (url.endsWith("/frame")) return new Response(new Uint8Array([1]));
    if (url.endsWith("/browser/hosts")) return Response.json({ hosts: [] });
    if (url.endsWith("/browser/extensions")) return Response.json({ extensions: [{ name: "Reader", id: "reader", popup: true }] });
    if (url.endsWith("/browser/targets/browser-default/extension-action")) {
      expect(new Headers(options.headers).get("X-Browser-Target-Lease")).toBe("popup-grant");
      const body = JSON.parse(String(options.body));
      expect(body.extension_id).toBe("reader");
      actions.push(body.action);
      return Response.json({ result: body.action === "open_popup" ? { opened: true } :
        body.action === "popup_frame" ? { image_base64: "YWJj", width: 300, height: 200 } : { closed: true } });
    }
    return new Response(null, { status: 404 });
  }));
  const view = render(<ManagedBrowserWorkspace onClose={vi.fn()} />);
  try {
    await idleSurface();
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.extensions }));
    fireEvent.click(await screen.findByRole("button", { name: /^Reader/ }));
    await screen.findByRole("img", { name: "Reader" });
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceBrowserNavigation.closeExtension }));
    await waitFor(() => expect(actions).toEqual(["open_popup", "popup_frame", "popup_close"]));
  } finally {
    view.unmount();
    canvas.mockRestore();
  }
});

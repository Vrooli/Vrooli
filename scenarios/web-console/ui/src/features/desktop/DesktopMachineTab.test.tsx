import { setLocale } from "../../i18n";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import type { DesktopReadiness, DesktopSession } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { renderWithProviders as render } from "../../test-utils";
import { DesktopMachineTab } from "./DesktopMachineTab";

type Body = Record<string, unknown>;
type FakeDataChannel = {
  label: string;
  readyState: string;
  onmessage?: (event: { data: string }) => void;
  send: (payload: string) => void;
};

/**
 * SOFTWARE SIMULATION ONLY. This transport-boundary fixture speaks the
 * existing Device Control/Bridge Connect-JSON shapes. It does not emulate a
 * physical desktop, Bridge node, WebRTC network, native input, or hardware.
 */
function installDesktopSoftwareStandIn() {
  const calls: Array<{ path: string; body: Body }> = [];
  const peers: FakePeer[] = [];
  const dataEvents: Array<{ kind: string; pointer?: { x: number; y: number }; clipboardBytes?: number }> = [];
  const simulatedStream = { id: "software-simulation-stream" } as unknown as MediaStream;
  let readiness: Body = { state: "READINESS_STATE_READY", clipboardAllowed: true, selectedDisplayId: "display-sim", displays: [{ id: "display-sim", width: 1920, height: 1080 }] };
  let nextClipboard = "software-simulation clipboard";
  let clipboardInput = "synthetic clipboard input";
  let revokeNextInput = false;
  let revocationSent = false;
  let sessionIndex = 0;
  let framePrivacy: "protected" | "unknown" | undefined;
  let previewPaused = false;
  let privacyReceipt: ((paused: boolean) => Promise<Body | Response>) | undefined;
  let leaseEpoch = 0;
  const expiry = () => new Date(Date.now() + 60_000).toISOString();
  const json = (value: Body) => new Response(JSON.stringify(value), { status: 200, headers: { "content-type": "application/json" } });

  class FakePeer {
    connectionState: RTCPeerConnectionState = "new";
    ontrack: ((event: RTCTrackEvent) => void) | null = null;
    onicecandidate: ((event: RTCPeerConnectionIceEvent) => void) | null = null;
    onconnectionstatechange: ((event: Event) => void) | null = null;
    ondatachannel: ((event: RTCDataChannelEvent) => void) | null = null;
    closed = false;
    localDescription?: RTCSessionDescriptionInit;
    remoteDescription?: RTCSessionDescriptionInit;
    dataChannel?: FakeDataChannel;

    constructor(_configuration?: RTCConfiguration) { peers.push(this); }
    createOffer = vi.fn(async () => ({ type: "offer", sdp: "simulated-offer" } as RTCSessionDescriptionInit));
    createDataChannel = vi.fn(() => ({ close: vi.fn() }));
    setLocalDescription = vi.fn(async (description?: RTCSessionDescriptionInit) => { this.localDescription = description; });
    setRemoteDescription = vi.fn(async (description: RTCSessionDescriptionInit) => {
      this.remoteDescription = description;
      this.dataChannel = {
        label: "data",
        readyState: "open",
        send: (payload) => {
          const message = JSON.parse(payload) as { kind: string; request: Body };
          const commandId = String(message.request.commandId ?? "");
          const action = message.request.action as { pointer?: { x?: number; y?: number } } | undefined;
          dataEvents.push({
            kind: message.kind,
            pointer: action?.pointer ? { x: Number(action.pointer.x), y: Number(action.pointer.y) } : undefined,
            clipboardBytes: message.kind === "clipboard" ? new TextEncoder().encode(String(message.request.text ?? "")).byteLength : undefined,
          });
          if (message.kind === "input" && revokeNextInput) {
            revokeNextInput = false;
            revocationSent = true;
            this.dataChannel?.onmessage?.({ data: JSON.stringify({ error: "stale_epoch" }) });
            return;
          }
          const receipt: Body = { commandId, outcome: 1 };
          if (message.kind === "clipboard" && message.request.direction === 2) receipt.text = nextClipboard;
          this.dataChannel?.onmessage?.({ data: JSON.stringify({ receipt }) });
        },
      };
      this.ondatachannel?.({ channel: this.dataChannel } as unknown as RTCDataChannelEvent);
      this.ontrack?.({ streams: [simulatedStream] } as unknown as RTCTrackEvent);
      this.connectionState = "connected";
      this.onconnectionstatechange?.(new Event("connectionstatechange"));
    });
    close = vi.fn(() => { this.closed = true; this.connectionState = "closed"; });
    emitConnectionState(state: RTCPeerConnectionState) {
      this.connectionState = state;
      this.onconnectionstatechange?.(new Event("connectionstatechange"));
    }
  }
  vi.stubGlobal("RTCPeerConnection", FakePeer as unknown as typeof RTCPeerConnection);
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    const body = init?.body ? JSON.parse(String(init.body)) as Body : {};
    calls.push({ path, body });
    const method = path.split("/").at(-1) ?? "";
    if (method === "GetReadiness") return json(readiness);
    if (method === "OpenSession") {
      sessionIndex += 1;
      const control = Boolean(body.control);
      const epoch = control ? ++leaseEpoch : 0;
      return json({
        ref: { sessionId: `simulation-session-${sessionIndex}`, surface: body.surface },
        leaseId: control ? `simulation-lease-${sessionIndex}` : "",
        leaseEpoch: String(epoch),
        selectedDisplayId: "display-sim",
        codec: "VP8",
        connectionState: "connecting",
        controller: control,
        previewPaused,
        expiresAt: expiry(),
        geometryRevision: "simulation-geometry",
      });
    }
    if (method === "TakeControl") return json({ ref: body.session, leaseId: `simulation-lease-takeover-${leaseEpoch + 1}`, leaseEpoch: ++leaseEpoch, selectedDisplayId: "display-sim", codec: "VP8", connectionState: "connecting", controller: true, previewPaused, expiresAt: expiry(), geometryRevision: "simulation-geometry" });
    if (method === "ReleaseControl") return json({ ref: body.session, leaseId: "", leaseEpoch: ++leaseEpoch, selectedDisplayId: "display-sim", codec: "VP8", connectionState: "connecting", controller: false, previewPaused, expiresAt: expiry() });
    if (method === "OpenChannel") return json({ grant: { channelId: "simulation-channel" }, routes: [] });
    if (method === "Signal") return json({ payload: btoa(JSON.stringify({ type: "answer", sdp: "simulated-answer" })) });
    if (method === "CloseChannel") return json({ closed: true });
    if (method === "CloseSession") return json({ closed: true });
    if (method === "SetPreviewPrivacy") {
      const paused = body.paused === true;
      const receipt = privacyReceipt ? await privacyReceipt(paused) : { paused };
      if (receipt instanceof Response) return receipt;
      if (receipt.paused === paused) previewPaused = paused;
      return json(receipt);
    }
    if (method === "ReadFrame") {
      if (!framePrivacy && !previewPaused) return json({ jpeg: "ZmFrZS1qcGVn" });
      return new Response(JSON.stringify({ code: "failed_precondition", message: previewPaused ? "desktop preview is paused by the controller"
        : framePrivacy === "protected" ? "desktop preview is hidden while a protected field has focus"
          : "desktop preview is waiting for reliable focus evidence",
      }), { status: 400, headers: { "content-type": "application/json" } });
    }
    if (method === "Input") return json({ outcome: "INPUT_OUTCOME_ACCEPTED" });
    if (method === "Clipboard") {
      if (body.direction === 1) nextClipboard = String(body.text ?? "");
      return json({ outcome: 1, text: nextClipboard });
    }
    return json({});
  }));

  return {
    calls,
    peers,
    dataEvents,
    simulatedStream,
    setReadiness(next: Body) { readiness = next; },
    setFramePrivacy(next?: "protected" | "unknown") { framePrivacy = next; },
    changePrivacyReceipt(next?: (paused: boolean) => Promise<Body | Response>) { privacyReceipt = next; },
    resetNativePrivacy() { previewPaused = false; },
    setClipboardInput(next: string) { clipboardInput = next; },
    revokeNextInput() { revokeNextInput = true; },
    get revocationSent() { return revocationSent; },
    clipboard: {
      readText: vi.fn(async () => clipboardInput),
      writeText: vi.fn(async (text: string) => { nextClipboard = text; }),
    },
  };
}

const ready = { state: 6, selectedDisplayId: "display-sim", displays: [{ id: "display-sim", width: 1920, height: 1080 }] } as unknown as DesktopReadiness;

// These tests assert the user-facing English labels and announcements.
beforeEach(async () => { await setLocale("en"); });

describe("DesktopMachineTab software stand-in", () => {
  afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

  it("waits for explicit Wayland open and rechecks the display after consent", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 4, reasonCode: "wayland_portal_consent_required", selectedDisplayId: "display-sim" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    const view = await screen.findByRole("button", { name: "View only" });
    expect(standIn.calls.some(call => call.path.endsWith("/OpenSession"))).toBe(false);
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, selectedDisplayId: "display-sim" });
    fireEvent.click(view);
    expect(await screen.findByRole("img", { name: "Selected desktop display" })).toBeVisible();
    expect(standIn.calls.filter(call => call.path.endsWith("/GetReadiness"))).toHaveLength(2);
    expect(standIn.calls.find(call => call.path.endsWith("/OpenSession"))?.body.control).toBe(false);
  });

  it("uses HTTPS frames and types through the selected lease without an ICE connection", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: "READINESS_STATE_READY", httpsFramesAllowed: true, selectedDisplayId: "display-sim" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    expect(await screen.findByRole("img", { name: "Selected desktop display" })).toHaveAttribute("src", "data:image/jpeg;base64,ZmFrZS1qcGVn");
    expect(standIn.peers).toHaveLength(0);
    expect(standIn.calls.find((call) => call.path.endsWith("/ReadFrame"))?.body.leaseEpoch).toBe("1");
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    const text = screen.getByLabelText("Type into the focused desktop field");
    fireEvent.change(text, { target: { value: "A@" } });
    fireEvent.click(screen.getByRole("button", { name: "Type on desktop" }));
    await waitFor(() => expect(standIn.calls.filter((call) => call.path.endsWith("/Input"))).toHaveLength(2));
    expect(text).toHaveValue("");
    expect(standIn.calls.find((call) => call.path.endsWith("/OpenSession"))?.body.ttlSeconds).toBe(900);
    expect(standIn.calls.some((call) => call.path.endsWith("/OpenChannel"))).toBe(false);
  });

  it("keeps the lease while owner privacy covers or resumes the desktop", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, selectedDisplayId: "display-sim" });
    standIn.setFramePrivacy("protected");
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByText("Preview hidden while a protected field has focus. You can still use the keyboard.");
    expect(screen.getByText("You have control")).toBeVisible();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Tab" }));
    await waitFor(() => expect(standIn.calls.some((call) => call.path.endsWith("/Input"))).toBe(true));
    standIn.setFramePrivacy("unknown");
    await screen.findByText("Preview hidden while desktop focus is verified.");
    standIn.setFramePrivacy();
    await screen.findByRole("img", { name: "Selected desktop display" });
    expect(screen.queryByText(/Preview hidden/)).not.toBeInTheDocument();
    expect(standIn.calls.filter((call) => call.path.endsWith("/OpenSession"))).toHaveLength(1);
  });

  it("pauses HTTPS polling until the operator shows a manually hidden preview", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, selectedDisplayId: "display-sim", reasonCode: "ready_manual_privacy" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByRole("img", { name: "Selected desktop display" });
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    expect(screen.queryByRole("button", { name: "Pause desktop capture" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Hide preview" }));
    expect(screen.getByText("Desktop preview hidden")).toBeVisible();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Enter full screen" }));
    expect(screen.getByText("Desktop preview hidden")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Enter" }));

    const frames = () => standIn.calls.filter((call) => call.path.endsWith("/ReadFrame")).length;
    const pausedFrames = frames();
    await waitFor(() => expect(standIn.calls.some((call) => call.path.endsWith("/Input"))).toBe(true));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 250)); });
    expect(frames()).toBe(pausedFrames);
    fireEvent.click(screen.getByRole("button", { name: "Show preview" }));
    await screen.findByRole("img", { name: "Selected desktop display" });
    expect(frames()).toBeGreaterThan(pausedFrames);
    expect(standIn.calls.filter((call) => call.path.endsWith("/OpenSession"))).toHaveLength(1);
  });

  it("waits for the exact controller pause before private typing and hides until resume is confirmed", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, previewPrivacyAllowed: true, selectedDisplayId: "display-sim" });
    let acknowledge: (receipt: Body) => void = () => undefined;
    const waitForReceipt = () => new Promise<Body>((resolve) => { acknowledge = resolve; });
    standIn.changePrivacyReceipt(waitForReceipt);
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByRole("img", { name: "Selected desktop display" });
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    fireEvent.click(screen.getByRole("button", { name: "Hide text" }));
    const field = screen.getByLabelText("Type into the focused desktop field");
    expect(screen.getByText("Pausing desktop capture…")).toBeVisible();
    expect(field).toBeDisabled();
    expect(screen.getByRole("button", { name: "Type on desktop" })).toBeDisabled();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();

    const commands = () => standIn.calls.filter((call) => call.path.endsWith("/SetPreviewPrivacy"));
    await waitFor(() => expect(commands()[0]?.body).toMatchObject({
      paused: true, leaseId: "simulation-lease-1", leaseEpoch: "1",
      session: { sessionId: "simulation-session-1", surface: { ownerScenario: "device-control", surfaceId: "desktop" } },
    }));
    await act(async () => { acknowledge({ paused: true }); });
    expect(await screen.findByText("Desktop capture paused. You can still use the keyboard.")).toBeVisible();
    expect(field).toBeEnabled();
    fireEvent.change(field, { target: { value: "F" } });
    fireEvent.click(screen.getByRole("button", { name: "Type on desktop" }));
    await waitFor(() => expect(standIn.calls.find((call) => call.path.endsWith("/Input"))?.body.action).toEqual({ key: { kind: 3, key: "F" } }));
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    expect(screen.queryByRole("form", { name: "Send text to the focused desktop field" })).not.toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();
    expect(screen.getByText("Desktop capture paused. You can still use the keyboard.")).toBeVisible();
    expect(commands()).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Resume desktop capture" }));
    expect(screen.getByText("Resuming desktop capture…")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    expect(screen.getByLabelText("Type into the focused desktop field")).toBeDisabled();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();
    await waitFor(() => expect(commands()[1]?.body).toMatchObject({ paused: false, leaseEpoch: "1" }));
    await act(async () => { acknowledge({ paused: false }); });
    await screen.findByRole("img", { name: "Selected desktop display" });
    expect(screen.getByText("You have control")).toBeVisible();
    expect(standIn.calls.filter((call) => call.path.endsWith("/OpenSession"))).toHaveLength(1);
  });

  it("keeps private entry unavailable after an unconfirmed pause and reapplies it before reconnect media", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, previewPrivacyAllowed: true, selectedDisplayId: "display-sim" });
    standIn.changePrivacyReceipt(async () => ({}));
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByRole("img", { name: "Selected desktop display" });
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    fireEvent.click(screen.getByRole("button", { name: "Hide text" }));

    expect(await screen.findByText("Desktop capture pause could not be confirmed. Private entry is unavailable.")).toBeVisible();
    expect(screen.getByLabelText("Type into the focused desktop field")).toBeDisabled();
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();
    standIn.changePrivacyReceipt();
    fireEvent.click(screen.getByRole("button", { name: "Retry pause" }));
    await screen.findByText("Desktop capture paused. You can still use the keyboard.");

    standIn.resetNativePrivacy();
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
    await waitFor(() => expect(standIn.calls.filter((call) => call.path.endsWith("/OpenSession"))).toHaveLength(2));
    await screen.findByText("Desktop capture paused. You can still use the keyboard.");
    const secondSession = standIn.calls.filter((call) => (call.body.session as Body | undefined)?.sessionId === "simulation-session-2");
    expect(secondSession[0]?.path).toMatch(/SetPreviewPrivacy$/);
    expect(secondSession[0]?.body.paused).toBe(true);
    expect(screen.queryByRole("img", { name: "Selected desktop display" })).not.toBeInTheDocument();
  });

  it("revokes local input when the owner rejects the privacy request's stale lease", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, previewPrivacyAllowed: true, selectedDisplayId: "display-sim" });
    standIn.changePrivacyReceipt(async () => new Response(JSON.stringify({
      code: "failed_precondition", message: "desktop lease epoch is stale",
    }), { status: 400, headers: { "content-type": "application/json" } }));
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByRole("img", { name: "Selected desktop display" });
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    fireEvent.click(screen.getByRole("button", { name: "Hide text" }));

    expect(await screen.findByText("Desktop control changed. Reopen the session to use the current lease.")).toBeVisible();
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.queryByLabelText("Type into the focused desktop field")).not.toBeInTheDocument();
    expect(standIn.calls.some((call) => call.path.endsWith("/Input"))).toBe(false);
  });

  it("uses layout key values and releases the same owner symbol when modifiers change", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, selectedDisplayId: "display-sim" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    await screen.findByText("You have control");
    const surface = screen.getByTestId("remote-desktop-screen");
    fireEvent.keyDown(surface, { key: "q", code: "KeyA" });
    fireEvent.keyDown(surface, { key: "Shift", code: "ShiftLeft", shiftKey: true });
    fireEvent.keyUp(surface, { key: "Q", code: "KeyA", shiftKey: true });
    fireEvent.keyDown(surface, { key: "Q", code: "KeyA", shiftKey: true });
    fireEvent.keyUp(surface, { key: "Shift", code: "ShiftLeft" });
    fireEvent.keyUp(surface, { key: "q", code: "KeyA" });
    fireEvent.keyDown(surface, { key: "Shift", code: "ShiftRight", shiftKey: true });
    fireEvent.keyDown(surface, { key: "1", code: "Digit1", shiftKey: true });
    fireEvent.keyUp(surface, { key: "1", code: "Digit1", shiftKey: true });
    fireEvent.keyUp(surface, { key: "Shift", code: "ShiftRight" });
    fireEvent.keyDown(surface, { key: "Q", code: "KeyA" });
    fireEvent.keyUp(surface, { key: "Q", code: "KeyA" });

    const keys = () => standIn.calls.filter((call) => call.path.endsWith("/Input")).map((call) => call.body.action);
    await waitFor(() => expect(keys()).toEqual([
      { key: { key: "q", kind: 1 } },
      { key: { key: "ShiftLeft", kind: 1 } },
      { key: { key: "q", kind: 2 } },
      { key: { key: "q", kind: 1 } },
      { key: { key: "ShiftLeft", kind: 2 } },
      { key: { key: "q", kind: 2 } },
      { key: { key: "ShiftRight", kind: 1 } },
      { key: { key: "ShiftRight", kind: 2 } },
      { key: { key: "1", kind: 3 } },
      { key: { key: "ShiftRight", kind: 1 } },
      { key: { key: "ShiftRight", kind: 2 } },
      { key: { key: "Q", kind: 3 } },
    ]));
  });

  it("requires clipboard consent and orders Unicode transfer before the paste chord", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, clipboardAllowed: true, sessionType: "x11", selectedDisplayId: "display-sim" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    fireEvent.click(await screen.findByRole("button", { name: "Keyboard" }));
    const input = await screen.findByLabelText("Type into the focused desktop field");
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: "星空 café" } });
    fireEvent.click(screen.getByRole("button", { name: "Type on desktop" }));
    expect(screen.queryByRole("button", { name: "Send via desktop clipboard" })).not.toBeInTheDocument();
    fireEvent.compositionEnd(input);
    fireEvent.click(screen.getByRole("button", { name: "Type on desktop" }));
    expect(standIn.calls.some((call) => call.path.endsWith("/Clipboard"))).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Send via desktop clipboard" }));
    await waitFor(() => expect(standIn.calls.filter((call) => call.path.endsWith("/Input"))).toHaveLength(3));
    const actions = standIn.calls.filter((call) => /\/(Clipboard|Input)$/.test(call.path));
    expect(actions[0]?.body).toMatchObject({ direction: 1, text: "星空 café" });
    expect(actions.slice(1).map((call) => call.body.action)).toEqual([
      { key: { kind: 1, key: "ControlLeft" } },
      { key: { kind: 3, key: "v" } },
      { key: { kind: 2, key: "ControlLeft" } },
    ]);
    expect(input).toHaveValue("");
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    expect(screen.getByLabelText("Last confirmed desktop action")).toHaveTextContent("Text sent");
    expect(screen.getByLabelText("Last confirmed desktop action")).not.toHaveTextContent("星空");
  });

  it("reopens through the owner and keeps the fullscreen composition", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 6, httpsFramesAllowed: true, selectedDisplayId: "display-sim" });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);
    fireEvent.click(await screen.findByRole("button", { name: "Open with control" }));
    fireEvent.click(await screen.findByRole("button", { name: "Enter full screen" }));
    fireEvent.click(screen.getByRole("button", { name: "Extend session" }));
    await waitFor(() => expect(screen.getByText("You have control")).toBeVisible());
    expect(screen.getByRole("dialog")).toBeVisible();
    const calls = standIn.calls.filter(({ path }) => /\/(CloseSession|OpenSession)$/.test(path));
    expect(calls.map(({ path }) => path.split("/").at(-1))).toEqual(["OpenSession", "CloseSession", "OpenSession"]);
    expect(calls[2]?.body).toMatchObject({ control: true, ttlSeconds: 900 });
  });

  it("presents permission refusal and requires fresh owner readiness before opening", async () => {
    const standIn = installDesktopSoftwareStandIn();
    standIn.setReadiness({ state: 4, reasonCode: "permission_required", recovery: "Grant desktop permission before opening." });
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: standIn.clipboard });
    render(<DesktopMachineTab nodeId="software-simulation-node" />);

    expect(await screen.findByText("Grant desktop permission before opening.")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "permission-blocked");
    expect(screen.queryByRole("button", { name: "Open with control" })).not.toBeInTheDocument();
    expect(standIn.calls.some((call) => call.path.endsWith("/OpenSession"))).toBe(false);

    standIn.setReadiness(ready as unknown as Body);
    fireEvent.click(screen.getByRole("button", { name: "Check readiness" }));
    expect(await screen.findByRole("button", { name: "Open with control" })).toBeInTheDocument();
    expect(standIn.calls.filter((call) => call.path.endsWith("/GetReadiness"))).toHaveLength(2);
    expect(standIn.calls.some((call) => call.path.endsWith("/OpenSession"))).toBe(false);
  });

  it.each([375, 1280])("exercises the production DesktopMachineTab caller at %i px (SOFTWARE SIMULATION)", async (width) => {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ x: 0, y: 0, left: 0, top: 0, right: 320, bottom: 180, width: 320, height: 180, toJSON: () => ({}) });
    const standIn = installDesktopSoftwareStandIn();
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: standIn.clipboard });
    const { container } = render(<div style={{ width }}><DesktopMachineTab nodeId="software-simulation-node" /></div>);

    await screen.findByRole("button", { name: "Open with control" });
    fireEvent.click(screen.getByRole("button", { name: "View only" }));
    await screen.findByRole("button", { name: "Take control" });
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "observe");
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    const video = await screen.findByLabelText("Selected desktop display");
    await waitFor(() => expect((video as HTMLVideoElement).srcObject).toBe(standIn.simulatedStream));
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "controlling");
    expect(screen.getByRole("group", { name: "Desktop input mode" })).toBeVisible();
    const viewport = screen.getByTestId("remote-desktop-screen");
    fireEvent.pointerDown(viewport, { pointerId: 4, pointerType: "mouse", clientX: 70, clientY: 60, button: 0 });
    fireEvent.pointerUp(viewport, { pointerId: 4, pointerType: "mouse", clientX: 70, clientY: 60, button: 0 });
    await waitFor(() => expect(standIn.calls.some((call) => call.path.endsWith("/Signal"))).toBe(true));
    await waitFor(() => expect(standIn.dataEvents.some((event) => event.kind === "input")).toBe(true));
    const pointerEvent = standIn.dataEvents.find((event) => event.kind === "input" && event.pointer);
    expect(pointerEvent?.pointer?.x).toBeGreaterThanOrEqual(0);
    expect(pointerEvent?.pointer?.x).toBeLessThan(1920);
    expect(pointerEvent?.pointer?.y).toBeGreaterThanOrEqual(0);
    expect(pointerEvent?.pointer?.y).toBeLessThan(1080);
    expect(standIn.calls.some((call) => call.path.endsWith("/Input"))).toBe(false); // synthetic data-channel acknowledgement

    fireEvent.click(screen.getByRole("button", { name: "Release control" }));
    await waitFor(() => expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "observe"));
    expect(standIn.calls.some((call) => call.path.endsWith("/ReleaseControl"))).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    await waitFor(() => expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "controlling"));
    act(() => { standIn.peers.at(-1)?.emitConnectionState("disconnected"); });
    expect(await screen.findByText("Desktop connection lost. Reconnect to start a new session and lease.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
    await waitFor(() => expect(standIn.peers.length).toBeGreaterThanOrEqual(2));
    await waitFor(() => expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "controlling"));
    expect(standIn.calls.some((call) => call.path.endsWith("/CloseChannel"))).toBe(true);
    expect(standIn.calls.some((call) => call.path.endsWith("/CloseSession"))).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    expect(screen.getByText("Connection details").closest("details")).not.toHaveAttribute("open");
    expect(screen.getByLabelText("Desktop transport statistics")).toHaveTextContent("VP8");

    standIn.revokeNextInput();
    const reconnectedViewport = screen.getByTestId("remote-desktop-screen");
    fireEvent.pointerDown(reconnectedViewport, { pointerId: 5, pointerType: "mouse", clientX: 70, clientY: 60, button: 0 });
    await waitFor(() => expect(standIn.revocationSent).toBe(true));
    await waitFor(() => expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked"));
    fireEvent.click(screen.getByRole("button", { name: "Close session" }));
    await waitFor(() => expect(standIn.calls.filter((call) => call.path.endsWith("/CloseSession")).length).toBeGreaterThanOrEqual(2));
    expect(standIn.calls.some((call) => call.path.includes("device_control.v1.desktop.DesktopSessionService"))).toBe(true);
    expect(standIn.calls.some((call) => call.path.includes("vrooli_bridge.v1.interactive.InteractiveDesktopService"))).toBe(true);
    expect(container.querySelector("[data-testid=workspace-surface-pane]")).toHaveAttribute("data-surface-owner", "device-control");
    expect(standIn.calls.map(({ path }) => path).join("\n")).not.toMatch(/https?:\/\/|sdp|clipboard payload/i);
  });
});

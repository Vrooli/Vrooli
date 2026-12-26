import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanupDesktopOpenFailure, createBridgeInteractiveTransport, createDesktopPeer, createDesktopSessionTransport, DesktopPreviewPrivacyError, projectDesktopPeerState } from "./desktopTransport";

describe("desktop transport", () => {
  it("uses same-origin typed control-plane paths without node URLs", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ state: 6 }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await createDesktopSessionTransport().readiness({ surface: {} });
    expect(fetchMock).toHaveBeenCalledWith(
      "/vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness",
      expect.objectContaining({ credentials: "same-origin" }),
    );
    expect(JSON.stringify(fetchMock.mock.calls[0])).not.toContain("ssh");
    vi.unstubAllGlobals();
  });

  it("keeps the owner token on the local Web Console origin and refuses redirects", async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json({ state: 6 }));
    const getLocalSessionToken = vi.fn().mockResolvedValue("local-fixture");
    vi.stubGlobal("fetch", fetchMock);
    window.desktop = { auth: { getLocalSessionToken } } as unknown as NonNullable<Window["desktop"]>;
    try {
      await expect(createDesktopSessionTransport("https://other.test").readiness({})).rejects.toThrow("Same-origin");
      expect(fetchMock).not.toHaveBeenCalled();
      expect(getLocalSessionToken).not.toHaveBeenCalled();
      await createDesktopSessionTransport().readiness({});
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const init = fetchMock.mock.calls[0]?.[1];
      if (!init) throw new Error("Missing request options");
      expect(init.redirect).toBe("error");
      expect(init.cache).toBe("no-store");
      expect(new Headers(init.headers).get("X-Vrooli-Local-Session")).toBe("local-fixture");
    } finally {
      delete window.desktop;
      vi.unstubAllGlobals();
    }
  });

  it("routes SDP signaling through the same-origin Device Control service", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ accepted: true }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await createDesktopSessionTransport().signal({ payload: "offer" });
    expect(fetchMock).toHaveBeenCalledWith(
      "/vrooli.device_control.v1.desktop.DesktopSessionService/Signal",
      expect.objectContaining({ credentials: "same-origin" }),
    );
    vi.unstubAllGlobals();
  });

  it("routes channel admission and signaling through the same-origin Bridge service", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ accepted: true }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await createBridgeInteractiveTransport("/api/v1/desktop-bridge").signal({ requestId: "r1" });
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/desktop-bridge/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/Signal",
      expect.objectContaining({ credentials: "same-origin" }),
    );
    vi.unstubAllGlobals();
  });

  it("cleans up a session and Bridge grant when peer setup fails", async () => {
    const bridgeClose = vi.fn().mockResolvedValue(undefined);
    const sessionClose = vi.fn().mockResolvedValue({ closed: true });
    const session = { ref: { sessionId: "session-1" } } as never;
    await cleanupDesktopOpenFailure({ close: bridgeClose }, { close: sessionClose }, { channelId: "channel-1" }, session);
    expect(bridgeClose).toHaveBeenCalledWith({ grant: { channelId: "channel-1" }, reason: "web_console_open_failed" });
    expect(sessionClose).toHaveBeenCalledWith({ session: { sessionId: "session-1" }, reason: "web_console_open_failed" });
  });

  it("maps every DesktopSessionService method to its typed path", async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ closed: true }), { status: 200 })));
    vi.stubGlobal("fetch", fetchMock);
    const t = createDesktopSessionTransport();
    await t.open({});
    await t.attachViewer({});
    await t.takeControl({});
    await t.releaseControl({});
    await t.readFrame?.({});
    await t.input({});
    await t.clipboard({});
    await t.close({});
    const paths = fetchMock.mock.calls.map((c) => c[0] as string);
    const base = "/vrooli.device_control.v1.desktop.DesktopSessionService/";
    expect(paths).toEqual([
      `${base}OpenSession`,
      `${base}AttachViewer`,
      `${base}TakeControl`,
      `${base}ReleaseControl`,
      `${base}ReadFrame`,
      `${base}Input`,
      `${base}Clipboard`,
      `${base}CloseSession`,
    ]);
    vi.unstubAllGlobals();
  });

  it("maps Bridge channel open and close to their typed paths", async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ ok: true }), { status: 200 })));
    vi.stubGlobal("fetch", fetchMock);
    const t = createBridgeInteractiveTransport();
    await t.open({});
    await t.close({});
    const paths = fetchMock.mock.calls.map((c) => c[0] as string);
    expect(paths).toEqual([
      "/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/OpenChannel",
      "/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/CloseChannel",
    ]);
    vi.unstubAllGlobals();
  });

  it("explains a desktop readiness failure through Bridge", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("nope", { status: 503 })));
    await expect(createDesktopSessionTransport("/api/v1/desktop/local").readiness({})).rejects.toThrow("Web Console could not reach this machine’s desktop service through Bridge.");
    await expect(createBridgeInteractiveTransport().open({})).rejects.toMatchObject({ status: 503, message: "Desktop channel OpenChannel failed" });
    vi.unstubAllGlobals();
  });

  it("distinguishes a reaped desktop session from a proxy error or unconfirmed cleanup", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ code: "not_found", message: "desktop session is not open" }), { status: 404, headers: { "X-Desktop-Error-Code": "desktop_session_absent" } }))
      .mockResolvedValueOnce(new Response("not found", { status: 404 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ code: "failed_precondition", message: "target contract is incompatible" }), { status: 400 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({}), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const transport = createDesktopSessionTransport();
    const request = { session: { sessionId: "expired" } };
    await expect(transport.close(request)).resolves.toEqual({ closed: false, alreadyAbsent: true });
    await expect(transport.close(request)).rejects.toMatchObject({ status: 404, message: "Desktop CloseSession failed" });
    await expect(transport.close(request)).rejects.toMatchObject({ status: 400, code: "failed_precondition", message: "target contract is incompatible" });
    await expect(transport.close(request)).rejects.toThrow("did not confirm desktop session closure");
    vi.unstubAllGlobals();
  });

  it("retries the same close after the owner reports in-flight cleanup", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ code: "failed_precondition", message: "desktop input cleanup is pending" }), { status: 400, headers: { "X-Desktop-Error-Code": "desktop_cleanup_pending" } }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ closed: true }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const request = { session: { sessionId: "closing" }, reason: "user_revoked" };
    await expect(createDesktopSessionTransport().close(request)).resolves.toEqual({ closed: true });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[0]).toEqual(fetchMock.mock.calls[1]);
    vi.unstubAllGlobals();
  });

  it("revokes a viewer-only lease without treating a clipboard refusal as revocation", async () => {
    const refusal = (message: string) => Response.json({ code: "permission_denied", message }, { status: 403 });
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(refusal("desktop session is viewer-only"))
      .mockResolvedValueOnce(refusal("desktop clipboard is unavailable")));
    const transport = createDesktopSessionTransport();
    await expect(transport.input({})).rejects.toMatchObject({ reason: "revoked" });
    await expect(transport.clipboard({})).rejects.toMatchObject({ status: 403, code: "permission_denied" });
    vi.unstubAllGlobals();
  });

  it("surfaces only typed owner privacy responses as recoverable preview pauses", async () => {
    const refusal = (message: string) => new Response(JSON.stringify({ code: "failed_precondition", message }), { status: 400 });
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(refusal("desktop preview is hidden while a protected field has focus"))
      .mockResolvedValueOnce(refusal("desktop preview is waiting for reliable focus evidence"))
      .mockResolvedValueOnce(refusal("target contract is incompatible")));
    const transport = createDesktopSessionTransport();
    await expect(transport.readFrame?.({})).rejects.toEqual(new DesktopPreviewPrivacyError("protected"));
    await expect(transport.readFrame?.({})).rejects.toMatchObject({ reason: "unknown" });
    await expect(transport.readFrame?.({})).rejects.toMatchObject({ status: 400, code: "failed_precondition", message: "target contract is incompatible" });
    vi.unstubAllGlobals();
  });
});

describe("controller preview privacy", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("requires a matching pause or resume receipt with explicit presence", async () => {
    const fetch = vi.fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(Response.json({ paused: true }))
      .mockResolvedValueOnce(Response.json({ paused: false }))
      .mockResolvedValueOnce(Response.json({}))
      .mockResolvedValueOnce(Response.json({ paused: true }));
    vi.stubGlobal("fetch", fetch);
    const transport = createDesktopSessionTransport();
    const binding = { session: undefined, leaseId: "lease-1", leaseEpoch: 3n };
    await expect(transport.setPreviewPrivacy({ ...binding, paused: true })).resolves.toEqual({ paused: true });
    await expect(transport.setPreviewPrivacy({ ...binding, paused: false })).resolves.toEqual({ paused: false });
    await expect(transport.setPreviewPrivacy({ ...binding, paused: false })).rejects.toThrow("did not confirm");
    await expect(transport.setPreviewPrivacy({ ...binding, paused: false })).rejects.toThrow("did not confirm");
    expect(fetch.mock.calls[1]?.[0]).toMatch(/\/SetPreviewPrivacy$/);
    const body = fetch.mock.calls[1]?.[1]?.body;
    if (typeof body !== "string") throw new Error("Missing request body");
    expect(JSON.parse(body)).toEqual({ leaseId: "lease-1", leaseEpoch: "3", paused: false });
  });

  it("recognizes the exact owner pause when reading a frame", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(
      { code: "failed_precondition", message: "desktop preview is paused by the controller" },
      { status: 400 },
    )));
    await expect(createDesktopSessionTransport().readFrame?.({})).rejects.toMatchObject({ reason: "paused" });
  });
});

describe("createDesktopPeer", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  function installMockPeerConnection() {
    const instances: FakePeerConnection[] = [];
    class FakePeerConnection {
      config: unknown;
      connectionState: RTCPeerConnectionState = "new";
      ontrack: ((event: unknown) => void) | null = null;
      onicecandidate: ((event: unknown) => void) | null = null;
      onconnectionstatechange: ((event: unknown) => void) | null = null;
      ondatachannel: ((event: unknown) => void) | null = null;
      localDescription: unknown;
      remoteDescription: unknown;
      closed = false;
      constructor(config?: unknown) {
        this.config = config;
        instances.push(this);
      }
      createOffer = vi.fn().mockResolvedValue({ type: "offer", sdp: "x" });
      negotiationChannel = { close: vi.fn() };
      createDataChannel = vi.fn(() => this.negotiationChannel);
      setLocalDescription = vi.fn((d: unknown) => { this.localDescription = d; return Promise.resolve(); });
      setRemoteDescription = vi.fn((d: unknown) => { this.remoteDescription = d; return Promise.resolve(); });
      close = vi.fn(() => { this.closed = true; });
    }
    vi.stubGlobal("RTCPeerConnection", FakePeerConnection as unknown as typeof RTCPeerConnection);
    return () => {
      const instance = instances[0];
      if (!instance) throw new Error("Missing test peer");
      return instance;
    };
  }

  it("keeps connecting separate from disconnected and preserves terminal peer states", () => {
    expect(projectDesktopPeerState("new")).toBe("connecting");
    expect(projectDesktopPeerState("connecting")).toBe("connecting");
    expect(projectDesktopPeerState("connected")).toBe("connected");
    expect(projectDesktopPeerState("disconnected")).toBe("disconnected");
    expect(projectDesktopPeerState("failed")).toBe("failed");
    expect(projectDesktopPeerState("closed")).toBe("closed");
  });

  it("configures ICE servers only for routes with a url and forwards track streams", () => {
    const firstPeer = installMockPeerConnection();
    const onStream = vi.fn();
    const onState = vi.fn();
    createDesktopPeer(onStream, undefined, [{ url: "turn:a" }, { url: "" }, { username: "u" }], onState);
    const pc = firstPeer();
    expect((pc.config as { iceServers: unknown[] }).iceServers).toEqual([{ urls: "turn:a", username: undefined, credential: undefined }]);

    const stream = { id: "s" } as unknown as MediaStream;
    pc.ontrack?.({ streams: [stream] });
    expect(onStream).toHaveBeenCalledWith(stream);

    pc.connectionState = "connected";
    pc.onconnectionstatechange?.({});
    expect(onState).toHaveBeenCalledWith("connected");
    pc.connectionState = "connecting";
    pc.onconnectionstatechange?.({});
    expect(onState).toHaveBeenCalledWith("connecting");
    pc.connectionState = "disconnected";
    pc.onconnectionstatechange?.({});
    expect(onState).toHaveBeenCalledWith("disconnected");
  });

  it("omits the config entirely when no route carries a url", () => {
    const firstPeer = installMockPeerConnection();
    createDesktopPeer(vi.fn(), undefined, []);
    expect(firstPeer().config).toBeUndefined();
  });

  it("delivers text and binary UTF-8 data-channel messages and ignores non-data channels", () => {
    const firstPeer = installMockPeerConnection();
    const onData = vi.fn();
    createDesktopPeer(vi.fn(), undefined, [], undefined, onData);
    const pc = firstPeer();

    pc.ondatachannel?.({ channel: { label: "other" } });
    const dataChannel: { label: string; onmessage?: (m: unknown) => void } = { label: "data" };
    pc.ondatachannel?.({ channel: dataChannel });
    dataChannel.onmessage?.({ data: "hello" });
    const bytes = new TextEncoder().encode("réponse");
    const binaryMessage = new Uint8Array(bytes.length);
    binaryMessage.set(bytes);
    dataChannel.onmessage?.({ data: binaryMessage.buffer });
    expect(onData).toHaveBeenNthCalledWith(1, "hello");
    expect(onData).toHaveBeenNthCalledWith(2, "réponse");
  });

  it("negotiates an offer/answer and relays ICE candidates through the signal", async () => {
    const firstPeer = installMockPeerConnection();
    const onIce = vi.fn();
    const peer = createDesktopPeer(vi.fn(), onIce, []);
    const pc = firstPeer();

    const sendIce = vi.fn().mockResolvedValue(undefined);
    const sendOffer = vi.fn().mockResolvedValue({ type: "answer", sdp: "y" });
    await peer.connect({ sendOffer, sendIce });
    expect(pc.createDataChannel).toHaveBeenCalledWith("desktop-negotiation");
    expect(pc.createDataChannel.mock.invocationCallOrder[0]).toBeLessThan(pc.createOffer.mock.invocationCallOrder[0] ?? 0);
    expect(pc.createOffer).toHaveBeenCalledWith({ offerToReceiveVideo: true, offerToReceiveAudio: false });
    expect(pc.localDescription).toEqual({ type: "offer", sdp: "x" });
    expect(pc.remoteDescription).toEqual({ type: "answer", sdp: "y" });
    pc.ondatachannel?.({ channel: { label: "data" } });
    expect(pc.negotiationChannel.close).toHaveBeenCalledOnce();

    pc.onicecandidate?.({ candidate: { toJSON: () => ({ candidate: "c" }) } });
    expect(onIce).toHaveBeenCalled();
    expect(sendIce).toHaveBeenCalledWith({ candidate: "c" });
  });

  it("sendData waits for an open channel then writes the payload", async () => {
    const firstPeer = installMockPeerConnection();
    const peer = createDesktopPeer(vi.fn(), undefined, []);
    const pc = firstPeer();
    const send = vi.fn();
    const channel: { label: string; readyState: string; send: typeof send; onmessage?: unknown } = { label: "data", readyState: "connecting", send };
    pc.ondatachannel?.({ channel });
    const promise = peer.sendData("payload");
    channel.readyState = "open";
    await expect(promise).resolves.toBe(true);
    expect(send).toHaveBeenCalledWith("payload");
  });

  it("holds early candidates until the owner accepts the offer", async () => {
    const firstPeer = installMockPeerConnection();
    const peer = createDesktopPeer(vi.fn());
    const pc = firstPeer();
    const sendIce = vi.fn().mockResolvedValue(undefined);
    await peer.connect({
      sendOffer: () => {
        pc.onicecandidate?.({ candidate: { toJSON: () => ({ candidate: "before-answer" }) } });
        expect(sendIce).not.toHaveBeenCalled();
        return Promise.resolve({ type: "answer", sdp: "answer" });
      },
      sendIce,
    });
    expect(sendIce).toHaveBeenCalledWith({ candidate: "before-answer" });
    expect(sendIce).toHaveBeenCalledTimes(1);
    peer.close();
  });

  it("sendData returns false when the channel reports closed", async () => {
    const firstPeer = installMockPeerConnection();
    const peer = createDesktopPeer(vi.fn(), undefined, []);
    const pc = firstPeer();
    const channel = { label: "data", readyState: "closed", send: vi.fn() };
    pc.ondatachannel?.({ channel });
    await expect(peer.sendData("x")).resolves.toBe(false);
  });

  it("close detaches handlers and closes the connection", () => {
    const firstPeer = installMockPeerConnection();
    const peer = createDesktopPeer(vi.fn(), undefined, []);
    const pc = firstPeer();
    peer.close();
    expect(pc.closed).toBe(true);
    expect(pc.ontrack).toBeNull();
    expect(pc.onicecandidate).toBeNull();
    expect(pc.ondatachannel).toBeNull();
  });
});

import { newRequestId } from "../../lib/requestId";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { DesktopReadiness, DesktopSession } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { DesktopPane, type DesktopPreviewChange } from "./DesktopPane";
import { canSendDesktopInput, desktopLeaseExpiresAt } from "./WorkspaceSurface";
import type { DesktopKeyKind, DesktopModifier } from "./DesktopControlDeck";
import type { DesktopViewportInput } from "./RemoteSurfaceViewport";
import { createBridgeInteractiveTransport, createDesktopPeer, desktopJSON, createDesktopSessionTransport, DesktopLeaseRejectedError, DesktopPreviewPrivacyError, type DesktopPeer } from "./desktopTransport";
import { createFailureSequenceReporter, errorReference, logActionFailure } from "../../lib/errors";
import { boundedClipboardText, OrderedLeaseInput, SingleFlightSurfaceOperation } from "./remoteSurface";
import { WorkspaceSurfaceHandoff } from "./workspaceSurfaceContract";

type JsonRecord = Record<string, unknown>;

const OFFER = 1;
const ICE = 3;
const TO_DESKTOP = 1;
const FROM_DESKTOP = 2;
const SURFACE = (nodeId: string) => ({
  target: { ownerScenario: "web-console", resourceId: nodeId, hostNodeId: nodeId },
  ownerScenario: "device-control",
  surfaceId: "desktop",
});

const sessionTtlSeconds = 900;
const wheelPixelsPerTick = 45;
const pointerButtons = { left: 1, right: 2, middle: 3 } as const;
const keyKinds = { down: 1, up: 2, press: 3 } as const;
type DesktopInputAction = {
  key?: { key: string; kind: number };
  pointer?: { x: number; y: number; kind: number; button: number; displayId: string };
  wheel?: { x: number; y: number; horizontalTicks: number; verticalTicks: number; displayId: string };
};
type DesktopLease = { id: string; epoch: bigint; controller: boolean };

function acceptedReceipt(value: unknown): boolean {
  const receipt = value as { outcome?: unknown } | undefined;
  return receipt?.outcome === 1 || receipt?.outcome === "INPUT_OUTCOME_ACCEPTED";
}

export async function cleanupDesktopOpenFailure(
  bridge: Pick<ReturnType<typeof createBridgeInteractiveTransport>, "close">,
  transport: Pick<ReturnType<typeof createDesktopSessionTransport>, "close">,
  grant: JsonRecord | undefined,
  session: DesktopSession | undefined,
): Promise<void> {
  if (grant) {
    try { await bridge.close({ grant, reason: "web_console_open_failed" }); } catch { /* cleanup is best effort */ }
  }
  if (session) {
    try { await transport.close({ session: session.ref, reason: "web_console_open_failed" }); } catch { /* cleanup is best effort */ }
  }
}

function bytesToBase64(value: string): string {
  const bytes = new TextEncoder().encode(value);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function base64ToJson(value: unknown): RTCSessionDescriptionInit {
  if (typeof value !== "string" || value.length === 0) throw new Error("Desktop signaling response was empty.");
  const binary = atob(value);
  const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0));
  return JSON.parse(new TextDecoder().decode(bytes)) as RTCSessionDescriptionInit;
}


export function DesktopMachineTab({ nodeId, targetName }: { nodeId?: string; targetName?: string }) {
  const [readiness, setReadiness] = useState<DesktopReadiness>();
  const [session, setSession] = useState<DesktopSession>();
  const [mediaStream, setMediaStream] = useState<MediaStream>();
  const [frame, setFrame] = useState<string>();
  const [ownerPreviewPrivacy, setOwnerPreviewPrivacy] = useState<"protected" | "unknown" | "paused">();
  const [previewChange, setPreviewChange] = useState<DesktopPreviewChange>();
  const previewChangeRef = useRef<DesktopPreviewChange>();
  const previewIntentRef = useRef(false);
  const previewGenerationRef = useRef(0);
  const frameControllerRef = useRef<AbortController>();
  const privatePreviewRef = useRef(false);
  const [error, setError] = useState("");
  const [operation, setOperation] = useState("");
  const [latency, setLatency] = useState<number>();
  const [lastAction, setLastAction] = useState<string>();
  const [clipboardGranted, setClipboardGranted] = useState(false);
  const readinessFailureReporter = useRef(createFailureSequenceReporter("desktop.readiness.load"));
  const inputFailureReporter = useRef(createFailureSequenceReporter("desktop.input.send"));
  const clipboardSendFailureReporter = useRef(createFailureSequenceReporter("desktop.clipboard.send"));
  const clipboardReadFailureReporter = useRef(createFailureSequenceReporter("desktop.clipboard.read"));
  const transportFailureReporter = useRef(createFailureSequenceReporter("desktop.transport.failure", { ensureClientReport: true }));
  useEffect(() => {
    readinessFailureReporter.current.reset();
    inputFailureReporter.current.reset();
    clipboardSendFailureReporter.current.reset();
    clipboardReadFailureReporter.current.reset();
    transportFailureReporter.current.reset();
  }, [nodeId, session?.ref?.sessionId, session?.leaseEpoch, session?.leaseId]);
  const peerRef = useRef<DesktopPeer>();
  const channelGrantRef = useRef<JsonRecord>();
  const sessionRef = useRef<DesktopSession>();
  const heldPointerRef = useRef<{ button: number; x: number; y: number }>();
  const wheelRef = useRef({ x: 0, y: 0 });
  const pointerMotionRef = useRef<{ pointer: NonNullable<DesktopInputAction["pointer"]> }>();
  const ownerHeldKeysRef = useRef(new Set<string>());
  const sessionOperationRef = useRef(false);
  const heldKeysRef = useRef(new Set<string>());
  const dataWaitersRef = useRef(new Map<string, (response: JsonRecord) => void>());
  const inputQueueRef = useRef(new OrderedLeaseInput());
  const lifecycleRef = useRef(new SingleFlightSurfaceOperation());
  const handoffRef = useMemo(() => new WorkspaceSurfaceHandoff("device-control", nodeId ?? "unselected"), [nodeId]);
  const transport = useMemo(() => nodeId ? createDesktopSessionTransport(`/api/v1/desktop/${encodeURIComponent(nodeId)}`) : null, [nodeId]);
  const bridgeTransport = useMemo(() => nodeId ? createBridgeInteractiveTransport("/api/v1/desktop-bridge") : null, [nodeId]);
  const setSessionState = (next: DesktopSession | undefined) => {
    const previous = sessionRef.current;
    if (next?.ref?.sessionId !== previous?.ref?.sessionId) setLastAction(undefined);
    if (!next || !previous || next.leaseId !== previous.leaseId || next.leaseEpoch !== previous.leaseEpoch || !next.controller) {
      heldKeysRef.current.clear();
      ownerHeldKeysRef.current.clear();
      pointerMotionRef.current = undefined;
      heldPointerRef.current = undefined;
      wheelRef.current = { x: 0, y: 0 };
    }
    sessionRef.current = next;
    setSession(next);
    inputQueueRef.current.updateLease(next ? { id: next.leaseId, epoch: next.leaseEpoch, controller: next.controller } : undefined);
  };

  const applyLeaseReceipt = (receipt: DesktopSession) => {
    const current = sessionRef.current;
    if (!current?.ref?.sessionId || current.ref.sessionId !== receipt.ref?.sessionId) throw new Error("Desktop session changed before the lease receipt arrived.");
    // Device Control owns the lease. Its receipt retains the initial
    // connection hint while the browser owns the measured transport state.
    if (current.leaseId !== receipt.leaseId || current.leaseEpoch !== receipt.leaseEpoch) updatePreviewChange(undefined);
    setSessionState({ ...receipt, connectionState: current.connectionState, codec: current.codec });
  };

  const updatePreviewChange = (change: DesktopPreviewChange | undefined) => {
    previewChangeRef.current = change;
    setPreviewChange(change);
  };

  const rejectCurrentLease = (lease: Pick<DesktopLease, "id" | "epoch">, error: DesktopLeaseRejectedError) => {
    const current = sessionRef.current;
    if (!current || current.leaseId !== lease.id || current.leaseEpoch !== lease.epoch) return;
    setFrame(undefined);
    updatePreviewChange(undefined);
    setSessionState({ ...current, connectionState: "revoked", controller: false, leaseId: "", leaseEpoch: 0n });
    handoffRef.dispatch({ type: "owner-revoked", owner: "device-control" });
    setError(error.message);
  };

  const changeOwnerPreview = async (active: DesktopSession, paused: boolean, inInputOrder = true) => {
    if (!transport || !active.controller || !active.ref || !active.leaseId || active.leaseEpoch <= 0n ||
        previewChangeRef.current?.pending) return;

    const change = { paused, pending: true };
    const currentLease = () => {
      const current = sessionRef.current;
      return current?.ref?.sessionId === active.ref?.sessionId && current?.leaseId === active.leaseId &&
        current?.leaseEpoch === active.leaseEpoch && current.controller ? current : undefined;
    };
    // Hide old media before the owner call and fence any frame already in flight.
    previewIntentRef.current = true;
    previewGenerationRef.current++;
    updatePreviewChange(change);
    setFrame(undefined);
    setError("");
    const send = async () => {
      if (!currentLease()) throw new Error("Desktop control changed before privacy could be confirmed.");
      const receipt = await transport.setPreviewPrivacy({ session: active.ref, leaseId: active.leaseId, leaseEpoch: active.leaseEpoch, paused });
      const current = currentLease();
      if (!current || previewChangeRef.current !== change) return;
      previewIntentRef.current = receipt.paused;
      setSessionState({ ...current, previewPaused: receipt.paused });
      setOwnerPreviewPrivacy(receipt.paused ? "paused" : undefined);
      setReadiness((current) => current ? { ...current, previewPaused: receipt.paused } : current);
      updatePreviewChange(undefined);
    };
    try {
      if (inInputOrder) {
        const accepted = await inputQueueRef.current.enqueue({ id: active.leaseId, epoch: active.leaseEpoch, controller: true }, send);
        if (!accepted) throw new Error("Desktop privacy request was refused.");
      } else {
        await send();
      }
    } catch (cause) {
      if (previewChangeRef.current !== change) return;
      if (cause instanceof DesktopLeaseRejectedError) rejectCurrentLease({ id: active.leaseId, epoch: active.leaseEpoch }, cause);
      else {
        logActionFailure("desktop.preview_privacy.update", cause, { target_id: nodeId ?? "unselected" });
        updatePreviewChange({ paused, pending: false });
      }
    }
  };

  const denyLocalLeaseInput = () => {
    const active = sessionRef.current;
    if (active) setSessionState({ ...active, connectionState: "failed", controller: false, leaseId: "", leaseEpoch: 0n });
  };

  const refreshReadiness = useCallback(async (displayId?: string) => {
    if (!transport || !bridgeTransport || !nodeId) return;
    try {
      setError("");
      setReadiness(await transport.readiness({ surface: SURFACE(nodeId), displayId }));
      readinessFailureReporter.current.reset();
    } catch (cause) {
      readinessFailureReporter.current.report(cause, { target_id: nodeId });
      setError(cause instanceof Error ? cause.message : "Desktop readiness is unavailable.");
    }
  }, [bridgeTransport, nodeId, transport]);

  const closeOwner = useCallback(async (reason = "user_closed") => {
    frameControllerRef.current?.abort();
    frameControllerRef.current = undefined;
    setFrame(undefined);
    previewGenerationRef.current++;
    updatePreviewChange(undefined);
    setOwnerPreviewPrivacy(undefined);
    setMediaStream(undefined);
    setLatency(undefined);
    const peer = peerRef.current;
    peerRef.current = undefined;
    peer?.close();
    let cleanupFailure: unknown;
    const bridge = bridgeTransport;
    if (bridge && channelGrantRef.current) {
      try { await bridge.close({ grant: channelGrantRef.current, reason }); channelGrantRef.current = undefined; }
      catch (cause) { cleanupFailure ??= cause; }
    }
    const activeSession = sessionRef.current;
    if (transport && activeSession) {
      try { await transport.close({ session: activeSession.ref, reason }); } catch (cause) { cleanupFailure ??= cause; }
    }
    if (cleanupFailure !== undefined) throw cleanupFailure;
    dataWaitersRef.current.clear();
    setSessionState(undefined);
    setClipboardGranted(false);
  }, [bridgeTransport, transport]);

  const close = useCallback(async (reason = "user_closed") => {
    const pending = handoffRef.dispatch({ type: "request", operation: "close" });
    if (pending.pending !== "close") return;
    await lifecycleRef.current.run("close", async () => {
      sessionOperationRef.current = true;
      setOperation(reason === "user_revoked" ? "Revoking session…" : "Closing session…");
      setError("");
      try {
        await closeOwner(reason);
        handoffRef.dispatch({ type: "owner-closed", owner: "device-control" });
      } catch (cause) {
        denyLocalLeaseInput();
        const failure = logActionFailure("desktop.session.close", cause, { target_id: nodeId ?? "unselected" });
        const message = [failure.message, errorReference(failure)].filter(Boolean).join(" · ");
        handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message });
        setError(message);
      } finally {
        sessionOperationRef.current = false;
        setOperation("");
      }
    });
  }, [closeOwner, handoffRef, nodeId]);

  const handleDataResponse = (payload: string) => {
    try {
      const response = JSON.parse(payload) as JsonRecord;
      const receipt = typeof response.receipt === "object" && response.receipt !== null ? response.receipt as JsonRecord : undefined;
      const commandId = typeof receipt?.commandId === "string" ? receipt.commandId : "";
      if (commandId) dataWaitersRef.current.get(commandId)?.(response);
      if (typeof response.error === "string" && response.error.length > 0) {
        setError("The desktop rejected a control request.");
        if (/lease|revok|controller|stale_epoch/i.test(response.error)) {
          const current = sessionRef.current;
          if (current) setSessionState({ ...current, connectionState: "revoked", controller: false, leaseId: "", leaseEpoch: 0n });
          handoffRef.dispatch({ type: "owner-revoked", owner: "device-control" });
        }
      }
    } catch {
      setError("Desktop data-channel response was invalid.");
    }
  };

  const sendDataRequest = async (kind: string, request: JsonRecord): Promise<{ sent: boolean; response?: JsonRecord }> => {
    const peer = peerRef.current;
    const commandId = request.commandId;
    if (!peer || typeof commandId !== "string") return { sent: false };
    const response = new Promise<JsonRecord | undefined>((resolve) => {
      const timer = setTimeout(() => {
        dataWaitersRef.current.delete(commandId);
        resolve(undefined);
      }, 5000);
      dataWaitersRef.current.set(commandId, (value) => {
        clearTimeout(timer);
        dataWaitersRef.current.delete(commandId);
        resolve(value);
      });
    });
    const sent = await peer.sendData(desktopJSON({ kind, request }));
    if (!sent) {
      dataWaitersRef.current.delete(commandId);
      return { sent: false };
    }
    return { sent: true, response: await response };
  };

  useEffect(() => {
    void refreshReadiness();
    return () => {
      const peer = peerRef.current;
      peerRef.current = undefined;
      peer?.close();
      handoffRef.dispatch({ type: "request", operation: "close" });
      void lifecycleRef.current.run("close", async () => {
        try {
          await closeOwner("web_console_unmount");
          handoffRef.dispatch({ type: "owner-closed", owner: "device-control" });
        } catch (cause) {
          handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message: cause instanceof Error ? cause.message : "Device Control cleanup failed." });
        }
      });
    };
  }, [closeOwner, handoffRef, nodeId, refreshReadiness, transport]);

  const openOwner = async (control = true, ready = readiness, preferWebRTC = false) => {
    if (!transport || !bridgeTransport || !nodeId) return;
    let openedSession: DesktopSession | undefined;
    let openedGrant: JsonRecord | undefined;
    const bridge = bridgeTransport;
    try {
      setError("");
      const clipboard = Boolean(ready?.clipboardAllowed);
      const opened = await transport.open({ surface: SURFACE(nodeId), displayId: ready?.selectedDisplayId ?? "", ttlSeconds: sessionTtlSeconds, control, clipboard, requestId: newRequestId() });
      openedSession = opened;
      if (ready?.state === 4 && ready.reasonCode === "wayland_portal_consent_required") {
        // Only the owner can confirm capture, input and the selected display after consent.
        ready = await transport.readiness({ surface: SURFACE(nodeId), displayId: opened.selectedDisplayId });
        setReadiness(ready);
        if (ready.state !== 6 || ready.selectedDisplayId !== opened.selectedDisplayId) {
          throw new Error(ready.recovery || "Desktop sharing was not confirmed.");
        }
      }
      setClipboardGranted(clipboard);
      setSessionState(opened);
      if (previewIntentRef.current && ready?.previewPrivacyAllowed && opened.controller && !opened.previewPaused) {
        await changeOwnerPreview(opened, true, false);
      }
      if (!preferWebRTC && ready?.httpsFramesAllowed && transport.readFrame) {
        const capture = new AbortController();
        frameControllerRef.current = capture;
        const read = async (current: DesktopSession) => {
          const generation = previewGenerationRef.current;
          const isCurrent = () => !capture.signal.aborted && !privatePreviewRef.current && !previewChangeRef.current &&
            generation === previewGenerationRef.current && current.leaseEpoch === sessionRef.current?.leaseEpoch;
          const started = performance.now();
          try {
            const result = await transport.readFrame?.({ session: current.ref, leaseId: current.leaseId, leaseEpoch: current.leaseEpoch }, capture.signal);
            if (!result?.jpeg || result.jpeg.length > 122880) throw new Error("Desktop frame was invalid.");
            if (!isCurrent()) return;
            const latest = sessionRef.current;
            if (latest?.previewPaused && latest.controller) return;
            if (latest?.previewPaused) setSessionState({ ...latest, previewPaused: false });
            setOwnerPreviewPrivacy(undefined);
            setFrame(`data:image/jpeg;base64,${result.jpeg}`);
            setLatency(Math.round(performance.now() - started));
          } catch (cause) {
            if (!(cause instanceof DesktopPreviewPrivacyError)) throw cause;
            if (!isCurrent()) return;
            setFrame(undefined);
            setLatency(undefined);
            setOwnerPreviewPrivacy(cause.reason);
          }
        };
        if (!privatePreviewRef.current && !previewChangeRef.current) await read(sessionRef.current ?? opened);
        setSessionState({ ...(sessionRef.current ?? opened), codec: "JPEG over HTTPS", connectionState: "connected" });
        void (async () => {
          while (!capture.signal.aborted) {
            await new Promise<void>((resolve) => setTimeout(resolve, 220));
            if (capture.signal.aborted) return;
            const current = sessionRef.current;
            if (!current || current.ref?.sessionId !== opened.ref?.sessionId) return;
            const expiresAt = desktopLeaseExpiresAt(current);
            if (expiresAt !== undefined && expiresAt <= Date.now()) return;
            if (privatePreviewRef.current || previewChangeRef.current || sessionOperationRef.current) continue;
            try {
              await read(current);
            } catch (cause) {
              if (capture.signal.aborted || sessionRef.current?.ref?.sessionId !== current.ref?.sessionId) return;
              if (sessionOperationRef.current || sessionRef.current?.leaseEpoch !== current.leaseEpoch) continue;
              if (cause instanceof DesktopLeaseRejectedError) {
                rejectCurrentLease({ id: current.leaseId, epoch: current.leaseEpoch }, cause);
                return;
              }
              setError(cause instanceof Error ? cause.message : "Desktop frame stream disconnected.");
              setSessionState({ ...current, connectionState: "disconnected" });
              setFrame(undefined);
              return;
            }
          }
        })();
        return;
      }
      const sessionId = opened.ref?.sessionId ?? "";
      const channel = await bridge.open({ nodeId, surface: SURFACE(nodeId), sessionId, leaseId: opened.leaseId, leaseEpoch: opened.leaseEpoch, protocol: 1, role: control ? 1 : 2, takeover: false, ttlSeconds: sessionTtlSeconds, requestId: newRequestId() }) as JsonRecord;
      const grant = channel.grant;
      openedGrant = grant as JsonRecord | undefined;
      channelGrantRef.current = grant as JsonRecord;
      const routes = Array.isArray(channel.routes)
        ? channel.routes.filter((route): route is JsonRecord => typeof route === "object" && route !== null)
        : [];
      let peer: DesktopPeer;
      peer = createDesktopPeer(setMediaStream, undefined, routes.map((route) => ({
        url: typeof route.url === "string" ? route.url : undefined,
        username: typeof route.username === "string" ? route.username : undefined,
        credential: typeof route.credential === "string" ? route.credential : undefined,
      })), (connectionState) => {
        // A replaced/closed peer can deliver a late state event after reconnect.
        // Only the currently owned peer may update the pane's session state.
        if (peerRef.current !== peer) return;
        const current = sessionRef.current;
        if (!current) return;
        if (connectionState === "connected") {
          transportFailureReporter.current.reset();
          return;
        }
        if (connectionState === "connecting") return;
        const sessionState = connectionState === "failed" ? "failed" : "disconnected";
        transportFailureReporter.current.report({
          message: connectionState === "failed" ? "Desktop transport failed." : "Desktop transport disconnected.",
          code: `desktop_transport_${connectionState}`,
          category: "dependency",
          retry: true,
        }, current.ref?.sessionId ? { session_id: current.ref.sessionId } : {});
        setSessionState({ ...current, connectionState: sessionState });
        handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message: connectionState === "failed" ? "Desktop transport failed." : "Desktop transport disconnected." });
      }, handleDataResponse);
      peerRef.current = peer;
      const generation = newRequestId();
      await peer.connect({
        sendOffer: async (offer) => {
          const response = await bridge.signal({ grant, kind: OFFER, generation, payload: bytesToBase64(JSON.stringify(offer)), requestId: newRequestId() }) as JsonRecord;
          return base64ToJson(response.payload);
        },
        sendIce: async (candidate) => {
          await bridge.signal({ grant, kind: ICE, generation, payload: bytesToBase64(JSON.stringify(candidate)), requestId: newRequestId() });
        },
      });
      setSessionState({ ...(sessionRef.current ?? opened), connectionState: "connected" });
    } catch (cause) {
      frameControllerRef.current?.abort();
      frameControllerRef.current = undefined;
      setFrame(undefined);
      const peer = peerRef.current;
      peerRef.current = undefined;
      peer?.close();
      await cleanupDesktopOpenFailure(bridge, transport, openedGrant, openedSession);
      channelGrantRef.current = undefined;
      setMediaStream(undefined);
      setSessionState(undefined);
      setClipboardGranted(false);
      logActionFailure("desktop.session.open", cause, { target_id: nodeId ?? "unselected" });
      setError(cause instanceof Error ? cause.message : "Desktop connection failed.");
    }
  };

  const open = async (control = true, ready = readiness, preferWebRTC = false) => {
    const pending = handoffRef.dispatch({ type: "request", operation: "open" });
    if (pending.pending !== "open") return;
    await lifecycleRef.current.run("open", async () => {
      sessionOperationRef.current = true;
      setOperation("Opening desktop…");
      try {
        await openOwner(control, ready, preferWebRTC);
        const active = sessionRef.current;
        if (active) handoffRef.dispatch({ type: "owner-opened", owner: "device-control", canControl: true, leaseHeld: active.controller });
        else handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message: "Device owner failed to open a session." });
      } finally {
        sessionOperationRef.current = false;
        setOperation("");
      }
    });
  };

  const activeInputSession = () => {
    const active = sessionRef.current;
    return !sessionOperationRef.current && active && canSendDesktopInput(readiness, active) ? active : undefined;
  };

  const leaseOf = (active: DesktopSession): DesktopLease => ({ id: active.leaseId, epoch: active.leaseEpoch, controller: active.controller });

  const currentInputSession = (lease: DesktopLease) => {
    const current = activeInputSession();
    if (!current || current.leaseId !== lease.id || current.leaseEpoch !== lease.epoch) throw new Error("Desktop control changed before the request could complete.");
    return current;
  };

  const sendRequest = async (kind: "clipboard" | "input", request: JsonRecord) => {
    if (!transport) throw new Error("Desktop transport is unavailable.");
    const data = await sendDataRequest(kind, request);
    if (data.sent && !data.response) throw new Error("Desktop input outcome is unknown. Check the desktop before retrying.");
    const receipt = data.sent ? data.response?.receipt : await transport[kind](request);
    if (!acceptedReceipt(receipt)) throw new Error("The desktop rejected the request.");
    return receipt as JsonRecord;
  };

  const sendAction = async (lease: DesktopLease, action: DesktopInputAction) => {
    const active = currentInputSession(lease);
    await sendRequest("input", {
      session: active.ref, leaseId: lease.id, leaseEpoch: lease.epoch, commandId: newRequestId(),
      displayId: active.selectedDisplayId, geometryRevision: active.geometryRevision, action,
    });
  };

  const queueInput = async (
    lease: DesktopLease,
    send: () => Promise<void>,
    release = false,
    failureReporter = inputFailureReporter.current,
  ): Promise<boolean> => {
    try {
      const accepted = await inputQueueRef.current.enqueue(lease, send, release);
      if (accepted) failureReporter.reset();
      if (!accepted) setError(release ? "A held input could not be released. Release control or close the session." : "Desktop input is busy or the controller lease changed.");
      return accepted;
    } catch (cause) {
      if (cause instanceof DesktopLeaseRejectedError) rejectCurrentLease(lease, cause);
      else {
        failureReporter.report(cause, { target_id: nodeId ?? "unselected" });
        setError(cause instanceof Error ? cause.message : "The desktop rejected the request.");
      }
      return false;
    }
  };

  const noteAction = (lease: DesktopLease, label: string) => {
    const active = activeInputSession();
    if (active?.leaseId === lease.id && active.leaseEpoch === lease.epoch) setLastAction(label);
  };

  const sendDesktopInput = (input: DesktopViewportInput) => {
    const active = activeInputSession();
    if (!active) return;
    const lease = leaseOf(active);
    const target = { displayId: active.selectedDisplayId, x: input.x, y: input.y };
    if (input.type === "wheel") {
      pointerMotionRef.current = undefined;
      const accumulated = wheelRef.current;
      accumulated.x += input.deltaX;
      accumulated.y += input.deltaY;
      const horizontalTicks = Math.max(-20, Math.min(20, Math.trunc(accumulated.x / wheelPixelsPerTick)));
      const yCap = 20 - Math.abs(horizontalTicks);
      const verticalTicks = Math.max(-yCap, Math.min(yCap, Math.trunc(accumulated.y / wheelPixelsPerTick)));
      if (!horizontalTicks && !verticalTicks) return;
      accumulated.x -= horizontalTicks * wheelPixelsPerTick;
      accumulated.y -= verticalTicks * wheelPixelsPerTick;
      accumulated.x = Math.max(-900, Math.min(900, accumulated.x));
      accumulated.y = Math.max(-900, Math.min(900, accumulated.y));
      void queueInput(lease, async () => {
        await sendAction(lease, { wheel: { ...target, horizontalTicks, verticalTicks } });
        noteAction(lease, "Scroll sent");
      });
      return;
    }
    const button = pointerButtons[input.button];
    if (input.phase === "down") heldPointerRef.current = { button, x: input.x, y: input.y };
    const held = heldPointerRef.current;
    if (input.phase === "move" && held) heldPointerRef.current = { ...held, x: input.x, y: input.y };
    if (input.phase === "up") heldPointerRef.current = undefined;
    const kind = input.phase === "down" ? 2 : input.phase === "up" ? 3 : 1;
    const pointer = { ...target, kind, button: kind === 1 ? 0 : button };
    if (kind !== 1) {
      pointerMotionRef.current = undefined;
      void queueInput(lease, async () => {
        await sendAction(lease, { pointer });
        if (kind === 3) noteAction(lease, "Pointer action sent");
      }, kind === 3);
    } else if (pointerMotionRef.current) {
      pointerMotionRef.current.pointer = pointer;
    } else {
      const motion = { pointer };
      pointerMotionRef.current = motion;
      const clearMotion = () => { if (pointerMotionRef.current === motion) pointerMotionRef.current = undefined; };
      void queueInput(lease, async () => {
        clearMotion();
        await sendAction(lease, { pointer: motion.pointer });
      }).finally(clearMotion);
    }
  };

  const sendChord = async (lease: DesktopLease, key: string, kind: Exclude<DesktopKeyKind, "character">, modifiers: string[]) => {
    const pressed: string[] = [];
    try {
      for (const modifier of modifiers) {
        if (ownerHeldKeysRef.current.has(modifier)) continue;
        pressed.push(modifier);
        await sendAction(lease, { key: { kind: keyKinds.down, key: modifier } });
      }
      await sendAction(lease, { key: { kind: keyKinds[kind], key } });
    } finally {
      let releaseFailure: unknown;
      for (const modifier of pressed.reverse()) {
        try { await sendAction(lease, { key: { kind: keyKinds.up, key: modifier } }); }
        catch (cause) { releaseFailure = cause; }
      }
      if (releaseFailure) throw releaseFailure;
    }
  };

  const sendCharacter = async (lease: DesktopLease, key: string) => {
    // The native key contract accepts printable presses. A held Shift can
    // remap the requested symbol or cause the owner's text path to refuse it.
    // Suspend only the Shift keys this lease holds, then restore them in order.
    const suspended: string[] = [];
    try {
      for (const shift of ["ShiftLeft", "ShiftRight"]) {
        if (!ownerHeldKeysRef.current.has(shift)) continue;
        await sendAction(lease, { key: { kind: keyKinds.up, key: shift } });
        suspended.push(shift);
      }
      await sendAction(lease, { key: { kind: keyKinds.press, key } });
    } finally {
      let restoreFailure: unknown;
      for (const shift of suspended) {
        try { await sendAction(lease, { key: { kind: keyKinds.down, key: shift } }); }
        catch (cause) { restoreFailure = cause; }
      }
      if (restoreFailure) throw restoreFailure;
    }
  };

  const sendKeyboardInput = (key: string, kind: DesktopKeyKind, modifiers: DesktopModifier[] = []) => {
    const active = activeInputSession();
    if (!active) return;
    if (kind === "down") {
      if (heldKeysRef.current.has(key)) return;
      heldKeysRef.current.add(key);
    }
    if (kind === "up" && !heldKeysRef.current.delete(key)) return;
    const lease = leaseOf(active);
    const latch = modifiers.map((modifier) => `${modifier}Left`);
    void queueInput(lease, async () => {
      if (kind === "down") ownerHeldKeysRef.current.add(key);
      if (kind === "up") ownerHeldKeysRef.current.delete(key);
      if (kind === "character") await sendCharacter(lease, key);
      else await sendChord(lease, key, kind, latch);
      if (kind !== "up") noteAction(lease, "Keyboard input sent");
    }, kind === "up");
  };

  const pasteModifier = readiness?.sessionType?.toLowerCase() === "x11" ? "ControlLeft"
    : readiness?.sessionType?.toLowerCase() === "aqua" ? "MetaLeft" : undefined;
  const unicodeText = Boolean(clipboardGranted && readiness?.clipboardAllowed && pasteModifier);

  const clipboardRequest = async (lease: DesktopLease, direction: number, text?: string) => {
    const active = currentInputSession(lease);
    if (!clipboardGranted || !readiness?.clipboardAllowed) throw new Error("The desktop clipboard is unavailable for this session.");
    return sendRequest("clipboard", { session: active.ref, leaseId: lease.id, leaseEpoch: lease.epoch, direction, text, commandId: newRequestId() });
  };

  const typeDesktopText = async (text: string, useClipboard: boolean, privateEntry: boolean): Promise<boolean> => {
    const active = activeInputSession();
    if (!active || !text) return false;
    const lease = leaseOf(active);
    const verifyPreview = () => {
      if (privateEntry && (!currentInputSession(lease).previewPaused || previewChangeRef.current)) {
        throw new Error("Pause the desktop preview before sending private text.");
      }
    };
    if (useClipboard && unicodeText && pasteModifier) {
      return queueInput(lease, async () => {
        verifyPreview();
        await clipboardRequest(lease, TO_DESKTOP, boundedClipboardText(text));
        await sendChord(lease, "v", "press", [pasteModifier]);
        noteAction(lease, "Text sent");
      });
    }
    if (!/^[ -~]{1,128}$/.test(text)) {
      setError("This desktop accepts up to 128 printable ASCII characters through direct text entry.");
      return false;
    }
    return queueInput(lease, async () => {
      verifyPreview();
      for (const key of text) await sendAction(lease, { key: { kind: keyKinds.press, key } });
      noteAction(lease, "Text sent");
    });
  };

  const releaseHeldInput = () => {
    const active = activeInputSession();
    if (!active) return;
    const lease = leaseOf(active);
    for (const key of heldKeysRef.current) {
      void queueInput(lease, async () => {
        ownerHeldKeysRef.current.delete(key);
        await sendAction(lease, { key: { kind: keyKinds.up, key } });
      }, true);
    }
    heldKeysRef.current.clear();
    const held = heldPointerRef.current;
    heldPointerRef.current = undefined;
    if (held) void queueInput(lease, () => sendAction(lease, { pointer: { ...held, displayId: active.selectedDisplayId, kind: 3 } }), true);
  };

  const takeControl = async () => {
    const active = sessionRef.current;
    if (!transport || !active || sessionOperationRef.current) return;
    const pending = handoffRef.dispatch({ type: "request", operation: "takeover" });
    if (pending.pending !== "takeover") return;
    await lifecycleRef.current.run("takeover", async () => {
      sessionOperationRef.current = true;
      setOperation("Requesting control…");
      setError("");
      try {
        const granted = await transport.takeControl({ session: active.ref, takeover: true });
        applyLeaseReceipt(granted);
        if (granted.controller && previewIntentRef.current && readiness?.previewPrivacyAllowed && !granted.previewPaused) {
          await changeOwnerPreview(granted, true, false);
        }
        handoffRef.dispatch({ type: "owner-control-granted", owner: "device-control", leaseHeld: granted.controller });
      } catch (cause) {
        logActionFailure("desktop.control.takeover", cause, { target_id: nodeId ?? "unselected" });
        handoffRef.dispatch({ type: "owner-operation-failed", owner: "device-control", operation: "takeover", message: cause instanceof Error ? cause.message : "Control lease was not granted." });
        setError(cause instanceof Error ? cause.message : "Control lease was not granted.");
      } finally {
        sessionOperationRef.current = false;
        setOperation("");
      }
    });
  };

  const releaseControl = async () => {
    const activeSession = sessionRef.current;
    if (!transport || !activeSession || sessionOperationRef.current || !canSendDesktopInput(readiness, activeSession)) return;
    const pending = handoffRef.dispatch({ type: "request", operation: "handback" });
    if (pending.pending !== "handback") return;
    await lifecycleRef.current.run("handback", async () => {
      sessionOperationRef.current = true;
      setOperation("Releasing control…");
      setError("");
      try {
        // Device Control drains accepted actions, releases native held input,
        // then advances the lease and returns this session to observer mode.
        const released = await transport.releaseControl({
          session: activeSession.ref,
          leaseId: activeSession.leaseId,
          leaseEpoch: activeSession.leaseEpoch,
        });
        applyLeaseReceipt(released);
        handoffRef.dispatch({ type: "owner-handback-complete", owner: "device-control", leaseHeld: released.controller });
      } catch (cause) {
        logActionFailure("desktop.control.handback", cause, { target_id: nodeId ?? "unselected" });
        handoffRef.dispatch({ type: "owner-operation-failed", owner: "device-control", operation: "handback", message: cause instanceof Error ? cause.message : "Control could not be released safely." });
        denyLocalLeaseInput();
        setError(cause instanceof Error ? cause.message : "Control could not be released safely.");
      } finally {
        sessionOperationRef.current = false;
        setOperation("");
      }
    });
  };

  const sendClipboard = async () => {
    const active = activeInputSession();
    if (!active || !clipboardGranted || !navigator.clipboard?.readText) return;
    const lease = leaseOf(active);
    try {
      const text = boundedClipboardText(await navigator.clipboard.readText());
      await queueInput(lease, async () => {
        await clipboardRequest(lease, TO_DESKTOP, text);
        noteAction(lease, "Sent to desktop clipboard");
      }, false, clipboardSendFailureReporter.current);
    } catch (cause) {
      clipboardSendFailureReporter.current.report(cause, { target_id: nodeId ?? "unselected" });
      setError("The clipboard could not be read. Paste into the desktop text field instead.");
    }
  };

  const readClipboard = async () => {
    const active = activeInputSession();
    if (!active || !clipboardGranted || !navigator.clipboard?.writeText) return;
    const lease = leaseOf(active);
    await queueInput(lease, async () => {
      const receipt = await clipboardRequest(lease, FROM_DESKTOP);
      if (typeof receipt.text !== "string") throw new Error("The desktop did not return clipboard text.");
      await navigator.clipboard.writeText(boundedClipboardText(receipt.text));
      noteAction(lease, "Copied from desktop clipboard");
    }, false, clipboardReadFailureReporter.current);
  };

  const reconnect = async (control?: boolean, displayId = sessionRef.current?.selectedDisplayId) => {
    if (!transport || !bridgeTransport || !nodeId || sessionOperationRef.current) return;
    const pending = handoffRef.dispatch({ type: "request", operation: "reconnect" });
    if (pending.pending !== "reconnect") return;
    await lifecycleRef.current.run("reconnect", async () => {
      sessionOperationRef.current = true;
      setOperation(control ? "Extending desktop session…" : displayId && displayId !== sessionRef.current?.selectedDisplayId ? "Switching display…" : "Reconnecting…");
      setError("");
      const restoreController = control ?? sessionRef.current?.controller ?? false;
      const restoreWebRTC = Boolean(peerRef.current);
      try {
        await closeOwner("reconnect");
        const nextReadiness = await transport.readiness({ surface: SURFACE(nodeId), displayId });
        setReadiness(nextReadiness);
        if (nextReadiness.state !== 6 || (displayId && nextReadiness.selectedDisplayId !== displayId)) {
          const message = nextReadiness.recovery || "The requested display is unavailable.";
          handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message });
          setError(message);
          return;
        }
        await openOwner(restoreController, nextReadiness, restoreWebRTC);
        const active = sessionRef.current;
        if (active) handoffRef.dispatch({ type: "owner-reconnected", owner: "device-control", access: active.controller ? "control" : "observe", leaseHeld: active.controller });
        else handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message: "Desktop reconnect did not establish a session." });
      } catch (cause) {
        denyLocalLeaseInput();
        logActionFailure("desktop.session.reconnect", cause, { target_id: nodeId ?? "unselected" });
        handoffRef.dispatch({ type: "owner-failed", owner: "device-control", message: cause instanceof Error ? cause.message : "Desktop reconnect failed." });
        setError(cause instanceof Error ? cause.message : "Desktop reconnect failed.");
      } finally {
        sessionOperationRef.current = false;
        setOperation("");
      }
    });
  };

  useEffect(() => {
    const peer = peerRef.current;
    if (!mediaStream || !peer || typeof peer.connection.getStats !== "function") return;
    const sample = async () => {
      try {
        const stats = await peer.connection.getStats();
        if (peerRef.current !== peer) return;
        let selected: number | undefined;
        for (const row of stats.values()) {
          if (row.type !== "transport" || typeof row.selectedCandidatePairId !== "string") continue;
          const pair = stats.get(row.selectedCandidatePairId);
          if (typeof pair?.currentRoundTripTime === "number") selected = Math.round(pair.currentRoundTripTime * 1000);
        }
        setLatency(selected);
      } catch { /* Browser statistics are optional. */ }
    };
    void sample();
    const timer = window.setInterval(() => { void sample(); }, 4000);
    return () => window.clearInterval(timer);
  }, [mediaStream]);

  const setPrivatePreview = useCallback((hidden: boolean) => {
    privatePreviewRef.current = hidden;
    if (hidden) setFrame(undefined);
  }, []);

  if (!nodeId) return <DesktopPane targetName={targetName} readiness={{ state: 1, reasonCode: "This entry has no linked desktop", recovery: "Go back to Devices and open Desktop on the linked machine." } as DesktopReadiness} />;
  return <DesktopPane targetName={targetName} readiness={readiness} session={session} mediaStream={mediaStream} frame={frame}
    error={error} operation={operation} latency={latency} ownerPreviewPrivacy={ownerPreviewPrivacy}
    previewChange={previewChange} retainPreviewPrivacy={previewIntentRef.current}
    onSetPreviewPrivacy={readiness?.previewPrivacyAllowed ? (paused) => {
      const active = activeInputSession();
      if (active) void changeOwnerPreview(active, paused);
    } : undefined}
    lastAction={lastAction} unicodeText={unicodeText} onTypeText={typeDesktopText}
    onOpenWebRTC={readiness?.httpsFramesAllowed ? () => { void open(true, readiness, true); } : undefined}
    onOpen={() => { void open(true); }}
    onOpenViewer={() => { void open(false); }}
    onRefresh={() => { void refreshReadiness(); }}
    onReconnect={() => { void reconnect(); }}
    onRenew={() => { void reconnect(true); }}
    onSelectDisplay={(display) => { if (session) void reconnect(undefined, display); else void refreshReadiness(display); }}
    onClose={() => { void close("user_closed"); }}
    onTakeControl={() => { void takeControl(); }}
    onReleaseControl={() => { void releaseControl(); }}
    onRevoke={() => { void close("user_revoked"); }}
    onPrivatePreview={setPrivatePreview}
    onReleaseInput={releaseHeldInput}
    onInput={sendDesktopInput}
    onKeyInput={sendKeyboardInput}
    onClipboardToDesktop={clipboardGranted && typeof navigator.clipboard?.readText === "function" ? () => { void sendClipboard(); } : undefined}
    onClipboardFromDesktop={clipboardGranted && typeof navigator.clipboard?.writeText === "function" ? () => { void readClipboard(); } : undefined}
    onSurfaceFocusChange={(focused) => { handoffRef.dispatch({ type: "focus", focused }); }}
  />;
}

import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { DesktopReadinessSchema, DesktopSessionSchema } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import type { DesktopReadiness, DesktopSession } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { APIError, requireSuccessfulResponse } from "../../lib/errors";

// The plain Connect-JSON transport must serialize uint64 as decimal strings
// and omit message-runtime metadata when a decoded session is echoed.
export function desktopJSON(value: unknown): string {
  return JSON.stringify(value, (key, item) => key === "$typeName" ? undefined : typeof item === "bigint" ? item.toString() : item);
}

export interface DesktopSessionTransport {
  readiness(request: unknown): Promise<DesktopReadiness>;
  readFrame?(request: unknown, signal?: AbortSignal): Promise<{ jpeg: string }>;
  open(request: unknown): Promise<DesktopSession>;
  attachViewer(request: unknown): Promise<DesktopSession>;
  takeControl(request: unknown): Promise<DesktopSession>;
  releaseControl(request: unknown): Promise<DesktopSession>;
  setPreviewPrivacy(request: { session: DesktopSession["ref"]; leaseId: string; leaseEpoch: bigint; paused: boolean }): Promise<{ paused: boolean }>;
  signal(request: unknown): Promise<unknown>;
  input(request: unknown): Promise<unknown>;
  clipboard(request: unknown): Promise<unknown>;
  close(request: unknown): Promise<DesktopCloseOutcome>;
}

export type DesktopCloseOutcome = { closed: true } | { closed: false; alreadyAbsent: true };

class DesktopCloseError extends Error {
  constructor(readonly code: "desktop_session_absent" | "desktop_cleanup_pending", readonly apiError: APIError) { super(code); }
}

export class DesktopPreviewPrivacyError extends Error {
  constructor(readonly reason: "protected" | "unknown" | "paused") {
    const messages = {
      protected: "Desktop preview hidden while a protected field has focus.",
      unknown: "Waiting for reliable desktop focus evidence.",
      paused: "The controller has paused the desktop preview.",
    };
    super(messages[reason]);
  }
}

export class DesktopLeaseRejectedError extends Error {
  constructor(readonly reason: "revoked" | "stale") {
    super(reason === "revoked" ? "Desktop control was revoked." : "Desktop control changed. Reopen the session to use the current lease.");
  }
}

const leaseBoundMethods = new Set(["ReadFrame", "Input", "Clipboard", "SetPreviewPrivacy", "ReleaseControl"]);
const closeAttemptDelays = [0, 100, 200, 400, 800, 1000, 1000, 1000, 1000];

export interface BridgeInteractiveTransport {
  open(request: unknown): Promise<unknown>;
  signal(request: unknown): Promise<unknown>;
  close(request: unknown): Promise<unknown>;
}

// Same-origin Connect-JSON adapter. The browser only talks to the control
// plane; node URLs, credentials, SDP secrets, and clipboard contents are not
// placed in durable client state or query strings.
export function createDesktopSessionTransport(baseUrl = ""): DesktopSessionTransport {
  const call = async <T>(method: string, request: unknown, signal?: AbortSignal): Promise<T> => {
    const response = await fetch(`${baseUrl}/vrooli.device_control.v1.desktop.DesktopSessionService/${method}`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      credentials: "same-origin",
      signal,
      body: desktopJSON(request),
    });
    try {
      await requireSuccessfulResponse(response, `Desktop ${method} failed`);
    } catch (error) {
      if (!(error instanceof APIError)) throw error;
      if (method === "GetReadiness" && error.status === 503) {
        throw new APIError(error.status, {
          error: "Web Console could not reach this machine’s desktop service through Bridge.",
          code: error.code, category: error.category,
          recovery: error.recovery, retry: error.retry, details: error.details,
        }, error.requestId);
      }
      if (method === "CloseSession") {
        const desktopErrorCode = error.details.desktop_error_code;
        if (desktopErrorCode === "desktop_session_absent" || desktopErrorCode === "desktop_cleanup_pending") {
          throw new DesktopCloseError(desktopErrorCode, error);
        }
      }
      if (error.status === 400 && leaseBoundMethods.has(method) && (error.details.connect_code || error.code) === "failed_precondition") {
        if (error.message === "desktop session is revoked") throw new DesktopLeaseRejectedError("revoked");
        if (error.message === "desktop lease epoch is stale") throw new DesktopLeaseRejectedError("stale");
        if (method === "ReadFrame") {
          if (error.message === "desktop preview is hidden while a protected field has focus") throw new DesktopPreviewPrivacyError("protected");
          if (error.message === "desktop preview is waiting for reliable focus evidence") throw new DesktopPreviewPrivacyError("unknown");
          if (error.message === "desktop preview is paused by the controller") throw new DesktopPreviewPrivacyError("paused");
        }
      }
      throw error;
    }
    return (await response.json()) as T;
  };
  const session = async (method: string, request: unknown) => fromJson(DesktopSessionSchema, await call<JsonValue>(method, request), { ignoreUnknownFields: true });
  return {
    readiness: async (request) => fromJson(DesktopReadinessSchema, await call<JsonValue>("GetReadiness", request), { ignoreUnknownFields: true }),
    readFrame: (request, signal) => call("ReadFrame", request, signal),
    open: (request) => session("OpenSession", request),
    attachViewer: (request) => session("AttachViewer", request),
    takeControl: (request) => session("TakeControl", request),
    releaseControl: (request) => session("ReleaseControl", request),
    setPreviewPrivacy: async (request) => {
      const receipt = await call<{ paused?: unknown }>("SetPreviewPrivacy", request);
      if (typeof receipt?.paused !== "boolean" || receipt.paused !== request.paused) {
        throw new Error("Device Control did not confirm the requested preview state.");
      }
      return { paused: receipt.paused };
    },
    signal: (request) => call("Signal", request),
    input: (request) => call("Input", request),
    clipboard: (request) => call("Clipboard", request),
    close: async (request) => {
      // Close fences input before an in-flight capture can finish. Retry only
      // the exact owner's pending receipt, using the same session reference.
      let lastPendingError: APIError | undefined;
      for (const delay of closeAttemptDelays) {
        if (delay > 0) await new Promise((resolve) => setTimeout(resolve, delay));
        try {
          const receipt = await call<{ closed?: boolean }>("CloseSession", request);
          if (receipt?.closed !== true) throw new Error("Device Control did not confirm desktop session closure.");
          return { closed: true };
        } catch (error) {
          if (!(error instanceof DesktopCloseError)) throw error;
          if (error.code === "desktop_session_absent") {
            // A fresh OpenSession still passes the owner's cleanup and controller gates.
            return { closed: false, alreadyAbsent: true };
          }
          lastPendingError = error.apiError;
        }
      }
      const error = lastPendingError!;
      throw new APIError(error.status, {
        error: "Device Control is still releasing desktop input. Try closing the session again.",
        code: "desktop_cleanup_pending",
        category: "dependency",
        recovery: "Retry closing this same desktop session; Device Control will confirm cleanup before completing.",
        retry: true,
        details: { ...error.details, connect_code: error.details.connect_code ?? error.code },
      }, error.requestId);
    },
  };
}

export function createBridgeInteractiveTransport(baseUrl = ""): BridgeInteractiveTransport {
  const call = async <T>(method: string, request: unknown): Promise<T> => {
    const response = await fetch(`${baseUrl}/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/${method}`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      credentials: "same-origin",
      body: desktopJSON(request),
    });
    return (await requireSuccessfulResponse(response, `Desktop channel ${method} failed`)).json() as Promise<T>;
  };
  return {
    open: (request) => call("OpenChannel", request),
    signal: (request) => call("Signal", request),
    close: (request) => call("CloseChannel", request),
  };
}

export interface DesktopPeerSignal {
  sendOffer(description: RTCSessionDescriptionInit): Promise<RTCSessionDescriptionInit>;
  sendIce(candidate: RTCIceCandidateInit): Promise<void>;
}

export interface DesktopPeer {
  connection: RTCPeerConnection;
  connect(signal: DesktopPeerSignal): Promise<void>;
  sendData(payload: string): Promise<boolean>;
  close(): void;
}

/** Keep transitional WebRTC states distinct from a lost transport in the pane. */
export function projectDesktopPeerState(state: RTCPeerConnectionState): "connecting" | "connected" | "disconnected" | "failed" | "closed" {
  switch (state) {
    case "new":
    case "connecting": return "connecting";
    case "connected": return "connected";
    case "disconnected": return "disconnected";
    case "failed": return "failed";
    case "closed": return "closed";
  }
}

export interface DesktopIceRoute {
  url?: string;
  username?: string;
  credential?: string;
}

export function createDesktopPeer(onStream: (stream: MediaStream) => void, onIce?: (candidate: RTCIceCandidate) => void, routes: DesktopIceRoute[] = [], onState?: (state: RTCPeerConnectionState) => void, onData?: (payload: string) => void): DesktopPeer {
  const iceServers = routes
    .filter((route) => typeof route.url === "string" && route.url.length > 0)
    .map((route) => ({ urls: route.url as string, username: route.username, credential: route.credential }));
  const connection = new RTCPeerConnection(iceServers.length > 0 ? { iceServers } : undefined);
  let dataChannel: RTCDataChannel | undefined;
  let negotiationChannel: RTCDataChannel | undefined;
  connection.ontrack = (event) => {
    const [stream] = event.streams;
    if (stream) onStream(stream);
  };
  connection.onconnectionstatechange = () => onState?.(projectDesktopPeerState(connection.connectionState));
  connection.ondatachannel = (event) => {
    if (event.channel.label !== "data") return;
    dataChannel = event.channel;
    negotiationChannel?.close();
    negotiationChannel = undefined;
    event.channel.binaryType = "arraybuffer";
    event.channel.onmessage = (message) => {
      if (typeof message.data === "string") onData?.(message.data);
      else if (message.data instanceof ArrayBuffer) onData?.(new TextDecoder().decode(message.data));
    };
  };
    connection.onicecandidate = (event) => {
      if (event.candidate) onIce?.(event.candidate);
    };
  return {
    connection,
    async connect(signal) {
      const previousIceHandler = connection.onicecandidate;
      connection.onicecandidate = (event) => {
        previousIceHandler?.call(connection, event);
        if (event.candidate) void signal.sendIce(event.candidate.toJSON());
      };
      // The offer needs an application media section for the companion's input channel.
      negotiationChannel = connection.createDataChannel("desktop-negotiation");
      const offer = await connection.createOffer({ offerToReceiveVideo: true, offerToReceiveAudio: false });
      await connection.setLocalDescription(offer);
      const answer = await signal.sendOffer(offer);
      await connection.setRemoteDescription(answer);
    },
    async sendData(payload) {
      const deadline = Date.now() + 2000;
      while (!dataChannel || dataChannel.readyState !== "open") {
        if (Date.now() >= deadline || dataChannel?.readyState === "closed") return false;
        await new Promise((resolve) => setTimeout(resolve, 25));
      }
      dataChannel.send(payload);
      return true;
    },
    close() {
      connection.ontrack = null;
      connection.onicecandidate = null;
      connection.onconnectionstatechange = null;
      connection.ondatachannel = null;
      dataChannel = undefined;
      negotiationChannel = undefined;
      connection.close();
    },
  };
}

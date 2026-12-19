import { type DesktopReadiness, type DesktopSession, ReadinessState } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import type { RemoteSurfaceState } from "./remoteSurface";

/**
 * Presentation handoff contract for Web Console surfaces. It records only
 * workspace facts; the named domain owner remains authoritative for sessions,
 * data, permissions, and controller leases.
 */
export type WorkspaceSurfaceOwner = "device-control.browser" | "device-control" | "file-preview";
export type WorkspaceSurfaceAccess = "read-only" | "observe" | "control";
export type WorkspaceSurfaceLifecycle = "closed" | "loading" | "ready" | "reconnecting" | "failed" | "revoked";
export type WorkspaceSurfaceOperation = "open" | "takeover" | "handback" | "reconnect" | "close";
export type WorkspaceSurfacePresentationLifecycle = WorkspaceSurfaceLifecycle | "blocked" | "offline" | "choosing" | "unsupported";
export type WorkspaceSurfacePaneState =
  | "loading" | "ready" | "observe" | "controlling" | "permission-blocked" | "offline"
  | "revoked" | "choosing" | "unsupported" | "reconnecting" | "failed" | "closed";

export interface WorkspaceSurfaceContractState {
  readonly id: string;
  readonly owner: WorkspaceSurfaceOwner;
  readonly focused: boolean;
  readonly lifecycle: WorkspaceSurfaceLifecycle;
  readonly access: WorkspaceSurfaceAccess;
  /** A presence bit only. Lease identity/receipt stays in the domain owner. */
  readonly leaseHeld: boolean;
  readonly canControl: boolean;
  readonly pending?: WorkspaceSurfaceOperation;
  readonly error?: string;
}

export function workspaceSurfacePresentationAttributes(
  owner: WorkspaceSurfaceOwner,
  paneState: WorkspaceSurfacePaneState,
  focused: boolean,
  canControl = false,
): Record<string, string> {
  const isFile = owner === "file-preview";
  const access = !isFile && paneState === "controlling" ? "control" : !isFile && paneState === "observe" ? "observe" : "read-only";
  const lifecycle: WorkspaceSurfacePresentationLifecycle = paneState === "loading" ? "loading"
    : paneState === "reconnecting" ? "reconnecting"
      : paneState === "failed" ? "failed"
        : paneState === "revoked" ? "revoked"
          : paneState === "closed" ? "closed"
            : paneState === "permission-blocked" ? "blocked"
              : paneState === "offline" ? "offline"
                : paneState === "choosing" ? "choosing"
                  : paneState === "unsupported" ? "unsupported"
                    : "ready";
  return {
    "data-surface-owner": owner,
    "data-surface-lifecycle": lifecycle,
    "data-surface-access": access,
    "data-surface-lease-held": String(access === "control"),
    "data-surface-can-control": String(!isFile && canControl),
    "data-surface-focused": String(focused),
  };
}

export type WorkspaceSurfaceContractEvent =
  | { type: "focus"; focused: boolean }
  | { type: "request"; operation: WorkspaceSurfaceOperation }
  | { type: "owner-opened"; owner: WorkspaceSurfaceOwner; canControl: boolean; leaseHeld?: boolean }
  | { type: "owner-control-granted"; owner: WorkspaceSurfaceOwner; leaseHeld: boolean }
  | { type: "owner-handback-complete"; owner: WorkspaceSurfaceOwner; leaseHeld: boolean }
  | { type: "owner-reconnected"; owner: WorkspaceSurfaceOwner; access: WorkspaceSurfaceAccess; leaseHeld: boolean }
  | { type: "owner-closed"; owner: WorkspaceSurfaceOwner }
  | { type: "owner-revoked"; owner: WorkspaceSurfaceOwner }
  | { type: "owner-operation-failed"; owner: WorkspaceSurfaceOwner; operation: WorkspaceSurfaceOperation; message: string }
  | { type: "owner-failed"; owner: WorkspaceSurfaceOwner; message: string };

export function createWorkspaceSurfaceContract(
  owner: WorkspaceSurfaceOwner,
  id: string,
  canControl = false,
): WorkspaceSurfaceContractState {
  return { id, owner, focused: false, lifecycle: "closed", access: "read-only", leaseHeld: false, canControl };
}

/**
 * Reduce explicit UI intent and owner acknowledgements into one shared
 * handoff vocabulary. A request changes only presentation state; access and
 * lease state change only after an event from the fixed domain owner.
 */
export function transitionWorkspaceSurface(
  state: WorkspaceSurfaceContractState,
  event: WorkspaceSurfaceContractEvent,
): WorkspaceSurfaceContractState {
  if (event.type === "focus") return { ...state, focused: event.focused };
  if (event.type === "request") {
    // Cleanup has priority over any in-flight open/takeover/reconnect request;
    // duplicate cleanup stays idempotent while close is pending.
    if (event.operation === "close") {
      return state.lifecycle === "closed" || state.pending === "close" ? state : { ...state, pending: "close" };
    }
    // A handback can cancel a takeover before its owner acknowledgement arrives.
    if (event.operation === "handback" && state.pending === "takeover") return { ...state, pending: "handback" };
    if (state.pending) return state;
    switch (event.operation) {
      case "open":
        return state.lifecycle === "closed" || state.lifecycle === "failed"
          ? { ...state, lifecycle: "loading", pending: "open", error: undefined }
          : state;
      case "takeover":
        return state.lifecycle === "ready" && state.access === "observe" && state.canControl
          ? { ...state, pending: "takeover", error: undefined }
          : state;
      case "handback":
        return state.lifecycle === "ready" && state.access === "control" && state.leaseHeld
          ? { ...state, pending: "handback" }
          : state;
      case "reconnect":
        return state.lifecycle !== "closed" && state.lifecycle !== "revoked"
          ? { ...state, lifecycle: "reconnecting", pending: "reconnect", error: undefined }
          : state;
    }
  }
  // A workspace adapter cannot acknowledge another owner's operation.
  if (event.owner !== state.owner) return state;
  switch (event.type) {
    case "owner-opened":
      if (state.owner === "file-preview" && event.leaseHeld) return state;
      return { ...state, lifecycle: "ready", access: event.leaseHeld ? "control" : state.owner === "file-preview" ? "read-only" : "observe", leaseHeld: Boolean(event.leaseHeld), canControl: state.owner !== "file-preview" && event.canControl, pending: state.pending === "close" ? "close" : undefined, error: undefined };
    case "owner-control-granted":
      if (state.owner === "file-preview" || !event.leaseHeld || !state.canControl || state.pending !== "takeover") return state;
      return { ...state, access: "control", leaseHeld: true, pending: undefined };
    case "owner-handback-complete":
      if (event.leaseHeld || (state.pending !== "handback" && state.pending !== "close" && state.lifecycle !== "failed")) return state;
      return { ...state, lifecycle: state.lifecycle === "failed" ? "ready" : state.lifecycle, access: state.owner === "file-preview" ? "read-only" : "observe", leaseHeld: false, pending: state.pending === "close" ? "close" : undefined, error: undefined };
    case "owner-reconnected":
      if (state.pending !== "reconnect") return state;
      if (state.owner === "file-preview" && (event.access === "control" || event.leaseHeld)) return state;
      return { ...state, lifecycle: "ready", access: event.access, leaseHeld: event.leaseHeld, pending: undefined, error: undefined };
    case "owner-closed":
      return { ...state, focused: false, lifecycle: "closed", access: "read-only", leaseHeld: false, pending: undefined, error: undefined };
    case "owner-revoked":
      return { ...state, focused: false, lifecycle: "revoked", access: "observe", leaseHeld: false, pending: undefined };
    case "owner-operation-failed":
      if (state.pending !== event.operation) return state;
      if (event.operation === "handback") return { ...state, focused: false, lifecycle: "failed", access: "read-only", leaseHeld: false, pending: state.pending === "close" ? "close" : undefined, error: event.message };
      return { ...state, pending: event.operation === "close" ? "close" : undefined, error: event.message };
    case "owner-failed":
      return { ...state, focused: false, lifecycle: "failed", access: "read-only", leaseHeld: false, pending: state.pending === "close" || state.pending === "handback" ? state.pending : undefined, error: event.message };
    default:
      return state;
  }
}

/** Small owner-local adapter for reporting the shared contract from a pane. */
export class WorkspaceSurfaceHandoff {
  private current: WorkspaceSurfaceContractState;

  constructor(owner: WorkspaceSurfaceOwner, id: string, canControl = false) {
    this.current = createWorkspaceSurfaceContract(owner, id, canControl);
  }

  get state(): WorkspaceSurfaceContractState { return this.current; }

  dispatch(event: WorkspaceSurfaceContractEvent): WorkspaceSurfaceContractState {
    this.current = transitionWorkspaceSurface(this.current, event);
    return this.current;
  }
}

/** One operator-visible state vocabulary for file, browser and device panes. */
export type WorkspacePaneState = WorkspaceSurfacePaneState;

export function projectRemoteSurfaceState(state: RemoteSurfaceState, authorized = true): WorkspacePaneState {
  if (!authorized || state === "blocked") return "permission-blocked";
  if (state === "offline") return "offline";
  if (state === "revoked") return "revoked";
  switch (state) {
    case "ready": return "ready";
    case "connecting": return "loading";
    case "disconnected": return "reconnecting";
    case "viewer": return "observe";
    case "controller": return "controlling";
    case "failed": return "failed";
  }
}

export type FilePreviewStateName = "idle" | "resolving" | "loadingText" | "loadingListing" | "ready" | "choosing" | "unsupported" | "error";
export function projectFilePreviewState(open: boolean, status: FilePreviewStateName): WorkspacePaneState {
  if (!open) return "closed";
  if (status === "idle" || status === "resolving" || status === "loadingText" || status === "loadingListing") return "loading";
  if (status === "ready") return "ready";
  if (status === "choosing") return "choosing";
  if (status === "unsupported") return "unsupported";
  return "failed";
}

type ReadinessLike = Pick<DesktopReadiness, "state"> & Partial<Pick<DesktopReadiness, "reasonCode" | "recovery" | "inputAllowed" | "sessionType">>;
type SessionLike = Pick<DesktopSession, "connectionState" | "controller" | "leaseId" | "leaseEpoch"> & Partial<Pick<DesktopSession, "selectedDisplayId" | "codec" | "expiresAt">>;

export function requiresWaylandConsent(readiness?: ReadinessLike): boolean {
  return readiness?.state === ReadinessState.PERMISSION_REQUIRED && readiness.reasonCode === "wayland_portal_consent_required";
}

export function waylandViewOnly(readiness?: ReadinessLike): boolean {
  return readiness?.state === ReadinessState.READY && readiness.sessionType === "wayland" && !readiness.inputAllowed;
}

type DesktopGuidance = {
  title: string;
  help: string;
  watch?: boolean;
  login?: boolean;
};

const guidance: ReadonlyMap<string, DesktopGuidance> = new Map([
  ["mac_console_mismatch", { title: "Different account", help: "Switch to the account you linked on the Mac.", watch: true }],
  ["mac_console_unverified", { title: "Check the Mac", help: "We couldn’t check who’s signed in. Check the Mac and try again." }],
  ["mac_session_unverified", { title: "Desktop unavailable", help: "You’re signed in. Restart the desktop companion on the Mac." }],
  ["no_aqua_session", { title: "Waiting for sign-in", help: "Unlock or sign in on the Mac.", watch: true, login: true }],
  ["no_interactive_session", { title: "Waiting for sign-in", help: "Sign in on the Windows computer and open Device Control Companion.", watch: true, login: true }],
  ["screen_locked", { title: "Screen locked", help: "Unlock this computer at its keyboard.", watch: true, login: true }],
  ["native_build_required", { title: "Update needed", help: "Install the native Mac companion built with the Apple SDK and CGO." }],
  ["display_size_unsupported", { title: "Display too large", help: "Choose a lower resolution for the main display." }],
  ["no_display", { title: "Waiting for a display", help: "Connect a screen or wake it up.", watch: true }],
  ["display_not_selected", { title: "Choose a display", help: "Choose an available display on that computer." }],
  ["screen_recording_required", { title: "Screen access needed", help: "On the Mac, open Privacy & Security → Screen Recording and allow the desktop companion.", watch: true }],
  ["accessibility_required", { title: "Control access needed", help: "On the Mac, open Privacy & Security → Accessibility and allow the desktop companion.", watch: true }],
  ["vp8_encoder_unavailable", { title: "Video unavailable", help: "Install FFmpeg with the libvpx VP8 encoder on the computer running the companion." }],
  ["wayland_session_inactive", { title: "Screen locked", help: "Sign in or unlock the linked Linux computer.", watch: true, login: true }],
  ["wayland_portal_unavailable", { title: "Screen sharing unavailable", help: "Check the desktop portal and PipeWire in the selected Wayland login." }],
  ["companion_unavailable", { title: "Setup needed", help: "Open the desktop companion on the linked computer." }],
  ["probe_pending", { title: "Checking desktop…", help: "Waiting for the computer to respond.", watch: true }],
]);

export function desktopGuidance(code?: string) {
  return code ? guidance.get(code === "mac_console_inactive" ? "no_aqua_session" : code) : undefined;
}

export function desktopWaitReason(readiness?: ReadinessLike): string | undefined {
  if (!readiness || readiness.state === ReadinessState.READY || readiness.state === ReadinessState.OFFLINE) return;
  const action = desktopGuidance(readiness.reasonCode);
  return action?.watch ? action.title : undefined;
}

export function desktopRecovery(readiness?: ReadinessLike): string {
  return desktopGuidance(readiness?.reasonCode)?.help || readiness?.recovery || "Desktop control is unavailable.";
}

export function desktopOwnerState(readiness?: ReadinessLike, session?: SessionLike): RemoteSurfaceState {
  if (session?.connectionState === "revoked") return "revoked";
  if (session?.connectionState === "failed") return "failed";
  if (session?.connectionState === "disconnected") return "disconnected";
  if (session?.connectionState === "connecting") return "connecting";
  if (!readiness || readiness.state === ReadinessState.OFFLINE) return "offline";
  if (readiness.state !== ReadinessState.READY) return "blocked";
  if (session?.connectionState === "connected") return session.controller && !waylandViewOnly(readiness) ? "controller" : "viewer";
  return "ready";
}

export function projectDesktopState(state: RemoteSurfaceState, hasSession: boolean): WorkspacePaneState {
  return state === "connecting" && hasSession ? "reconnecting" : projectRemoteSurfaceState(state);
}

export function desktopPaneState(readiness?: ReadinessLike, session?: SessionLike): WorkspacePaneState {
  if (!session && desktopWaitReason(readiness)) return "loading";
  if (!session && readiness?.state === ReadinessState.FAILED) return "failed";
  return projectDesktopState(desktopOwnerState(readiness, session), Boolean(session));
}

export function canControlDesktop(readiness?: ReadinessLike, session?: SessionLike): boolean {
  return desktopPaneState(readiness, session) === "controlling" && Boolean(session?.leaseId) && (session?.leaseEpoch ?? 0n) > 0n;
}

export function desktopLeaseExpiresAt(session?: Pick<DesktopSession, "expiresAt">): number | undefined {
  if (!session?.expiresAt) return undefined;
  const { seconds, nanos } = session.expiresAt;
  const millis = Number(seconds) * 1000 + nanos / 1_000_000;
  return Number.isFinite(millis) && millis > 0 ? millis : undefined;
}

export function canSendDesktopInput(readiness?: ReadinessLike, session?: SessionLike): boolean {
  return canControlDesktop(readiness, session) && (desktopLeaseExpiresAt(session) ?? 0) > Date.now();
}

export function isWorkspaceNavigationKey(event: Pick<KeyboardEvent, "key">): boolean {
  return event.key === "Tab";
}

export function workspaceSurfaceTouchAction(controller: boolean): "none" | "auto" {
  return controller ? "none" : "auto";
}

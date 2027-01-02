import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { useEffect, useRef, useState } from "react";
import { ReadinessState, type DesktopReadiness } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import {
  CompanionOperationSchema,
  CompanionState,
  type CompanionOperation,
} from "@vrooli/proto-types/vrooli-bridge/v1/companion/companion_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { desktopGuidance } from "./workspaceSurfaceContract";
import { authenticatedLocalFetch } from "../../api/client";

type Action = "Install" | "Revoke";
type Props = { nodeId: string; targetName?: string; readiness?: DesktopReadiness; onRefresh: () => Promise<void> };

async function request(nodeId: string, method: Action | "Inspect", signal: AbortSignal) {
  const response = await authenticatedLocalFetch(
    "/api/v1/desktop-bridge/vrooli.vrooli_bridge.v1.companion.CompanionService/" + method,
    {
      method: "POST",
      signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ nodeId, confirmed: method !== "Inspect" }),
    },
  );
  if (!response.ok) throw new Error("Bridge unavailable");
  const operation = fromJson(CompanionOperationSchema, (await response.json()) as JsonValue);
  if (!operation.operationId || operation.nodeId !== nodeId) throw new Error("Unexpected companion receipt");
  return operation;
}

function outcome(result: CompanionOperation) {
  const recovery = desktopGuidance(result.reasonCode);
  if (recovery) return recovery.help;
  switch (result.reasonCode) {
    case "desktop_opt_in_required":
      return "The Bridge agent on this computer allows presence only. Enable Desktop companion on that agent, then try again.";
    case "artifact_not_installed":
      return "Install the Device Control companion for the paired user on this computer, then start it here.";
    case "launch_agent_still_stopping":
      return "The previous companion is still closing. Wait a few seconds and try setup again.";
    case "launch_agent_bootstrap_failed":
      return "Sign in on the Mac and enable the Vrooli background item in Login Items. Then retry setup.";
    case "forget_failed":
      return "Close the companion on Windows and run device-control-companion.exe --forget-sharing before reconnecting.";
    case "linux_service_not_provisioned":
      return "Complete desktop setup in the approved Linux login first.";
    case "unmanaged_window":
      return "Open or close Device Control Companion in the paired Windows login. Do not run it as administrator.";
    case "companion_probe_failed":
      return "Check the companion window on this computer. Approve the prompt, then refresh.";
  }
  switch (result.state) {
    case CompanionState.READY:
      return "The companion is connected. Choose whether to view or control the desktop.";
    case CompanionState.REVOKED:
      return "Desktop sharing stopped.";
    case CompanionState.INSTALLING:
      return "Bridge is still waiting for this computer. Check its screen for a prompt, then refresh.";
    case CompanionState.DEGRADED:
      return "The companion needs attention on this computer. Check local permissions and refresh.";
    default:
      return "The computer did not confirm the change. Check its Bridge connection before trying again.";
  }
}

export function CompanionSetup({ nodeId, targetName, readiness, onRefresh }: Props) {
  const [action, setAction] = useState<Action>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const active = useRef<AbortController>();
  useEffect(() => () => active.current?.abort(), []);

  const apply = async (choice: Action) => {
    if (active.current) return;
    const abort = new AbortController();
    active.current = abort;
    setBusy(true);
    setMessage("Waiting for the selected computer…");
    try {
      let result = await request(nodeId, choice, abort.signal);
      const id = result.operationId;
      for (let i = 0; i < 10 && result.state === CompanionState.INSTALLING; i++) {
        await new Promise((resolve) => setTimeout(resolve, 750));
        if (abort.signal.aborted) return;
        result = await request(nodeId, "Inspect", abort.signal);
        if (result.operationId !== id) throw new Error("The active operation changed");
      }
      if (!abort.signal.aborted) {
        setMessage(outcome(result));
        if (
          result.state === CompanionState.REVOKED ||
          result.state === CompanionState.READY ||
          result.state === CompanionState.DEGRADED
        )
          await onRefresh();
      }
    } catch {
      if (!abort.signal.aborted)
        setMessage("No confirmation from Bridge. Check the computer and refresh before retrying.");
    } finally {
      active.current = undefined;
      setBusy(false);
      setAction(undefined);
    }
  };

  const connected =
    readiness &&
    readiness.state !== ReadinessState.OFFLINE &&
    readiness.state !== ReadinessState.UNSPECIFIED &&
    readiness.reasonCode !== "companion_unavailable" &&
    (readiness.state !== ReadinessState.FAILED || Boolean(readiness.companionVersion));
  return (
    <aside className="desktop-companion mt-3 rounded-xl border border-wc-border p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <strong>{connected ? "Desktop companion" : "Connect this computer"}</strong>
        {!action && (
          <Button size="sm" variant="secondary" onClick={() => { setAction(connected ? "Revoke" : "Install"); }}>
            {connected ? "Stop companion" : "Set up desktop"}
          </Button>
        )}
      </div>
      {readiness?.recovery === "install_ffmpeg_for_webrtc" && (
        <p>HTTPS video is ready. Install FFmpeg with libvpx on this computer for WebRTC.</p>
      )}
      {action && (
        <div className="mt-2 grid gap-2">
          <p>
            {action === "Install" ? (
              <>
                <strong>{targetName ?? nodeId}</strong> must already have the companion installed. Start it for the
                paired user only if they agree to share their main screen and allow input. On a Mac, approve Screen
                Recording and Accessibility locally. On Windows, approval applies to this pairing until you stop sharing.
                On Linux, the screen picker may offer Remember This Selection.
              </>
            ) : (
              <>
                Stop the companion on <strong>{targetName ?? nodeId}</strong>? This ends desktop access for all
                viewers on that computer.
              </>
            )}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" disabled={busy} onClick={() => void apply(action)}>
              {action === "Install" ? "Start companion" : "Confirm stop"}
            </Button>
            <Button size="sm" disabled={busy} variant="ghost" onClick={() => { setAction(undefined); }}>
              Cancel
            </Button>
          </div>
        </div>
      )}
      {message && (
        <p className="mt-2" role="status">
          {message}
        </p>
      )}
    </aside>
  );
}

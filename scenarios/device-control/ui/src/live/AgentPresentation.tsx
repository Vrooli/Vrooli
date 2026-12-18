import { useLayoutEffect, useRef, type RefObject } from "react";
import { createPresentation, type Presentation } from "@vrooli/surface-presentation";
import { fetchActivity, type Surface } from "../api/surfaces";
import { onOperatorChange, operatorScope, useOperatorScope } from "../app/operator";
import { usePreferences } from "../app/preferences";
import { usePresentationOptions } from "../components/usePresentationOptions";
import type { Viewer } from "./useViewer";
import "./presentation.css";

type PresentationView = Pick<Viewer, "view" | "painted">;

interface Props {
  surface: Surface;
  viewer: PresentationView;
  status: RefObject<HTMLSpanElement>;
}
export function AgentPresentation({ surface, viewer, status }: Props) {
  const scope = useOperatorScope();
  const prefs = usePreferences();
  const options = usePresentationOptions();
  const { id, agent_run_id, control_id } = surface;
  const { view, painted } = viewer;
  const { width, height } = view.size ?? {};
  const canvas = useRef<HTMLCanvasElement>(null);
  const current = useRef<Presentation>();
  const visible =
    !!scope && !!view.mode && surface.availability === "ready" && surface.driver === "agent" &&
    surface.can_observe !== false && surface.screen_state !== "off" && surface.lock_state !== "locked" &&
    !prefs.privateCovers && prefs.devices[id]?.cover !== "private" && options.mode !== "off";

  useLayoutEffect(() => {
    if (!visible || !canvas.current || !painted.current) return;
    const presentation = createPresentation(canvas.current, {
      ...options,
      viewport: () => painted.current?.size ?? null,
      onAnnouncement: message => {
        if (status.current) status.current.textContent = message;
      },
    });
    current.current = presentation;
    // Discard the previous audience synchronously, even before React commits
    // the new owner. The feed cannot replace the frame viewer's authority.
    const release = onOperatorChange(() => presentation.destroy());
    presentation.follow(async signal => {
      const response = await fetchActivity(id, signal);
      if (response.headers.get("X-Surface-Scope") !== scope || operatorScope() !== scope) {
        await response.body?.cancel();
        throw new DOMException("Viewer changed", "AbortError");
      }
      return response;
    });
    return () => {
      release();
      presentation.destroy();
      current.current = undefined;
    };
  }, [agent_run_id, control_id, id, options, painted, scope, status, view.mode, visible]);

  // A viewport rotation invalidates previous positions without opening
  // another subscription or disturbing the current turn.
  useLayoutEffect(() => current.current?.clear(), [width, height]);

  return visible ? <canvas className="agent-presentation" aria-hidden ref={canvas} /> : null;
}

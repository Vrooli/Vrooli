import { useLayoutEffect, useRef, type MutableRefObject } from "react";
import { useTranslation } from "react-i18next";
import { createPresentation, type Presentation, type Size } from "@vrooli/surface-presentation";
import { strings } from "../../consts/strings";
import { fetchTarget, route, type WorkspaceTargetRef } from "./workspaceTargetAPI";

export type AgentView =
  | { turn: string; pane: MutableRefObject<Presentation | null> }
  | { turn: string; target: WorkspaceTargetRef };

interface Props {
  source: AgentView;
  frame: Size;
  viewport: Size;
  transform?: string;
}

/** Fit a transparent observer layer to the same letterboxed image as the
 * live player. It never reads the page, paints into a frame or handles input. */
export function AgentPresentation({ source, frame, viewport, transform }: Props) {
  const { t } = useTranslation();
  const canvas = useRef<HTMLCanvasElement>(null);
  const announcement = useRef<HTMLSpanElement>(null);
  const dimensions = useRef(viewport);
  const view = useRef<Presentation | null>(null);
  const pane = "pane" in source ? source.pane : undefined;
  const target = "target" in source ? source.target : undefined;
  const provider = target?.provider;
  const id = target?.id;

  useLayoutEffect(() => {
    if (dimensions.current.width !== viewport.width || dimensions.current.height !== viewport.height) {
      view.current?.clear();
    }
    dimensions.current = viewport;
  }, [viewport]);

  useLayoutEffect(() => {
    if (!canvas.current) return;
    const live = announcement.current;
    const display = createPresentation(canvas.current, {
      actor: t(strings.messagesPane.speaker.agent),
      labels: Object.fromEntries(Object.entries(strings.agentPresentation).map(([kind, label]) => [kind, t(label)])),
      viewport: () => dimensions.current,
      onAnnouncement: message => { if (live) live.textContent = message; },
    });
    view.current = display;
    if (pane) pane.current = display;
    else if (provider && id) display.follow(signal => fetchTarget(provider, route(id, "activity"), { signal }));
    return () => {
      if (pane?.current === display) pane.current = null;
      view.current = null;
      display.destroy();
    };
  }, [id, pane, provider, source.turn, t]);

  return <>
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 grid place-items-center overflow-hidden [container-type:size]">
      <canvas ref={canvas} data-testid="agent-presentation" className="block" style={{
        width: `min(100cqw, ${String(100 * frame.width / frame.height)}cqh)`,
        height: `min(100cqh, ${String(100 * frame.height / frame.width)}cqw)`,
        transform,
      }} />
    </div>
    <span ref={announcement} className="sr-only" aria-live="polite" aria-atomic="true" />
  </>;
}

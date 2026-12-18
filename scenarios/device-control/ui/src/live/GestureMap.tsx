import { useLayoutEffect, useRef } from "react";
import { EyeOff, LocateOff } from "lucide-react";
import { createPresentation, type Presentation } from "@vrooli/surface-presentation";
import type { RecordedAction } from "../api/surfaces";
import { usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import type { diagramFrames } from "./recordedGesture";
import "./presentation.css";

type DiagramFrame = ReturnType<typeof diagramFrames>[number];
export function GestureMap({ frame, step, playing }: {
  frame: DiagramFrame;
  step?: RecordedAction;
  playing: boolean;
}) {
  const { t } = useTranslation();
  const { reduceMotion, agentMotion } = usePreferences();
  const motion = useRef<Presentation>();
  const canvas = useRef<HTMLCanvasElement>(null);
  const { width, height } = frame?.size ?? {};
  const previous = useRef<number>();
  const mode = playing ? agentMotion : "instant";

  useLayoutEffect(() => {
    if (!canvas.current || !width || !height || agentMotion === "off") return;
    const display = createPresentation(canvas.current, {
      actor: "",
      mode,
      reducedMotion: reduceMotion,
      retain: true,
      viewport: () => ({ width, height }),
    });
    motion.current = display;
    return () => {
      display.destroy();
      motion.current = undefined;
      previous.current = undefined;
    };
  }, [agentMotion, height, mode, reduceMotion, width]);

  useLayoutEffect(() => {
    const display = motion.current;
    if (!display) return;
    if (!step || !frame?.event) {
      previous.current = undefined;
      display.clear();
      return;
    }
    // Jumping in the timeline must not imply intermediate gestures.
    if (!playing || previous.current !== step.seq - 1) display.clear();
    display.show(frame.event);
    previous.current = step.seq;
  }, [agentMotion, frame, playing, reduceMotion, step]);

  if (!width || !height || agentMotion === "off") return null;
  const aspectRatio = width / height;
  return (
    <figure className="gesture-figure">
      <div className="gesture-map" style={{
        aspectRatio,
        maxWidth: `calc(min(23dvh, 204px) * ${aspectRatio})`,
      }}>
        <canvas ref={canvas} className="agent-presentation" aria-hidden />
        {step && !frame?.event && (
          <div className="position-unknown">
            {step.redacted ? <EyeOff size={19} aria-hidden /> : <LocateOff size={19} aria-hidden />}
            <span>{t(step.redacted ? strings.live.redacted : strings.presentation.noPosition)}</span>
          </div>
        )}
      </div>
      <figcaption>
        {t(strings.presentation.diagram)} · <bdi dir="ltr">{width} × {height}</bdi>
        <span className="sr-only">{t(strings.presentation.stepHint)}</span>
      </figcaption>
    </figure>
  );
}

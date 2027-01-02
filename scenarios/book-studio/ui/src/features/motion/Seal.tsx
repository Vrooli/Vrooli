import { useEffect, useMemo, useRef, useState } from "react";

import { sceneAllowed, sceneRecord } from "./policy";
import { loadRiveRuntime, loadScene } from "./riveRuntime";
import { useMotionPreference } from "./useMotionPreference";
import "./motion.css";

export type SealGlyph = "star" | "check";

interface SealProps {
  glyph?: SealGlyph;
  /** Play the press once. Leave false to show the impression at rest. */
  pressing?: boolean;
  size?: number;
  className?: string;
}

const TICKS = Array.from({ length: 24 }, (_, index) => index * 15);

/**
 * The operator's stamp: a registration-style seal pressed onto a preferred
 * cover or a finished book. This drawing is the complete mark; the `seal`
 * motion scene replaces it only when the motion policy allows a micro scene.
 */
function SealDrawing({ glyph = "star", pressing = false, size = 40, className }: SealProps) {
  return (
    <svg
      className={["seal", className].filter(Boolean).join(" ")}
      data-pressing={pressing}
      viewBox="0 0 64 64"
      width={size}
      height={size}
      aria-hidden="true"
      focusable="false"
    >
      <circle cx="32" cy="32" r="29" className="seal-disc" />
      <circle cx="32" cy="32" r="26.5" className="seal-ring" />
      <circle cx="32" cy="32" r="18.5" className="seal-ring seal-ring-inner" />
      <g className="seal-ticks">
        {TICKS.map((angle) => (
          <line key={angle} x1="32" y1="7.5" x2="32" y2={angle % 45 === 0 ? 12.5 : 10.5} transform={`rotate(${String(angle)} 32 32)`} />
        ))}
      </g>
      {glyph === "star"
        ? <path className="seal-glyph" d="M32 20.5l3.4 7.4 8.1.9-6 5.5 1.7 8-7.2-4.1-7.2 4.1 1.7-8-6-5.5 8.1-.9Z" />
        : <path className="seal-glyph seal-glyph-line" d="M23.5 32.5l5.8 5.8L41 26.5" />}
    </svg>
  );
}

const GLYPH_NUMBER: Record<SealGlyph, number> = { check: 0, star: 1 };

/** "rgb(212, 67, 43)" → 0xAARRGGBB. */
function cssColorToArgb(color: string): number | null {
  const parts = /rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)/.exec(color);
  if (!parts) return null;
  const [red, green, blue] = [Number(parts[1]), Number(parts[2]), Number(parts[3])];
  return ((0xff << 24) | (red << 16) | (green << 8) | blue) >>> 0;
}

/**
 * The seal as a Rive scene. The vector drawing stays in place until the scene
 * has loaded, and for good if it cannot; the scene then takes over the same box.
 */
function SceneSeal({ glyph = "star", pressing = false, size = 40, className }: SealProps) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [playing, setPlaying] = useState(false);

  useEffect(() => {
    const element = canvas.current;
    if (!element) return;
    let cancelled = false;
    let cleanup: (() => void) | undefined;
    Promise.all([loadRiveRuntime(), loadScene("seal")]).then(([runtime, buffer]) => {
      if (cancelled) return;
      const rive = new runtime.Rive({
        buffer,
        canvas: element,
        autoplay: true,
        autoBind: true,
        stateMachine: sceneRecord("seal").stateMachine,
        enableSettling: true,
        layout: new runtime.Layout({ fit: runtime.Fit.Contain, alignment: runtime.Alignment.Center }),
        onLoad: () => {
          rive.resizeDrawingSurfaceToCanvas();
          const model = rive.viewModelInstance;
          if (!model) return;
          const ink = cssColorToArgb(getComputedStyle(element).color);
          const sizeProperty = model.number("size");
          const glyphProperty = model.number("glyph");
          const inkProperty = model.color("ink");
          if (sizeProperty) sizeProperty.value = size;
          if (glyphProperty) glyphProperty.value = GLYPH_NUMBER[glyph];
          if (inkProperty && ink !== null) inkProperty.value = ink;
          if (pressing) model.trigger("press")?.trigger();
          else { const stamped = model.boolean("stamped"); if (stamped) stamped.value = true; }
          setPlaying(true);
        },
      });
      cleanup = () => { rive.cleanup(); };
    }).catch(() => { /* the drawing remains */ });
    return () => { cancelled = true; cleanup?.(); };
  }, [glyph, pressing, size]);

  return (
    <span className={["seal-scene", className].filter(Boolean).join(" ")} style={{ inlineSize: size, blockSize: size }} data-playing={playing}>
      {!playing && <SealDrawing glyph={glyph} pressing={pressing} size={size} />}
      <canvas ref={canvas} className="seal-canvas" width={size} height={size} aria-hidden="true" />
    </span>
  );
}

export function Seal(props: SealProps) {
  const preference = useMotionPreference();
  const scene = useMemo(() => sceneAllowed("seal", preference), [preference]);
  return scene ? <SceneSeal {...props} /> : <SealDrawing {...props} />;
}

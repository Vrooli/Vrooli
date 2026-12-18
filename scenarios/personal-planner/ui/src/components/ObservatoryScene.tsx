import type { CSSProperties, ReactNode } from "react";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useTheme } from "../theme/ThemeProvider";
import { useSampledSceneColors } from "../theme/observatoryAppearance";
import { ProceduralSky } from "./ProceduralSky";

type SceneKind = "plan" | "focus" | "settings" | "goals" | "review";

/** Shared L0/L1/L2 scene composition. Pages own content; this owns the world behind it. */
export function ObservatoryScene({ kind, children, className = "" }: { kind: SceneKind; children: ReactNode; className?: string }) {
  const { resolved } = useTheme();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const sampled = useSampledSceneColors();
  const appearance = resolved === "dark" ? "night" : "day";
  const style: CSSProperties & {
    "--scene-sky-seam-day"?: string;
    "--scene-sky-seam-night"?: string;
    "--scene-band-aspect"?: string;
  } = {
    ...(sampled.day ? { "--scene-sky-seam-day": sampled.day } : {}),
    ...(sampled.night ? { "--scene-sky-seam-night": sampled.night } : {}),
    ...(sampled.aspect ? { "--scene-band-aspect": String(sampled.aspect) } : {}),
  };
  return <div className={`observatory scene-${kind} appearance-${appearance} ${isMobile ? "scene-mobile" : "scene-desktop"} ${className}`} style={style}>
    <div className="observatory-sky scene-sky" aria-hidden="true">
      <span className="observatory-sky-layer observatory-sky-day" />
      <span className="observatory-sky-layer observatory-sky-night" />
      <ProceduralSky showConstellation={kind === "goals"} />
      {kind === "plan" && <><span className="scene-lake scene-lake-day" /><span className="scene-lake scene-lake-night" /></>}
    </div>
    {(kind === "plan" || kind === "focus" || kind === "settings") && <div className="scene-plate" aria-hidden="true" />}
    <div className="scene-content">{children}</div>
  </div>;
}

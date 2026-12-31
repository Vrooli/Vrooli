import { useMemo } from "react";
import type { ControllerLayout } from "../live/controller";
import xboxRaw from "./art/controller-xbox.svg?raw";
import switchRaw from "./art/controller-switch.svg?raw";
import wiiRaw from "./art/controller-wii.svg?raw";

export interface ControllerArtView {
  viewBox: string;
  aspect: number;
}

export const controllerArtViews: Record<ControllerLayout, ControllerArtView> = {
  xbox: { viewBox: "0 140 1000 720", aspect: 1000 / 720 },
  // The Switch pair is cropped to the right Joy-Con half.
  switch: { viewBox: "0 0 1000 1000", aspect: 1 },
  wii: { viewBox: "350 0 300 1000", aspect: 300 / 1000 },
};

const sources: Record<ControllerLayout, string> = {
  xbox: xboxRaw,
  switch: switchRaw,
  wii: wiiRaw,
};
const cache = new Map<ControllerLayout, string>();

export function controllerArtMarkup(layout: ControllerLayout) {
  const cached = cache.get(layout);
  if (cached) return cached;
  const view = controllerArtViews[layout];
  const svg = sources[layout]
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<\?xml[^>]*\?>/i, "")
    .replace(
      /<svg\b[^>]*>/i,
      `<svg class="controller-art-svg" viewBox="${view.viewBox}" preserveAspectRatio="xMidYMid meet" aria-hidden="true">`,
    )
    .replace(/cls-/g, `${layout}-cls-`);
  cache.set(layout, svg);
  return svg;
}

export function ControllerArtwork({ layout, className }: { layout: ControllerLayout; className?: string }) {
  const markup = useMemo(() => controllerArtMarkup(layout), [layout]);
  return (
    <div
      className={className ? `controller-artwork ${className}` : "controller-artwork"}
      aria-hidden="true"
      dangerouslySetInnerHTML={{ __html: markup }}
    />
  );
}

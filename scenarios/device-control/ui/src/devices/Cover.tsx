import { memo, type ReactNode } from "react";
import { Clapperboard, Globe, Monitor, Settings, Workflow } from "lucide-react";

import canyon from "./art/canyon.webp";
import coast from "./art/coast.webp";
import contours from "./art/contours.webp";
import dunes from "./art/dunes.webp";
import forest from "./art/forest.webp";
import glacier from "./art/glacier.webp";
import harbor from "./art/harbor.webp";
import skyline from "./art/skyline.webp";
import { kinds, type Kind } from "./identity";

// Only original illustrations belong here. Render a shared, lazy image per
// scene so a large inventory never allocates a drawing buffer for every tile.
const scenes: Record<Kind, readonly [string, ...string[]]> = {
  browser: [harbor, skyline, glacier, forest, canyon, coast, dunes],
  desktop: [coast, skyline],
  device: [dunes, glacier],
  emulator: [contours],
  tv: [canyon],
  speaker: [forest, skyline],
  other: [forest],
};

interface Illustration {
  kind: Kind;
  id?: string;
  variant?: number;
}
function Landscape({ kind, id, variant = 0 }: Illustration) {
  let hash = 0;
  for (const character of id ?? "") hash = (hash * 31 + character.charCodeAt(0)) >>> 0;
  const choices = scenes[kind];
  const image = choices[variant % choices.length] ?? choices[0];
  const style = id
    ? {
        filter: "hue-rotate(" + String((hash % 67) - 33) + "deg)",
        transform: hash % 2 ? "scaleX(-1)" : undefined,
      }
    : undefined;
  return (
    <span className="illustration" style={style}>
      <img alt="" loading="lazy" decoding="async" src={image} />
    </span>
  );
}

export const Cover = memo(function Cover({
  kind,
  id,
  variant,
  hidden = false,
  children,
}: Illustration & { hidden?: boolean; children?: ReactNode }) {
  const Icon = kinds[kind];
  const phone = kind === "device" || kind === "emulator";
  // Children are the device's own state, such as its lock screen. They sit on
  // the screen of the drawn device and stay reachable; the drawing is decoration.
  const state = children ? <div className="cover-state">{children}</div> : null;
  if (hidden)
    return (
      <div aria-hidden={!children} className="artwork icon-cover">
        <Icon size={60} strokeWidth={1.5} aria-hidden />
        {state}
      </div>
    );
  return (
    <div aria-hidden={!children} className={`artwork cover-${kind}`}>
      {phone ? (
        <div className="phone-illustration">
          <Landscape kind={kind} id={id} variant={variant} />
          <span />
          {state}
        </div>
      ) : (
        <Landscape kind={kind} id={id} variant={variant} />
      )}
      {!phone && state}
      {kind === "browser" && (
        <div className="browser-illustration">
          <Globe size={15} />
          <i />
          <i />
          <i />
        </div>
      )}
      {kind === "desktop" && (
        <div className="dock">
          {[Monitor, Globe, Clapperboard, Workflow, Settings].map((Glyph, i) => (
            <Glyph
              key={i}
              size={18}
              style={{ background: ["#246aba", "#168f89", "#e65740", "#7953ca", "#535968"][i] }}
            />
          ))}
        </div>
      )}
      {kind === "tv" && (
        <div className="tv-illustration">
          <span />
        </div>
      )}
    </div>
  );
});

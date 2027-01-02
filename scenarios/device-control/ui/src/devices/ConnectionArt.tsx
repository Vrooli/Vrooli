import { useId } from "react";
import type { ConnectionKind } from "./Connect";
import coast from "./art/coast.webp";
import dunes from "./art/dunes.webp";
import skyline from "./art/skyline.webp";
import canyon from "./art/canyon.webp";
import forest from "./art/forest.webp";
import contours from "./art/contours.webp";
import { ControllerArt } from "./ControllerArt";
import "./connections.css";

const scenes = {
  desktop: [coast, "#c8e7e6"],
  browser: [skyline, "#c9e4f6"],
  chrome: [skyline, "#c9e4f6"],
  android: [forest, "#d2ebd9"],
  ios: [dunes, "#f6dfbf"],
  tv: [canyon, "#ebd4c8"],
  emulator: [contours, "#dcdcf7"],
  controller: [forest, "#d2ebd9"],
  custom: [contours, "#e4e1f7"],
} as const;

// Connection cards and the full-size instructions share one set of illustrations.
export function ConnectionArt({ kind, compact = false }: { kind: ConnectionKind; compact?: boolean }) {
  const id = useId().replace(/:/g, "");
  if (kind === "controller") {
    return (
      <div className={compact ? "connect-scene controller-scene compact" : "connect-scene controller-scene"} aria-hidden="true">
        <ControllerArt />
      </div>
    );
  }
  const [scenery, tone] = scenes[kind];
  const phone = kind === "android" || kind === "emulator" || kind === "ios";
  const browser = kind === "browser" || kind === "chrome";
  const tvLike = kind === "tv";
  const custom = kind === "custom";
  const w = phone ? 46 : tvLike ? 152 : custom ? 86 : 140;
  const h = phone ? 91 : browser ? 84 : custom ? 72 : tvLike ? 78 : 78;
  const r = phone ? 11 : browser ? 9 : 6;
  const x = (220 - w) / 2,
    y = kind === "desktop" ? 14 : custom ? 16 : tvLike ? 20 : (120 - h) / 2;
  const inset = browser ? 0 : 3;
  return (
    <div
      className={compact ? "connect-scene compact" : "connect-scene"}
      style={{ backgroundColor: tone }}
      aria-hidden="true"
    >
      <svg viewBox="0 0 220 120" fill="none">
        <defs>
          <linearGradient id={id + "edge"} x1="0" y1="0" x2="1" y2="1">
            <stop stopColor="#415b5c" />
            <stop offset=".6" stopColor="#15272b" />
            <stop offset="1" stopColor="#0c161a" />
          </linearGradient>
          <clipPath id={id + "display"}>
            <rect x={x + inset} y={y + inset} width={w - 2 * inset} height={h - 2 * inset} rx={r - inset} />
          </clipPath>
          <radialGradient id={id + "shade"}>
            <stop stopColor="#183137" stopOpacity=".28" />
            <stop offset="1" stopColor="#24322f" stopOpacity="0" />
          </radialGradient>
        </defs>
        <ellipse cx="110" cy="108" rx={phone ? 42 : 85} ry="8" fill={"url(#" + id + "shade)"} />
        {kind === "desktop" && (
          <g>
            <path d="M98 89h24l2 14H96z" fill="#8ea9ab" />
            <rect x="86" y="102" width="48" height="4" rx="2" fill="#526e70" />
          </g>
        )}
        {kind === "tv" && (
          <path d="M55 96l-8 9m117-9 8 9" stroke="#19292b" strokeWidth="4" strokeLinecap="round" />
        )}
        <g className={phone || browser ? "connect-float" : ""}>
          {kind === "ios" && (
            <g transform="rotate(-9 100 60)">
              <rect x="62" y="22" width="61" height="75" rx="7" fill="#8f755a" />
              <rect x="65" y="25" width="55" height="69" rx="5" fill="#ffd89d" />
              <circle cx="89" cy="57" r="15" fill="#ec9268" />
            </g>
          )}
          {kind === "emulator" &&
            [-29, -15, 29, 15].map((n, i) => (
              <rect
                key={n}
                x={x + n}
                y={y + (i % 2 ? 4 : 9)}
                width={w}
                height={h - (i % 2 ? 8 : 18)}
                rx="9"
                stroke="#494a85"
                strokeDasharray={i % 2 ? "none" : "3 3"}
                fill={i % 2 ? "#adace3" : "none"}
                opacity={i % 2 ? ".8" : ".4"}
              />
            ))}
          <g transform={kind === "ios" ? "translate(14 0)" : ""}>
            <rect
              x={x}
              y={y}
              width={w}
              height={h}
              rx={r}
              fill={browser ? "#fff" : "url(#" + id + "edge)"}
              stroke={browser ? "#ffffff" : "#33484d"}
              strokeWidth=".7"
            />
            <g clipPath={"url(#" + id + "display)"}>
              <image href={scenery} width={w} height={h} x={x} y={y} preserveAspectRatio="xMidYMid slice" />
              {browser && (
                <g>
                  <rect x={x} y={y} width={w} height="15" fill="#fffefb" />
                  {[0, 1, 2].map((i) => (
                    <circle
                      key={i}
                      cx={x + 8 + 6 * i}
                      cy={y + 7.5}
                      r="1.7"
                      fill={["#e48665", "#e7b550", "#519884"][i]}
                    />
                  ))}
                  <rect x="70" y={y + 4} width="98" height="7.5" rx="3.75" fill="#e6eded" />
                  <rect x="73" y="52" width="74" height="13" rx="6.5" fill="white" opacity=".96" />
                  <path d="M83 59h35" stroke="#bbcfd2" strokeWidth="2" strokeLinecap="round" />
                  <circle className="connect-pulse" cx="140" cy="58.5" r="4.5" fill="#0b7559" />
                </g>
              )}
              {phone && (
                <g>
                  {kind === "ios" ? (
                    <rect x="103" y="20" width="14" height="4" rx="2" fill="#142023" />
                  ) : (
                    <circle cx="110" cy="21" r="1.8" fill="#142023" />
                  )}
                  <rect x="102" y="98" height="1.5" width="16" rx="1" fill="#f5fbff" />
                  {[0, 1, 2].map((i) => (
                    <rect
                      key={i}
                      x={97 + 10 * i}
                      y="84"
                      width="6.5"
                      height="6.5"
                      rx="2"
                      fill={["#e9ffe9", "#ffd08e", "#abddff"][i]}
                    />
                  ))}
                </g>
              )}
            </g>
            {custom && (
              <g>
                <rect x={x + 3} y={y + 3} width={w - 6} height={h - 6} rx="4" fill="none" stroke="#fff" strokeOpacity=".85" strokeWidth="1.6" strokeDasharray="3 3" />
                <path d="M110 37l4.2 10.2 11 .8-8.4 7.2 2.6 10.6-9.4-5.6-9.4 5.6 2.6-10.6-8.4-7.2 11-.8z" fill="#fff" opacity=".95" />
                <circle cx="110" cy="109" r="5" fill="#8d86c9" opacity=".35" />
              </g>
            )}
            {browser && (
              <path
                className="connect-arrow"
                d="M139 58l4 22 5-6 5 8 4-3-5-7 8-1z"
                fill="#122c30"
                stroke="#fff"
                strokeWidth="1.7"
                strokeLinejoin="round"
              />
            )}
          </g>
        </g>
        {kind === "android" && (
          <g>
            <path
              d="M110 111v2q0 4-6 4H70q-14 0-14-14V71"
              stroke="#487669"
              strokeWidth="4"
              strokeLinecap="round"
            />
            <rect x="51" y="63" width="10" height="12" rx="3" fill="#305947" />
            <rect x="53" y="57" width="6" height="7" rx="1" fill="#f5faf6" />
            <rect x="104" y="105" width="12" height="7" rx="2" fill="#385c4d" />
          </g>
        )}
        {kind === "tv" && (
          <g transform="rotate(12 178 82)" className="connect-remote">
            <rect x="169" y="47" width="20" height="61" rx="9" fill="#17262d" stroke="#fff3" />
            <circle cx="179" cy="56" r="2" fill="#f97e60" />
            <circle cx="179" cy="71" r="6" fill="none" stroke="#8a9b9d" strokeWidth="2" />
            <circle cx="179" cy="71" r="2.3" fill="#d4e7df" />
            <rect x="174" y="85" width="10" height="3" rx="1.5" fill="#74817f" />
          </g>
        )}
      </svg>
    </div>
  );
}

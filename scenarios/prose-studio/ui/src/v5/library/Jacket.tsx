import type { CSSProperties } from "react";
import { design } from "./artwork";

const images = import.meta.glob<string>("./art/*.svg", {
  query: "?url",
  import: "default",
  eager: true,
});
const asset = (name: string) => images[`./art/${name}.svg`];
const clip = (s: string, n: number) =>
  Array.from(s).length > n
    ? Array.from(s)
        .slice(0, n - 1)
        .join("") + "…"
    : s;
type Props = {
  name: string;
  format: string;
  artwork?: string;
  title?: string;
  words?: number;
  pinned?: boolean;
};

export function Jacket({ name, format, artwork, title, words, pinned }: Props) {
  const { kind, choice, rotation, illustrated } = design(name, format, artwork);
  const label = clip(name, 24),
    piece = clip(title || "Untitled", 20),
    stamp = clip(format, 16).toUpperCase();
  const scene = (
    <>
      <image href={asset("motif" + String(choice))} width="320" height="350" />
      {choice === 7 && (
        <text
          x="162"
          y="163"
          fill="#ffe4af"
          textAnchor="middle"
          fontFamily="Lit"
          fontSize="85"
        >
          {Array.from(name)[0]}
        </text>
      )}
    </>
  );
  const print = (
    x: number,
    y: number,
    value: string,
    width: number,
    size: number,
    fill: string,
    font = "Lit",
    weight = 700,
  ) => (
    <text
      x={x}
      y={y}
      fontFamily={font}
      fontSize={Math.min(size, width / Math.max(1, value.length * 0.59))}
      fontWeight={weight}
      fill={fill}
      textAnchor="middle"
    >
      {value}
    </text>
  );
  const ink = () => {
    switch (kind) {
      case "news":
        return (
          <g transform="rotate(-2 160 180)">
            {print(160, 49, label, 230, 37, "#242020")}
            {print(157, 71, stamp, 195, 9, "#41352e", "Arc")}
            {print(160, 107, piece, 220, 27, "#191820")}
            {illustrated && (
              <svg
                x={35}
                y={123}
                width={171}
                height={117}
                viewBox="0 0 320 219"
                style={{ filter: "grayscale(.9) sepia(.45)" }}
              >
                {scene}
              </svg>
            )}
            {print(
              119,
              253,
              words === undefined ? "" : String(words) + " words",
              168,
              10,
              "#332824",
            )}
          </g>
        );
      case "mag":
        return (
          <g transform="rotate(-5 160 170)">
            {illustrated && (
              <>
                <svg
                  x={36}
                  y={12}
                  width={246}
                  height={318}
                  viewBox="0 0 320 350"
                  preserveAspectRatio="xMidYMid slice"
                >
                  {scene}
                </svg>
                <path d="M36 12H282V74H36Z" fill="#132339" />
              </>
            )}
            {print(
              157,
              illustrated ? 52 : 76,
              label,
              224,
              illustrated ? 38 : 61,
              "#fff5cb",
              "Arc",
              820,
            )}
            {print(157, 293, piece, 199, 21, "#fff6d5")}
          </g>
        );
      case "mail":
        return (
          <g transform="rotate(4 160 180) rotate(-10 150 150)">
            {print(127, 122, label, 142, 22, "#b44932")}
            {print(129, 147, piece, 145, 15, "#403041")}
          </g>
        );
      case "field":
        return (
          <g transform="rotate(3 160 180)">
            {print(147, 57, stamp, 155, 15, "#ebd18f", "Arc")}
            {print(148, 275, label, 156, 20, "#1e4038")}
          </g>
        );
      case "script":
        return (
          <g transform="rotate(-4 160 180)">
            {print(162, 145, label, 193, 26, "#18334f", "monospace")}
            {print(162, 168, stamp, 175, 12, "#26486a", "monospace")}
          </g>
        );
      case "folder":
        return (
          <g transform="rotate(3 160 180)">
            {print(160, 211, label, 210, 25, "#7f4324")}
            {print(160, 235, stamp, 188, 12, "#874934", "Arc")}
          </g>
        );
      case "poem":
        return (
          <g transform="rotate(6 160 170)">
            {print(156, 84, label, 178, 23, "#522147")}
          </g>
        );
      default:
        return (
          <g transform="rotate(-2 162 170)">
            {print(153, 65, label, 206, 25, "#203951")}
            {print(154, 123, stamp, 180, 14, "#3e4d68", "Arc")}
          </g>
        );
    }
  };
  const style: CSSProperties & { "--hue": string } = {
    "--hue": String(rotation ?? 0) + "deg",
  };
  return (
    <div className={"jacket obj-" + kind} aria-hidden="true" style={style}>
      {kind === "book" ? (
        <div className="buckram">
          <svg className="cover" viewBox="0 0 320 350">
            {scene}
          </svg>
          <div className="foil">
            <div>{label}</div>
            <span>✦</span>
          </div>
        </div>
      ) : (
        <svg className="object" viewBox="0 0 320 350">
          <image href={asset(kind)} width="320" height="350" />
          {ink()}
        </svg>
      )}
      {pinned && <i className="ribbon" />}
    </div>
  );
}

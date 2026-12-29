import { useGo } from "../app/navigation";
import { useWords } from "../app/words";
import type { SendSource } from "../app/workspace";
import type { Size } from "./export";

const options = [
  ["full", "Full size"],
  ["web", "To share"],
  ["square", "Square post"],
  ["print", "To print"],
  ["clear", "Clear background"],
  ["custom", "Custom size"],
] as const;
const formats = ["png", "jpeg", "webp"] as const;

export interface ExportSettings {
  size: Size;
  format: string;
  quality: number;
  paper: string;
  edge: string;
}

export function SendOutSettings({
  source,
  settings,
  change,
  close,
  invalidEdge,
}: {
  source: SendSource;
  settings: ExportSettings;
  change: (next: ExportSettings) => void;
  close: () => void;
  invalidEdge: boolean;
}) {
  const w = useWords();
  const nav = useGo();
  const { size, quality, format, paper, edge } = settings;
  const maxEdge = Math.max(source.width, source.height);
  const tip = {
    web: String(Math.min(maxEdge, 2048)) + " px · " + (size === "web" ? format.toUpperCase() : "JPEG"),
    full: [source.width, source.height].join(" × "),
    print: (
      <bdi dir="ltr">
        {(source.width / 300).toFixed(1)} × {(source.height / 300).toFixed(1)} {w("inches")}
      </bdi>
    ),
    square: "1080 × 1080",
    clear: "PNG",
    custom: w("Keep proportions"),
  };
  const select = (value: Size) => {
    if (size === value) return;
    const next = value === "custom" ? format : value === "full" || value === "clear" ? "png" : "jpeg";
    change({ ...settings, size: value, format: next });
  };
  const [pw = 0, ph = 0] = paper.split("x").map(Number);
  return (
    <>
      <div className="tz-size" role="group" aria-label={w("Size")}>
        {options.map(([value, label]) => (
          <button key={value} aria-pressed={value === size} onClick={() => select(value)}>
            <b>{w(label)}</b>
            <small>
              {value === "custom" || value === "print" ? tip[value] : <bdi dir="ltr">{tip[value]}</bdi>}
            </small>
          </button>
        ))}
      </div>
      {size === "custom" && (
        <label className="tz-check">
          <span>
            {w("Long edge (px)")}
            <small dir="ltr">1 – {maxEdge}</small>
          </span>
          <input
            type="number"
            inputMode="numeric"
            min={1}
            max={maxEdge}
            value={edge}
            aria-invalid={invalidEdge}
            onChange={(e) => change({ ...settings, edge: e.target.value })}
          />
        </label>
      )}
      {size === "print" && (
        <div className="tz-check">
          <label htmlFor="tz-paper">
            {w("Print size")}
            {paper && (
              <small>
                <bdi dir="ltr">
                  {Math.floor(Math.min(source.width / pw, source.height / ph))} {w("ppi")}
                </bdi>
              </small>
            )}
          </label>
          <select
            id="tz-paper"
            aria-label={w("Print size")}
            value={paper}
            onChange={(e) => change({ ...settings, paper: e.target.value })}
          >
            <option value="">{w("As taken")}</option>
            {["4x6", "5x7", "8x10", "6x9", "8.5x11", "8.5x8.5"].map((p) => {
              const oriented = source.width > source.height ? p.split("x").reverse().join("x") : p;
              return (
                <option key={p} dir="ltr" value={oriented}>
                  {oriented.replace("x", " × ")} {w("inches")}
                </option>
              );
            })}
          </select>
        </div>
      )}
      {size === "clear" ? (
        <div className="tz-check">
          <span>{w("Keeps any existing transparency.")}</span>
          {source.ref.startsWith("library:") && (
            <button
              className="line"
              onClick={() => {
                close();
                nav("/studio/" + source.ref.slice(8) + "?tool=background_removal");
              }}
            >
              {w("Cut out")}
            </button>
          )}
        </div>
      ) : (
        <label className="tz-check">
          {w("Format")}
          <select value={format} onChange={(e) => change({ ...settings, format: e.target.value })}>
            {formats.map((f) => (
              <option key={f} value={f}>
                {f.toUpperCase()}
              </option>
            ))}
          </select>
        </label>
      )}
      {format !== "png" && (
        <label className="tz-check">
          {w("Quality")} {quality}
          <input
            type="range"
            min={1}
            max={100}
            value={quality}
            onChange={(e) => change({ ...settings, quality: +e.target.value })}
          />
        </label>
      )}
    </>
  );
}

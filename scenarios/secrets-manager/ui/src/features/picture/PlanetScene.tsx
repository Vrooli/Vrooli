import { useEffect, useMemo, useState, useRef } from "react";
import type { PictureModel } from "./picture";
import { starDoors } from "./picture";
import { layout, orbits, wilderness } from "./worlds";
import { PlainPicture } from "./PlainPicture";
import { attentionWords } from "../../lib/credentialStatus";

export function PlanetScene({
  closeUp = false,
  focusAgent = "",
  model,
  onOpenPage,
  plain = false,
}: {
  closeUp?: boolean;
  focusAgent?: string;
  model: PictureModel;
  onOpenPage?: (page: string, id?: string) => void;
  plain?: boolean;
}) {
  const slots = useRef(new Map<string, number>());
  const canvas = useRef<HTMLCanvasElement>(null);
  const [failed, setFailed] = useState(false);
  const worlds = useMemo(() => layout(model.planets, slots.current), [model.planets]);
  // Doors on the star carrying an informational status flag. The world names
  // them so the flag is visible even when the plain picture is off screen.
  const attention = starDoors(model).filter((door) => door.attention);
  const still = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  const [focus, setFocus] = useState(focusAgent);
  useEffect(() => setFocus(focusAgent), [focusAgent]);
  useEffect(() => {
    const node = canvas.current;
    if (!node || plain || failed || !window.WebGL2RenderingContext) return;
    let disposed = false,
      release: (() => void) | undefined;
    const fallback = () => setFailed(true);
    node.addEventListener("webglcontextlost", fallback);
    import("./orrery")
      .then(({ renderWorlds }) => {
        if (!disposed) release = renderWorlds(node, model, worlds, closeUp);
      })
      .catch(fallback);
    return () => {
      disposed = true;
      release?.();
      node.removeEventListener("webglcontextlost", fallback);
    };
  }, [model, worlds, plain, failed, closeUp]);
  if (plain || failed || !window.WebGL2RenderingContext)
    return <PlainPicture model={model} onOpenPage={onOpenPage} />;
  const bare = closeUp ? [] : wilderness(worlds).filter((w) => !worlds.some((body) => body.slot === w.slot));
  const sites = [
    ...worlds.map((w) => ({ ...w, key: w.planet.id, title: w.planet.name })),
    ...bare.map((w) => ({
      ...w,
      key: "bare:" + w.slot,
      title:
        ["Polar seas", "Violet rings", "Jade peaks", "Amber rings", "Red dunes", "Ice fields", "Mist peaks"][
          w.slot
        ] ?? "Uninhabited planet",
    })),
    { x: 50, y: 50, key: "star:", title: "Your vault" },
  ];
  const target = sites.find((w) => w.key === focus);
  function inspect(id: string) {
    setFocus(id);
    if (id === "star:") onOpenPage?.("vault");
    else if (worlds.some((w) => w.planet.id === id)) onOpenPage?.("agents", id);
  }
  return (
    <section
      className="cosmos"
      data-testid="planet-scene"
      aria-label="Your picture"
      data-focused={target ? "" : undefined}
      onKeyDown={(e) => {
        if (e.key === "Escape") setFocus("");
      }}
    >
      {target && (
        <button
          type="button"
          className="zoom-out"
          onClick={() => {
            setFocus("");
            if (focusAgent) onOpenPage?.("agents");
          }}
        >
          All planets
        </button>
      )}
      <div
        className={still ? "sky still" : "sky"}
        style={{
          transform: target
            ? `scale(${focus === "star:" ? 1.5 : 3.1}) translate(${50 - target.x}%,${50 - target.y}%)`
            : "scale(1)",
        }}
      >
        <svg viewBox="0 0 100 100" aria-hidden>
          {!closeUp &&
            orbits.map((r) => (
              <circle key={r} cx="50" cy="50" r={r} fill="none" stroke="#ffffff42" strokeWidth=".13" />
            ))}
          {worlds
            .filter((w) => w.planet.asking)
            .map((w) => (
              <line
                key={w.planet.id}
                x1="50"
                y1="50"
                x2={w.x}
                y2={w.y}
                stroke="#ff6949"
                strokeDasharray=".7 1.3"
                strokeWidth=".65"
              />
            ))}
        </svg>
        <canvas ref={canvas} aria-hidden />
        {sites.map((site) => (
          <button
            key={site.key}
            type="button"
            className={"globe-hit" + (site.key === "star:" ? " core-hit" : "")}
            aria-label={"Explore " + site.title}
            style={{ left: site.x + "%", top: site.y + "%" }}
            onClick={() => inspect(site.key)}
          />
        ))}
        <button
          type="button"
          className="sky-label sun"
          style={{
            transform: `translate(-50%,-50%) rotate(calc(-1 * var(--orbit,0rad))) translateY(${closeUp ? -26 : -14}cqi)`,
          }}
          onClick={() => inspect("star:")}
        >
          Only you · {starDoors(model).length}
        </button>
        {model.train.length > 0 && (
          <button
            type="button"
            className="sky-label train"
            style={{
              top: "50%",
              transform: `translate(-50%,-50%) rotate(calc(-1 * var(--orbit,0rad))) translateY(${closeUp ? 30 : 19}cqi)`,
            }}
            onClick={() => inspect("star:")}
          >
            Every agent · {model.train.length}
          </button>
        )}
        {worlds.length === 0 && (
          <p className="sr-only" data-testid="scene-no-planets">
            No agents yet.
          </p>
        )}
        {worlds.map(({ planet: p, x, y, r }) => (
          <button
            type="button"
            key={p.id}
            className={p.asking ? "sky-label waiting" : "sky-label"}
            data-kind={p.kind}
            data-testid={"planet-" + p.id}
            style={{
              left: x + "%",
              top: y + "%",
              transform: `translate(-50%,-50%) rotate(calc(-1 * var(--orbit,0rad))) translate(var(--dx,0px),var(--dy,${r + 4}cqi))`,
            }}
            onClick={() => {
              inspect(p.id);
            }}
          >
            <span className="world-name">{p.name}</span>
            {p.doors.some((d) => d.inside) && <span className="inside">Inside</span>}
            {p.kind !== "planet" && (
              <span data-testid={"planet-kind-" + p.id}>
                {p.kind === "rocket" ? " · Not let in yet" : " · Stopped"}
              </span>
            )}
            {p.asking > 0 && (
              <span className="sr-only" data-testid={"planet-asking-" + p.id}>
                {p.asking} asking
              </span>
            )}
            {p.doors.map((d, i) => (
              <span className="sr-only" key={i} data-testid={"planet-door-" + p.id} data-rings={d.rings}>
                {d.name}
              </span>
            ))}
          </button>
        ))}
        {worlds
          .filter((w) => w.planet.asking)
          .map(({ planet: p, x, y }) => (
            <button
              type="button"
              key={p.id}
              className="sky-label knock"
              style={{
                left: 50 + (x - 50) * 0.84 + "%",
                top: 50 + (y - 50) * 0.56 + (y < 50 ? -3 : 3) + "%",
              }}
              onClick={() => (onOpenPage ? onOpenPage("access") : inspect(p.id))}
            >
              <span className="world-name">{p.name}</span>
              <span className="asks">asks</span>
            </button>
          ))}
      </div>
      <div className="orbit-caption" role="status">
        {target
          ? target.title + (focus.startsWith("bare:") ? " · No agent here yet" : "")
          : "Drag to turn · Tap to explore"}
      </div>
      {attention.length > 0 && (
        <p className="attention-note" data-testid="world-attention">
          {attention.length} project{" "}
          {attention.length === 1 ? "credential" : "credentials"} need attention ·{" "}
          {attention.map((door) => `${door.name} (${attentionWords(door.attention)})`).join(", ")} ·
          shown only, nothing is changed automatically
        </p>
      )}
    </section>
  );
}

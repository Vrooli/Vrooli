import { useEffect, useMemo, useState, useRef } from "react";
import type { PictureModel } from "./picture";
import { layout, orbits } from "./worlds";
import { PlainPicture } from "./PlainPicture";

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
  const worlds = useMemo(
    () => layout(model.planets, slots.current),
    [model.planets],
  );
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
  const target = worlds.find((w) => w.planet.id === focus);
  return (
    <section className="cosmos" data-testid="planet-scene" aria-label="Your picture">
      {target && (
        <button
          type="button"
          className="zoom-out"
          onClick={() => {
            setFocus("");
            onOpenPage?.("agents");
          }}
        >
          All planets
        </button>
      )}
      <div
        className={still ? "sky still" : "sky"}
        style={{
          transform: target ? `translate(${50 - target.x}%,${50 - target.y}%) scale(1.45)` : "scale(1)",
          transformOrigin: target ? `${target.x}% ${target.y}%` : "center",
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
        <button
          type="button"
          className="sky-label sun"
          style={{ top: closeUp ? "24%" : "36%" }}
          onClick={() => onOpenPage?.("vault")}
        >
          Only you · {model.star.doors.length}
        </button>
        {model.train.length > 0 && (
          <button
            type="button"
            className="sky-label train"
            style={{ top: closeUp ? "80%" : "69%" }}
            onClick={() => onOpenPage?.("vault")}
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
            style={{ left: x + "%", top: (p.asking && y < 30 ? y - r - 4 : y + r + 3) + "%" }}
            onClick={() => {
              setFocus(p.id);
              onOpenPage?.("agents", p.id);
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
              onClick={() => onOpenPage?.("access")}
            >
              <span className="world-name">{p.name}</span>
              <span className="asks">asks</span>
            </button>
          ))}
      </div>
    </section>
  );
}

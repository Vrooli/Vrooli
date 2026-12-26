import type { Sky } from "./sky";

// The plain picture of the design's Timeline replay: the sky at that hour. One
// planet per agent that moved, the current agent lit, its ship on the way or at
// the door, and a refusal turning it away. Read-only; the replay's controls do
// the moving.
export function SkyPicture({ sky }: { sky: Sky }) {
  const angle = sky.planets.find((p) => p.active)?.angle ?? 0;
  return (
    <div
      className="sky"
      data-testid="sky"
      data-phase={sky.phase}
      data-refused={sky.refused}
      aria-label="The sky at that hour"
    >
      <div className="sky-ring">
        {sky.planets.map((planet) => (
          <span
            key={planet.id}
            className={planet.active ? "sky-planet active" : "sky-planet"}
            data-testid={`sky-planet-${planet.id}`}
            style={{ transform: `rotate(${planet.angle}rad) translateX(84px)`, borderColor: planet.colour }}
          />
        ))}
      </div>
      <span
        key={sky.actor + sky.place}
        style={{
          transformOrigin: "center",
          transform: `rotate(${angle}rad) translateX(${sky.phase === "fly" ? 0 : sky.refused ? 46 : 74}px)`,
        }}
        className={sky.refused ? "sky-ship turned-away" : "sky-ship"}
        data-testid="sky-ship"
        aria-hidden="true"
      >
        {sky.refused ? "↩" : sky.phase === "fly" ? "➤" : "✧"}
      </span>
      <p className="sky-caption" data-testid="sky-caption">
        <strong>{sky.actor}</strong>{" "}
        {sky.refused ? "turned away from" : sky.phase === "fly" ? "is flying to" : "is at"}{" "}
        <strong>{sky.place}</strong>
        {sky.joined > 1 ? ` · ${sky.joined} visits` : ""}
      </p>
    </div>
  );
}

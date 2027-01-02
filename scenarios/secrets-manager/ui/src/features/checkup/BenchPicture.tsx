import type { Bench } from "./bench";

// The plain picture of the design's Checkup: the workbench, with a door for each
// login that needs attention and the flaw it carries. Read-only; each door is an
// ordinary button that opens the login.
export function BenchPicture({ bench, onOpenItem }: { bench: Bench; onOpenItem?: (id: string) => void }) {
  if (bench.doors.length === 0) return null;
  return (
    <section className="bench" data-testid="bench" aria-label="The workbench">
      <div className="bench-heading">
        <strong>The workbench</strong>
        <span className="muted">
          {bench.toPutRight} door{bench.toPutRight === 1 ? "" : "s"} to put right
        </span>
      </div>
      <ul className="bench-doors">
        {bench.doors.map((door) => (
          <li
            key={door.id}
            className={`bench-door bench-door-${door.flaw}`}
            data-testid={`bench-door-${door.id}`}
          >
            {onOpenItem ? (
              <button type="button" className="button button-quiet" onClick={() => onOpenItem(door.id)}>
                {door.name}
              </button>
            ) : (
              <span>{door.name}</span>
            )}
            <span className="bench-flaw" data-testid={`bench-flaw-${door.id}`}>
              {door.flaw === "breached"
                ? "in a password leak"
                : door.flaw === "shares-a-password"
                  ? "shares a password"
                  : "old password"}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

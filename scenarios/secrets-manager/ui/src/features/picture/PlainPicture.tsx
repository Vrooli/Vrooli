import { filterDoors, type DoorShape, type PictureDoor, type PictureModel } from "./picture";

// The plain picture: "the same facts as cards", for when the 3D scene is off or
// has not loaded. All navigation stays available as ordinary buttons
// elsewhere in the page, so the keyboard and screen readers never need the
// picture.
//
// The design shows the picture beside different pages: Home shows "all planets",
// and Passwords shows "the star" — where "doors that don't match the search fold
// away". `view` chooses which part; `query` folds the star's doors.
function shapeGlyph(shape: DoorShape): string {
  return shape === "wide" ? "▭" : shape === "folded" ? "◤" : shape === "square" ? "▢" : "◠";
}

function Doors({
  doors,
  testid,
  onOpenPage,
}: {
  onOpenPage?: (page: string, id?: string) => void;
  doors: PictureDoor[];
  testid: string;
}) {
  return (
    <ul className="picture-doors">
      {doors.map((door, index) => (
        <li
          key={`${door.name}-${index}`}
          className={`door door-${door.shape}${door.rings ? " door-rings" : ""}`}
          data-testid={testid}
          data-rings={door.rings}
        >
          <span className="door-glyph" aria-hidden="true">
            {door.rings ? "◦" : shapeGlyph(door.shape)}
          </span>
          {door.id && onOpenPage ? (
            <button aria-label={"Open " + door.name} onClick={() => onOpenPage("vault", door.id)}>
              {door.name}
            </button>
          ) : (
            door.name
          )}
          {door.inside && <span className="inside">Inside</span>}
          {door.rings ? " · asks first" : ""}
        </li>
      ))}
    </ul>
  );
}

export function PlainPicture({
  onOpenPage,
  model,
  view = "all",
  query = "",
}: {
  onOpenPage?: (page: string, id?: string) => void;
  model: PictureModel;
  view?: "all" | "planets" | "star";
  query?: string;
}) {
  const starDoors = filterDoors(model.star.doors, query);
  const showStar = view === "all" || view === "star";
  const showPlanets = view === "all" || view === "planets";
  const folded = query.trim() ? ` · ${starDoors.length}/${model.star.doors.length}` : "";

  return (
    <section
      className="plain-picture"
      data-testid="plain-picture"
      data-experience-region="picture"
      data-experience-surface="picture"
      data-experience-state="ready"
      aria-label="Your picture"
    >
      {onOpenPage && (
        <div className="inline-actions">
          <button type="button" onClick={() => onOpenPage("vault")}>
            Passwords · {starDoors.length}
          </button>
          <button type="button" onClick={() => onOpenPage("agents")}>
            Agents · {model.planets.length}
          </button>
          {model.asking.length > 0 && (
            <button type="button" className="alarm" onClick={() => onOpenPage("access")}>
              Answer
            </button>
          )}
        </div>
      )}
      {showStar && (
        <div className="picture-block" data-testid="picture-star">
          <div className="picture-heading">
            <span className="picture-dot star" aria-hidden="true">
              ★
            </span>
            <div>
              <strong>Only you</strong>
              <span className="muted">Your own logins and keys{folded}</span>
            </div>
          </div>
          {starDoors.length === 0 ? (
            <p className="muted" data-testid="star-empty">
              {model.star.doors.length > 0 ? "No door matches the search." : "No logins yet."}
            </p>
          ) : (
            <Doors onOpenPage={onOpenPage} doors={starDoors} testid="star-door" />
          )}
        </div>
      )}

      {showStar && !!model.apps?.length && (
        <section className="picture-block">
          <strong>Apps allowed to receive keys</strong>
          {model.apps.map((app, i) => (
            <p key={i}>
              {app.name} · {app.place}
            </p>
          ))}
        </section>
      )}
      {showStar && model.train.length > 0 && (
        <div className="picture-block" data-testid="picture-train">
          <div className="picture-heading">
            <span className="picture-dot train" aria-hidden="true">
              ◦
            </span>
            <div>
              <strong>Every agent may use</strong>
              <span className="muted">Keys on the train</span>
            </div>
          </div>
          <Doors onOpenPage={onOpenPage} doors={model.train} testid="train-key" />
        </div>
      )}

      {showPlanets && (
        <div className="picture-block" data-testid="picture-planets">
          <div className="picture-heading">
            <span className="picture-dot planet" aria-hidden="true">
              ●
            </span>
            <div>
              <strong>Agents</strong>
              <span className="muted">One planet each</span>
            </div>
          </div>
          {model.planets.length === 0 ? (
            <p className="muted" data-testid="picture-no-planets">
              No agents yet. An agent appears the first time it asks for a login.
            </p>
          ) : (
            <div className="planet-grid">
              {model.planets.map((planet) => (
                <article
                  className={`planet-card planet-${planet.kind}`}
                  data-testid={`planet-${planet.id}`}
                  data-kind={planet.kind}
                  key={planet.id}
                >
                  <header>
                    {onOpenPage ? (
                      <button
                        aria-label={"Open " + planet.name}
                        onClick={() => onOpenPage("agents", planet.id)}
                      >
                        {planet.name}
                      </button>
                    ) : (
                      <strong>{planet.name}</strong>
                    )}
                    {planet.kind === "rocket" && (
                      <span className="status-chip" data-testid={`planet-kind-${planet.id}`}>
                        Not let in yet
                      </span>
                    )}
                    {planet.kind === "stopped" && (
                      <span className="status-chip" data-testid={`planet-kind-${planet.id}`}>
                        Stopped
                      </span>
                    )}
                    {planet.asking > 0 && (
                      <span className="status-chip" data-testid={`planet-asking-${planet.id}`}>
                        {planet.asking} asking
                      </span>
                    )}
                  </header>
                  {!!planet.helpers?.length && <p>Helpers · {planet.helpers.join(", ")}</p>}
                  {Boolean(planet.finishedJobs) && <p>Finished jobs · {planet.finishedJobs}</p>}
                  {planet.where && <span className="muted">{planet.where}</span>}
                  {planet.doors.length === 0 ? (
                    <span className="empty-label">May open nothing yet</span>
                  ) : (
                    <Doors onOpenPage={onOpenPage} doors={planet.doors} testid={`planet-door-${planet.id}`} />
                  )}
                </article>
              ))}
            </div>
          )}
        </div>
      )}

      {showPlanets && model.asking.length > 0 && (
        <ul className="picture-asking">
          {model.asking.map((ask) => (
            <li key={ask.id} data-testid={`picture-asking-${ask.id}`}>
              <strong>{ask.name} is asking</strong> for {ask.places.join(", ") || "something you allow"}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

import { activityText, type Entry } from "./officeState";

export function Diary({
  entries,
  names,
  visit,
}: {
  entries: Entry[];
  names?: ReadonlyMap<string, string>;
  visit?: (app: string, shop: string, profile?: string) => void;
}) {
  const today = new Date();
  const yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  const groups = new Map<string, Entry[]>();
  for (const entry of entries) {
    const date = new Date(entry.at);
    const label =
      date.toDateString() === today.toDateString()
        ? "Today"
        : date.toDateString() === yesterday.toDateString()
          ? "Yesterday"
          : date.toLocaleDateString(undefined, { dateStyle: "long" });
    const items = groups.get(label) ?? [];
    items.push(entry);
    groups.set(label, items);
  }
  return (
    <div className="diary">
      {!entries.length && <p className="mut">Nothing has happened yet.</p>}
      {[...groups].map(([date, items]) => (
        <section key={date}>
          <h2>{date}</h2>
          {items.map((e, i) => {
            const content = (
              <>
                <span>
                  <b>{e.mine ? "You" : e.actor}</b>
                  <small>{activityText(e, names)}</small>
                </span>
                <small>
                  <time dateTime={e.at}>
                    {new Date(e.at).toLocaleTimeString(undefined, {
                      hour: "2-digit",
                      minute: "2-digit",
                      hourCycle: "h23",
                    })}
                  </time>
                </small>
              </>
            );
            const { app, shop } = e;
            return app && shop && names?.has(app) && visit ? (
              <button
                className="arow"
                key={i}
                onClick={() => visit(app, shop, e.profile)}
              >
                {content}
              </button>
            ) : (
              <div key={i} className="arow">
                {content}
              </div>
            );
          })}
        </section>
      ))}
    </div>
  );
}

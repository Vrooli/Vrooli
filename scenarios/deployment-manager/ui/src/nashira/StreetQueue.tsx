import { useState } from "react";
import { Plus, Package, KeyRound } from "lucide-react";
import { appName, matchesApp } from "./appNames";
import { streetStatus, downloadStatus, type Row } from "./storefront";
import type { Shop } from "./shops";
import type { preparationWork } from "./preparation";

interface Props {
  queue: boolean;
  scope: Row[];
  names: ReadonlyMap<string, string>;
  destinations: Shop[];
  papers: ReturnType<typeof preparationWork>["papers"];
  suggestion?: { id: string; name: string };
  openDestination: (id: string, app: string) => void;
  openPaper: (key: string) => void;
  prepare: (app: string) => void;
  showAll: () => void;
  choose: (app: string) => void;
  add: () => void;
}

export function StreetQueue({
  queue,
  scope,
  names,
  destinations,
  papers,
  suggestion,
  openDestination,
  openPaper,
  prepare,
  showAll,
  choose,
  add,
}: Props) {
  const [query, setQuery] = useState("");
  const empty = !scope.length;
  const matches =
    scope.length > 5 ? scope.filter((row) => matchesApp(row, query)) : scope;
  const apps = suggestion
    ? [
        {
          app: suggestion.id,
          name: suggestion.name,
          downloads: "No saved release",
        },
      ]
    : (queue ? matches : scope.slice(0, 3)).map((row) => ({
        app: row.app,
        name: appName(names, row.app),
        downloads: downloadStatus(row),
      }));
  return (
    <>
      {empty && !suggestion && (
        <div className="drow">
          <Package size={23} />
          <div>
            <strong>Add your first app</strong>
            <small>Start with a private setup</small>
          </div>
          <button className="b" onClick={add}>
            <Plus size={18} />
            Add an app
          </button>
        </div>
      )}
      {scope.length > 5 && queue && (
        <label className="find">
          <input
            type="search"
            aria-label="Search apps"
            placeholder="Search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
      )}
      {queue && !matches.length && query && (
        <p role="status">No apps match this search.</p>
      )}
      {apps.map(({ app, name, downloads }) => (
        <div key={app} className="drow">
          <Package size={23} />
          <div>
            <strong>{queue ? name : `Prepare ${name}`}</strong>
            <small>
              {queue
                ? `Downloads · ${downloads}`
                : "Desktop downloads and stores"}
            </small>
          </div>
          <button className="b" onClick={() => prepare(app)}>
            Prepare
          </button>
        </div>
      ))}
      {!queue && scope.length > 3 && (
        <button className="b txt" onClick={showAll}>
          View all {scope.length} apps
        </button>
      )}
      {queue &&
        papers.map(({ part, shops }) => (
          <div className="drow" key={part.office_id}>
            <KeyRound size={23} />
            <div>
              <strong>{Array.from(shops).join(" · ")}</strong>
              <small>{part.what}</small>
            </div>
            <button
              className="b"
              onClick={() =>
                openPaper(part.office_id?.slice("paper:".length) ?? "")
              }
            >
              Set up
            </button>
          </div>
        ))}
      {queue && suggestion && (
        <details>
          <summary>All destinations</summary>
          {destinations.map((shop) => (
            <div className="drow" key={shop.id}>
              <div>
                <strong>{shop.name}</strong>
              </div>
              <button
                className="b"
                onClick={() => openDestination(shop.id, suggestion.id)}
              >
                View
              </button>
            </div>
          ))}
        </details>
      )}
      {queue && !empty && (
        <details>
          <summary>All destinations</summary>
          <div className="tblw">
            <table className="grid" aria-label="App distribution">
              <thead>
                <tr>
                  <th>App</th>
                  {destinations.map((s) => (
                    <th key={s.id}>{s.name}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {matches.map((r) => (
                  <tr key={r.app}>
                    <th scope="row">
                      <button onClick={() => choose(r.app)}>
                        {appName(names, r.app)}
                      </button>
                    </th>
                    {destinations.map((s) => {
                      const entry = r.shops.find((x) => x.id === s.id);
                      const state = streetStatus(entry, r);
                      return (
                        <td key={s.id}>
                          <button
                            className={"dot " + state.tone}
                            onClick={() => openDestination(s.id, r.app)}
                          >
                            {state.label}
                          </button>
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      )}
    </>
  );
}

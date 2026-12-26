import { useState } from "react";
import { ArrowRight, Search } from "lucide-react";
import { appName, appNames, matchesApp } from "./appNames";
import { appIcon } from "./icons";
import { status, type Shop } from "./shops";
import type { Row } from "./storefront";

export function AppPicker({
  rows,
  shop,
  choose,
  add,
}: {
  rows: Row[];
  shop?: Shop;
  choose: (app: string) => void;
  add: () => void;
}) {
  const [query, setQuery] = useState("");
  const names = appNames(rows);
  const matches = rows
    .filter((row) => matchesApp(row, query))
    .map((row) => ({
      row,
      receipt: shop && row.shops.find((s) => s.id === shop.id),
    }));
  // Keep the other destinations accessible even when a shop has no receipt.
  if (shop)
    matches.sort(
      (a, b) =>
        Number(b.receipt?.state === "open") -
        Number(a.receipt?.state === "open"),
    );
  return (
    <section className="pg nar">
      <div className="ph0">
        <h1>Choose an app</h1>
        {shop && <p>{shop.name}</p>}
      </div>
      {rows.length > 5 && (
        <label className="find">
          <Search size={18} aria-hidden />
          <input
            type="search"
            aria-label="Search apps"
            placeholder="Search apps"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
      )}
      <div className="rows">
        {matches.map(({ row, receipt }) => (
          <button
            className="arow"
            key={row.app}
            onClick={() => choose(row.app)}
          >
            <img
              width="32"
              height="32"
              alt=""
              src={appIcon(row.app)}
              onError={(e) => {
                e.currentTarget.hidden = true;
              }}
            />
            <span>
              <b>{appName(names, row.app)}</b>
              {receipt && (
                <small>
                  {status(receipt.state).label}
                  {receipt.version && " · " + receipt.version}
                </small>
              )}
            </span>
            <ArrowRight />
          </button>
        ))}
      </div>
      {!matches.length && query && (
        <p role="status">No apps match this search.</p>
      )}
      <button className="b pri" onClick={add}>
        Add an app
      </button>
    </section>
  );
}

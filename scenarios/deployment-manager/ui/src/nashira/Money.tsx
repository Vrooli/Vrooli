import { appName } from "./appNames";
import { Scope, AppLabel, type Props } from "./BusinessScope";
export { People } from "./People";
import { useState } from "react";
import { useSales, type Sale } from "./sales";
import { PiggyBank } from "lucide-react";
import { CheckoutReport } from "./CheckoutReport";
import "./money.css";

function cash(amount: number, currency: string) {
  const format = new Intl.NumberFormat("en-US", {
    style: "currency",
    currency,
  });
  const digits = format.resolvedOptions().maximumFractionDigits ?? 2;
  return format.format(amount / 10 ** digits);
}
// Use a single basis for the whole selection, including the breakdown.
// A recorded zero fee is different from an absent balance transaction.
function amounts(rows: Sale[]) {
  const gross = rows.reduce((n, s) => n + s.gross, 0);
  const fees = rows.every(
    (s) =>
      s.fees !== undefined &&
      Number.isSafeInteger(s.fees) &&
      s.fees >= 0 &&
      s.fees <= s.gross,
  )
    ? rows.reduce((n, s) => n + (s.fees ?? 0), 0)
    : null;
  const value = (row: Sale) =>
    row.gross - (fees === null ? 0 : (row.fees ?? 0));
  return { gross, fees, value, total: gross - (fees ?? 0) };
}

export function StreetSales({ app, open }: { app: string; open: () => void }) {
  const month = new Date().toISOString().slice(0, 7);
  const query = useSales(month);
  const sales = (query.data?.sales ?? []).filter(
    (row) => row.live && (!app || row.app === app),
  );
  const currency = sales[0]?.currency;
  let label = "View this month’s sales";
  if (query.isError) label = "Sales unavailable · Check Money";
  else if (query.data && !sales.length) label = "No live sales this month";
  else if (currency && sales.every((row) => row.currency === currency)) {
    const { gross, fees, total } = amounts(sales);
    if (Number.isSafeInteger(gross))
      label =
        cash(total, currency) +
        (fees === null ? " gross this month" : " after fees this month");
  }
  return (
    <button className="lnk" onClick={open}>
      {label}
    </button>
  );
}

export function Money({ scope, setScope, names }: Props) {
  const [live, setLive] = useState(true);
  const [month, setMonth] = useState(() =>
    new Date().toISOString().slice(0, 7),
  );
  const [selected, select] = useState("");
  const query = useSales(month);
  const activity = query.data?.activity?.filter(
    (entry) => !scope || entry.app === scope,
  );
  const offers = query.data?.offers?.filter(
    (o) => !scope || o.apps.includes(scope),
  );
  const rows = (query.data?.sales ?? []).filter(
    (s) => s.live === live && (!scope || s.app === scope),
  );
  const currencies = Array.from(new Set(rows.map((s) => s.currency)));
  const currency = currencies.includes(selected)
    ? selected
    : (currencies[0] ?? "usd");
  const sales = rows.filter((s) => s.currency === currency);
  const { gross, fees, total, value } = amounts(sales);
  sales.sort((a, b) => value(b) - value(a));
  const largest = sales[0] ? Math.max(1, value(sales[0])) : 1;
  const sum = (field: "orders" | "matched") =>
    sales.reduce((n, s) => n + s[field], 0);
  return (
    <div className="pg business">
      <div className="row">
        <Scope
          apps={[
            ...(query.data?.sales ?? []).map((s) => s.app),
            ...(query.data?.activity ?? []).map((a) => a.app),
            ...(query.data?.checkouts ?? []).map((c) => c.app),
            ...(query.data?.offers ?? []).flatMap((o) => o.apps),
          ]}
          scope={scope}
          setScope={setScope}
          names={names}
        />
        <input
          type="month"
          aria-label="Sales month in UTC"
          value={month}
          onChange={(e) => setMonth(e.target.value)}
        />
        <div className="chips" role="group" aria-label="Payments">
          <button aria-pressed={live} onClick={() => setLive(true)}>
            Live
          </button>
          <button aria-pressed={!live} onClick={() => setLive(false)}>
            Test
          </button>
        </div>
        {currencies.length > 1 && (
          <select
            value={currency}
            aria-label="Currency"
            onChange={(e) => select(e.target.value)}
          >
            {currencies.map((c) => (
              <option key={c} value={c}>
                {c.toUpperCase()}
              </option>
            ))}
          </select>
        )}
      </div>
      {!month ? (
        <h1>Choose a month</h1>
      ) : query.isError ? (
        <>
          <div className="ph0">
            <h1>Sales unavailable</h1>
            <p role="alert">{query.error.message}</p>
          </div>
          <button className="b" onClick={() => void query.refetch()}>
            Try again
          </button>
        </>
      ) : !query.data ? (
        <p role="status">Checking website payments…</p>
      ) : (
        <>
          {!Number.isSafeInteger(gross) ? (
            <p role="alert">
              Select a single app to check this total. It exceeds the supported
              range.
            </p>
          ) : !sales.length ? (
            <div className="ph0">
              <h1>No {live ? "live" : "test"} sales counted</h1>
              <p>
                Website checkouts with a confirmed payment and a single app
                appear here.
              </p>
            </div>
          ) : (
            <>
              <div className="mh">
                <div>
                  <h1>{cash(total, currency)}</h1>
                  <p>
                    from {sum("orders")} {live ? "live" : "test"} website
                    checkouts{" "}
                    {fees === null
                      ? "before fees and refunds"
                      : "after processing fees, before refunds"}
                  </p>
                  {fees !== null && (
                    <p>
                      {cash(gross, currency)} gross less {cash(fees, currency)}{" "}
                      in processing fees
                    </p>
                  )}
                </div>
                <div className="mside">
                  <b>
                    {sum("matched")} of {sum("orders")}
                  </b>
                  <small>match the website price</small>
                </div>
              </div>
              <div className="two">
                <section>
                  <h2>{scope ? "By shop" : "By app"}</h2>
                  <div className="fun">
                    {sales.map((s) => (
                      <div key={s.app}>
                        <span>
                          {scope ? (
                            "Your website"
                          ) : (
                            <AppLabel names={names} id={s.app} size={28} />
                          )}
                        </span>
                        <b>{cash(value(s), s.currency)}</b>
                        <i>
                          <u
                            style={{
                              width: String((value(s) / largest) * 100) + "%",
                            }}
                          />
                        </i>
                      </div>
                    ))}
                  </div>
                </section>
                <section>
                  <h2>From discovery to payment</h2>
                  <div className="rows">
                    {["Find it", "Get it", "Open it", "Pay"].map((name, i) => (
                      <div className="arow" key={name}>
                        <span>{name}</span>
                        <b>
                          {i === 3
                            ? String(sum("orders")) + " orders"
                            : "Not counted"}
                        </b>
                      </div>
                    ))}
                  </div>
                </section>
              </div>
              <section className="sec">
                <h2>To your bank</h2>
                <p className="mut">
                  {fees === null && "Some processing fees are unknown. "}
                  Renewals, refunds, tax and bank deposits haven’t been
                  reconciled.
                </p>
              </section>
            </>
          )}
          {live &&
            query.data.checkouts
              ?.filter((c) => !scope || c.app === scope)
              .map((c) => (
                <CheckoutReport
                  key={c.app}
                  name={appName(names, c.app)}
                  checkout={c}
                  month={month}
                />
              ))}
          <section className="sec">
            <h2>Website downloads</h2>
            {!activity ? (
              <p className="mut">Couldn’t read download activity.</p>
            ) : !activity.length ? (
              <p className="mut">No downloads recorded this month.</p>
            ) : (
              <>
                <div className="rows">
                  {activity.map((a) => (
                    <div className="arow" key={a.app}>
                      <span>
                        <b>{appName(names, a.app)}</b>
                        <small>{a.updates} update downloads</small>
                      </span>
                      <b>{a.downloads} authorized</b>
                    </div>
                  ))}
                </div>
                <p className="mut">
                  Counts include repeat requests across all payment modes. They
                  cannot tell us how many people installed the app.
                </p>
              </>
            )}
          </section>
          <section className="sec">
            <h2>Current website prices</h2>
            {!offers ? (
              <p className="mut">Couldn’t read the offer catalog.</p>
            ) : offers.length ? (
              <div className="rows">
                {offers.map((o) => (
                  <div
                    key={[o.name, o.interval, ...o.apps].join(":")}
                    className="arow"
                  >
                    <span>
                      <b>{o.name}</b>
                      <small>
                        {o.apps.map((id) => appName(names, id)).join(", ")}
                      </small>
                    </span>
                    <b>
                      {cash(o.amount, o.currency)} / {o.interval}
                    </b>
                  </div>
                ))}
              </div>
            ) : (
              <p className="mut">No offers list this app.</p>
            )}
            <p className="mut">
              Manage prices in the website’s Plans page. Shared offers stay out
              of individual app totals.
            </p>
          </section>
          {query.data.unassigned > 0 && (
            <p className="mut">
              {query.data.unassigned} website payments across both modes had no
              single app. They are excluded.
            </p>
          )}
        </>
      )}
      <div className="note1">
        <PiggyBank />
        <p>
          Not proven with real money. Payments are grouped by the month the
          website recorded them, in UTC.
        </p>
      </div>
    </div>
  );
}

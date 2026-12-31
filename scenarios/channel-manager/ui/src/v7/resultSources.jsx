import React, { useState, useEffect } from "react";
import { B, Field, Sheet, Tabs, Net } from "./shared";
import { ArrowRight, RefreshCw, ShieldCheck } from "lucide-react";
import { request } from "./request";
import { resultReport } from "./resultReport";

// A connected report is a point-in-time comparison. Adding its orders to
// operator entries would double-count the same purchase under different IDs.
export function ResultSources({
  s,
  posts,
  prefs,
  open,
  detail,
  close,
  manual,
}) {
  const [tab, select] = useState("Site analytics");
  const [revision, reload] = useState(0);
  const [report, setReport] = useState(null);
  const [error, fail] = useState("");
  const [filter, search] = useState("");
  const enabled = prefs?.apps?.[tab];
  const site = tab === "Site analytics";
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    request("/results?source=" + (site ? "site" : "offers"))
      .then((data) => {
        if (!active) return;
        if (site && data.campaign !== s.name)
          throw new Error(
            "The saved campaign has changed. Reload the workspace before continuing.",
          );
        setReport(data);
      })
      .catch((e) => {
        if (active) fail(e.message);
      });
    return () => {
      active = false;
    };
  }, [enabled, site, revision, s.name]);
  function refresh() {
    setReport(null);
    fail("");
    reload((x) => x + 1);
  }
  const catalog = report?.offers?.filter((name) =>
    name.toLowerCase().includes(filter.toLowerCase().trim()),
  );
  return (
    <Sheet title="Check sales" close={close}>
      <div className="body">
        <div className="row">
          <Tabs
            items={["Site analytics", "Offer Desk"]}
            v={tab}
            set={(t) => {
              if (t !== tab) {
                refresh();
                select(t);
              }
            }}
          />
          {enabled && (
            <B
              cls="link"
              aria-label="Refresh connected report"
              onClick={refresh}
            >
              <RefreshCw />
            </B>
          )}
        </div>
        {!enabled ? (
          <>
            <h3>
              {site
                ? "Check purchases at the source"
                : "See which offers are active"}
            </h3>
            <p>
              {site
                ? "Compare your saved receipts with tagged visits and paid orders on vrooli.com. Only daily counts come back."
                : "Offer Desk lists active offers. Payment confirmation comes from Site analytics."}
            </p>
            <B
              cls="primary"
              onClick={() => {
                close();
                open("integrate", tab);
              }}
            >
              Connect {tab}
              <ArrowRight />
            </B>
          </>
        ) : error ? (
          <>
            <p role="alert">{error}</p>
            <B cls="line" onClick={refresh}>
              Try again
            </B>
          </>
        ) : !report ? (
          <p role="status">Checking {tab}…</p>
        ) : site ? (
          <SiteSales {...{ report, posts, s, manual, detail, close }} />
        ) : (
          <>
            <h3>Active offers</h3>
            <small>
              Catalog availability applies across campaigns. It does not
              establish a purchase.
            </small>
            <Field
              label="Find an offer"
              value={filter}
              onChange={(e) => search(e.target.value)}
            />
            {!catalog.length ? (
              <p>No matching active offers.</p>
            ) : (
              catalog.map((name, i) => (
                <div className="oc-receipt" key={i}>
                  {name}
                </div>
              ))
            )}
          </>
        )}
        <small>Checking a source leaves your saved receipts unchanged.</small>
      </div>
    </Sheet>
  );
}

function SiteSales({ report, posts, s, manual, detail, close }) {
  const [period, setPeriod] = useState("7 days");
  const length = period === "7 days" ? 7 : 3;
  const facts = report.days
    .flatMap((day) => [
      { day: day.day, postId: day.postId, kind: "visit", count: day.visits },
      { day: day.day, postId: day.postId, kind: "order", count: day.orders },
    ])
    .filter((d) => d.count > 0);
  const verified = resultReport(
    { through: report.through, days: facts },
    posts,
    length,
    s.goal,
  );
  const saved = resultReport(manual, posts, length, s.goal);
  const matching = saved.dates[0] === verified.dates[0];
  const label = (n, word) =>
    n.toLocaleString("en-US") + " " + word + (n === 1 ? "" : "s");
  return (
    <>
      <h3>{s.name}</h3>
      <Tabs items={["7 days", "3 days"]} v={period} set={setPeriod} />
      <small>
        {verified.dates[0]} through {verified.dates.at(-1)} ·{" "}
        {report.through.slice(11, 16)} UTC
      </small>
      <section className="oc-site-summary">
        <span className="row">
          <ShieldCheck />
          Signed live payments
        </span>
        <strong>{label(verified.totals[3], "paid order")}</strong>
        <span>{label(verified.totals[1], "tagged visit")}</span>
      </section>
      <small>
        {matching
          ? "Saved separately · " +
            label(saved.totals[3], "order") +
            " and " +
            label(saved.totals[1], "visit") +
            ". Totals may overlap."
          : "Refresh Results to compare the same calendar days."}
      </small>
      {verified.data.length === 0 ? (
        <p>
          No matching activity. Use a new tagged link to vrooli.com. Earlier
          links without a post tag in the medium cannot be matched.
        </p>
      ) : (
        verified.data
          .sort((a, b) => b.n[3] - a.n[3])
          .map(({ p, n }) => (
            <button
              className="row oc-receipt"
              key={p.id}
              onClick={() => {
                close();
                detail(p);
              }}
            >
              <Net p={s.accounts[p.a].p} />
              <span className="grow">
                <b>{p.name}</b>
                <small>
                  {label(n[1], "visit")} · {label(n[3], "paid order")}
                </small>
              </span>
              <ArrowRight />
            </button>
          ))
      )}
      <details>
        <summary>How the site confirms an order</summary>
        <p>
          Landing Page Business Suite matches a human visit to checkout by
          session, visitor, post, channel, campaign and landing path. It counts
          one paid checkout after processing a signed live Stripe payment. Tests
          and conflicting evidence are excluded. Returns and renewals are
          outside this report.
        </p>
      </details>
    </>
  );
}

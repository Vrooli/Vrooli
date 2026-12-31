import { useState } from "react";
import { B, Net, Tabs, Thumb, fmt, post, dayAt, sky, Sheet } from "./shared";
import {
  ChevronDown,
  ChevronRight,
  ArrowRight,
  Eye,
  MousePointerClick,
  Layers,
  ShoppingBag,
  Link2,
  ArrowUpRight,
  Clock3,
} from "lucide-react";
import { resultReport, resultValue } from "./resultReport";
import { LaunchTrend } from "./launchTrend";
import { ResultStart } from "./resultStart";

export function Dashboard({
  s,
  posts,
  accounts,
  open,
  detail,
  edit,
  visit,
  get,
  acc,
  showProfile,
  report,
  actions,
  initialMetric = 1,
}) {
  const [period, P] = useState("7 days"),
    [metric, M] = useState(initialMetric),
    [sort, O] = useState(initialMetric),
    [evidence, inspect] = useState(null);
  const [rates, setRates] = useState(false),
    [expanded, expand] = useState(null),
    [reverse, setReverse] = useState(false),
    [total, setTotal] = useState(false);
  const seven = period === "7 days",
    fmtN = (v) => v.toLocaleString("en-US");
  const {
    dates,
    names,
    daily: series,
    totals,
    data,
    lead,
    leadMetric,
    receipts,
  } = resultReport(report, posts, seven ? 7 : 3, s.goal);
  const label = (d) => fmt(d, { month: "short", day: "numeric" });
  const through =
    label(dates[0]) +
    " – " +
    label(dates.at(-1)) +
    " · " +
    report.through.slice(11, 16) +
    " UTC";
  const toolbar = (
    <div className="toolbar">
      <Tabs items={["7 days", "3 days"]} v={period} set={P} />
      <span className="muted">{through}</span>
      {actions}
    </div>
  );
  const tracked = new Set(data.map((r) => r.p.id));
  const outside = posts.filter(
    (p) => p.st === "Published" && !tracked.has(p.id),
  );
  const checks = (s.checks || []).filter((c) =>
    posts.some((p) => p.id === c.id),
  );
  const observedIDs = new Set([
    ...outside.map((p) => p.id),
    ...checks.map((c) => c.id),
  ]);
  const observations = posts.filter((p) => observedIDs.has(p.id));
  const notes = observations.length > 0 && (
    <section className="oc-notes">
      <h2>Other observations</h2>
      <small>
        Public counts and manual readings stay separate from tracked results.
        These are the latest records across all dates.
      </small>
      <div className="paper">
        {[...new Set(observations.map((p) => p.a))].map((i) => {
          const channel = accounts[i],
            group = observations.filter((p) => p.a === i);
          const recorded = checks.filter((c) => get(c.id).a === i);
          return (
            <details key={i} open={recorded.length > 0}>
              <summary className="row">
                <Net p={channel.p} />
                <div className="grow">
                  <b>{channel.p}</b>
                  <small>
                    {group.length} {group.length === 1 ? "post" : "posts"} ·{" "}
                    {channel.h}
                  </small>
                </div>
                <ChevronDown />
              </summary>
              {group.map((p) => {
                const obs = recorded.filter((c) => c.id === p.id);
                return (
                  <button
                    key={p.id}
                    className="postrow"
                    onClick={() => detail(p)}
                  >
                    <Thumb {...p} />
                    <div className="grow">
                      <b>{p.name}</b>
                      <small>
                        {fmt(p.d)} ·{" "}
                        {p.external
                          ? "Imported post"
                          : tracked.has(p.id)
                            ? "Tracked post"
                            : "No attributed results"}
                      </small>
                      {p.likes != null && (
                        <small>
                          {p.likes} likes · {p.comments || 0} comments
                        </small>
                      )}
                      {obs.map((c, j) => (
                        <small key={j}>
                          {c.key} · {fmtN(c.value)} · {c.ref}
                        </small>
                      ))}
                    </div>
                    <ChevronRight />
                  </button>
                );
              })}
              <B cls="link" onClick={() => showProfile(i)}>
                View {channel.p} profile <ArrowRight />
              </B>
            </details>
          );
        })}
      </div>
    </section>
  );

  if (!data.length)
    return (
      <ResultStart
        {...{ s, accounts, posts, open, detail, edit, visit, toolbar, notes }}
        hasPublished={outside.length > 0}
      />
    );
  const daily = series[metric],
    values = total
      ? daily.map((_, i) => daily.slice(0, i + 1).reduce((a, b) => a + b, 0))
      : daily;
  const score = (n, i) => resultValue(n, i, rates) ?? -1;
  const display = (n, i) =>
    !rates || !i
      ? fmtN(n[i])
      : score(n, i) < 0
        ? "—"
        : score(n, i).toFixed(1) + "%";
  const sorted = [...data].sort((a, b) =>
    score(a.n, sort) < 0
      ? Number(score(b.n, sort) >= 0)
      : score(b.n, sort) < 0
        ? -1
        : (score(b.n, sort) - score(a.n, sort)) * (reverse ? -1 : 1),
  );
  const maxScore = data.reduce((max, d) => Math.max(max, score(d.n, sort)), 1);
  const labels = rates
    ? [
        "Views",
        "Visit rate",
        names[2] === "Sign-ups" ? "Sign-up rate" : "Use rate",
        "Order rate",
      ]
    : names;
  const icons = [Eye, MousePointerClick, Layers, ShoppingBag];
  const sources = [
    "Platform views",
    "Tagged visits",
    names[2] + " with a source",
    "Orders with a source",
  ];
  const facts = [
    "New views in each reporting interval. Repeat views count.",
    "Each visit needs a matching campaign, platform, destination and post tag.",
    names[2] + " require a recorded visit and a distinct completion receipt.",
    "A payment confirmation must reference a recorded visit. An order can follow a visit from an earlier period.",
  ];
  function follow(p) {
    let day = 1;
    while (
      posts.some(
        (q) =>
          q.a === p.a &&
          q.d === dayAt(day) &&
          ["Scheduled", "Published", "Uncertain"].includes(q.st),
      )
    )
      day++;
    edit({
      ...post(
        Date.now(),
        ("Follow-up · " + p.name).slice(0, 80),
        p.a,
        day,
        "11:00",
        "Draft",
        4,
        p.copy,
        p.link || s.url,
      ),
      source:
        "Results · " + p.name + " · " + period + " ending " + dates.at(-1),
    });
  }
  function draft(p, label) {
    return s.broken ? (
      <B cls="line" onClick={() => open("change")}>
        <Link2 />
        Check campaign link
      </B>
    ) : (
      <B cls="line" onClick={() => follow(p)}>
        {label}
        <ArrowRight />
      </B>
    );
  }
  function choose(i) {
    M(i);
    O(i);
    setReverse(false);
  }
  function diagnostic({ p, n }) {
    const name = n[1] ? "Test a new opening" : "Check the destination";
    const hypothesis = n[1]
      ? "Keep the destination fixed and compare visits per view after seven days."
      : "Verify the campaign tags on the live post before you try another version.";
    return (
      <div className="oc-diagnosis" id={"oc-diagnosis-" + p.id}>
        <div>
          <h3>{name}</h3>
          <p>
            {fmtN(n[1])} tagged visits and {fmtN(n[0])} recorded views.{" "}
            {hypothesis}
          </p>
        </div>
        <div className="row">
          <B cls="link" onClick={() => showProfile(p.a)}>
            <Net p={acc(p).p} />
            View profile
          </B>
          <B cls="link" onClick={() => detail(p)}>
            View post
            <ArrowUpRight />
          </B>
          {draft(p, "Draft variation")}
        </div>
      </div>
    );
  }
  return (
    <div className="oc">
      {toolbar}
      {evidence !== null && (
        <Sheet title="How we count" close={() => inspect(null)}>
          <div className="body">
            <h2>
              {names[evidence]} · {period}
            </h2>
            <p>{facts[evidence]}</p>
            <p>
              Receipt IDs come from the reporting source. Channel Manager checks
              attribution and rejects duplicates. Choose Check sales to compare
              signed payment totals.
            </p>
            <h3>Latest receipt by post and day</h3>
            {!totals[evidence] && (
              <small>No matching receipts in this period.</small>
            )}
            {receipts
              .filter((r) => r.metric === evidence)
              .map((r) => (
                <div className="oc-receipt" key={r.latestRef}>
                  <b>
                    {r.p.name} · {fmtN(r.count)}
                  </b>
                  <small>
                    {r.day} UTC · {r.latestRef}
                    {r.visit ? " · Visit " + r.visit : ""}
                  </small>
                </div>
              ))}
          </div>
        </Sheet>
      )}
      <div className="oc-board">
        <section className="paper oc-graph" aria-label="Campaign trend">
          <div className="oc-measures">
            {names.map((label, i) => {
              const Icon = icons[i];
              return (
                <button
                  key={label}
                  aria-pressed={i === metric}
                  onClick={() => choose(i)}
                  aria-label={label + " " + fmtN(totals[i])}
                >
                  <span>
                    <Icon />
                    {label}
                  </span>
                  <strong>{fmtN(totals[i])}</strong>
                </button>
              );
            })}
          </div>
          <LaunchTrend
            key={period + metric + total}
            {...{ values, total, dates }}
            label={names[metric]}
          />
          <div className="oc-foot row">
            <B cls="link" onClick={() => inspect(metric)}>
              {sources[metric]}
              <ChevronRight />
            </B>
            <button
              role="switch"
              aria-checked={total}
              onClick={() => setTotal(!total)}
            >
              <i />
              Cumulative
            </button>
          </div>
        </section>
        <section className="oc-lead" style={{ "--oc-art": "url(" + sky + ")" }}>
          <div className="oc-sky">
            <div className="cap">
              {names[leadMetric]} via {acc(lead.p).p}
            </div>
            <strong>
              {fmtN(lead.n[leadMetric])} <span>of</span>{" "}
              {fmtN(totals[leadMetric])}
            </strong>
          </div>
          <div className="oc-story">
            <button onClick={() => detail(lead.p)}>
              <Net p={acc(lead.p).p} />
              {lead.p.name}
              <ArrowUpRight />
            </button>
            <p>
              {leadMetric === 0
                ? "Views are the only signal so far. Check whether your site records visits from the tagged link."
                : "This post accounted for " +
                  ((100 * lead.n[leadMetric]) / totals[leadMetric]).toFixed(0) +
                  "% of recorded " +
                  names[leadMetric].toLowerCase() +
                  ". Try a different opening with the same destination."}
            </p>
            {draft(lead.p, "Draft a follow-up")}
          </div>
        </section>
      </div>
      <section>
        <div className="oc-posthead">
          <h2>Results by post</h2>
          <Tabs
            items={["Totals", "Rates"]}
            v={rates ? "Rates" : "Totals"}
            set={(v) => setRates(v === "Rates")}
          />
          <B cls="link" onClick={() => inspect(3)}>
            Attribution
            <ChevronRight />
          </B>
        </div>
        {rates && (
          <p className="oc-rates">
            Visits per view, then {names[2].toLowerCase()} and orders per visit.
            A dash means the denominator is zero. These ratios compare activity
            in the period. Individual paths can differ.
          </p>
        )}
        <div className="paper oc-table">
          <div className="oc-cols oc-titles">
            <span>Post</span>
            {labels.map((label, i) => (
              <button
                key={label}
                aria-pressed={sort === i}
                onClick={() => {
                  setReverse(sort === i && !reverse);
                  O(i);
                }}
              >
                {label}
                {sort === i && <span>{reverse ? "↑" : "↓"}</span>}
              </button>
            ))}
          </div>
          {sorted.map(({ p, n }) => (
            <div className="oc-record" key={p.id}>
              <button
                className="oc-cols oc-entry"
                aria-expanded={expanded === p.id}
                aria-controls={
                  expanded === p.id ? "oc-diagnosis-" + p.id : undefined
                }
                onClick={() => expand(expanded === p.id ? null : p.id)}
              >
                <div className="row">
                  <Thumb {...p} />
                  <div className="grow">
                    <b>{p.name}</b>
                    <small>
                      <Net p={acc(p).p} />
                      {acc(p).p} ·{" "}
                      {fmt(p.d, { month: "short", day: "numeric" })}
                    </small>
                  </div>
                  <ChevronDown />
                </div>
                {n.map((v, i) => (
                  <span
                    className={sort === i ? "oc-ranked" : ""}
                    key={i}
                    aria-label={labels[i] + " " + display(n, i)}
                  >
                    {display(n, i)}
                    {sort === i && score(n, i) >= 0 && (
                      <i
                        style={{
                          "--bar": (100 * score(n, i)) / maxScore + "%",
                        }}
                      />
                    )}
                  </span>
                ))}
                <ChevronDown />
              </button>
              {expanded === p.id && diagnostic({ p, n })}
            </div>
          ))}
        </div>
        <div className="oc-meta">
          <Clock3 />
          {through} · Recorded events only. Zero means no matching evidence.
        </div>
      </section>
      {notes}
    </div>
  );
}

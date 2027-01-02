import {
  B,
  Plus,
  Net,
  fmt,
  date,
  Pause,
  Thumb,
  time,
  Blank,
  dayAt,
  ChevronRight,
  Tabs,
  Play,
  Hint,
  ChevronLeft,
} from "./shared";
import { useState } from "react";
import { request } from "./request";

// Show the owner exactly which saved workspace version will be shared.
function PlannerSync() {
  const [preview, setPreview] = useState(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  async function run(apply) {
    setBusy(true);
    setNotice("");
    try {
      const data = await request(
        "/workspace/planner",
        apply
          ? {
              method: "POST",
              headers: { "If-Match": '"' + preview.revision + '"' },
            }
          : {},
      );
      if (apply) {
        setPreview(null);
        setNotice(
          data.matched +
            " of " +
            data.upcoming +
            " matched the requested time. " +
            data.removed +
            " removed. Check remaining requests in Personal Planner.",
        );
      } else setPreview(data);
    } catch (err) {
      setPreview(null);
      setNotice(err.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div>
      {preview ? (
        <Hint>
          Share {preview.upcoming} upcoming reminders across all campaigns,
          including titles and times. Use the same time zone ({preview.zone}) in
          Personal Planner. This removes outdated reminders and reserves no work
          time. Sync again after schedule changes.
          <div className="actions">
            <B cls="line" disabled={busy} onClick={() => run(true)}>
              Sync reminders
            </B>
            <B cls="link" disabled={busy} onClick={() => setPreview(null)}>
              Keep private
            </B>
          </div>
        </Hint>
      ) : (
        <B cls="link" disabled={busy} onClick={() => run(false)}>
          Preview in Personal Planner
        </B>
      )}
      {notice && <small role="status">{notice}</small>}
    </div>
  );
}

export function Planner({
  detail,
  acc,
  prefs,
  s,
  posts,
  filter,
  acct,
  bydate,
  week,
  layout,
  L,
  F,
  A,
  accounts,
  patch,
  flash,
  W,
  edit,
}) {
  function postRow(p) {
    return (
      <button className="postrow" key={p.id} onClick={() => detail(p)}>
        <Thumb {...p} />
        <div className="grow">
          <b>{p.name}</b>
          <small className="row">
            <Net p={acc(p).p} />
            {acc(p).h} · {p.t ? time(p.t) + " " + prefs.zone : "Time unknown"}
          </small>
        </div>
        <span className={"status " + p.st}>
          {(s.paused || acc(p).mode !== "Ready") && p.st === "Scheduled"
            ? "Paused"
            : p.st}
        </span>
        <ChevronRight />
      </button>
    );
  }
  function planner() {
    let list = posts
      .filter(
        (p) =>
          (filter === "All" ||
            (filter === "Planned"
              ? ["Scheduled", "Review", "Held"].includes(p.st)
              : p.st === filter)) &&
          (acct === "All accounts" || String(p.a) === acct),
      )
      .sort(bydate);
    let days = Array.from({ length: 7 }, (_, i) => dayAt(i - 3 + week * 7));
    return (
      <>
        <div className="toolbar">
          <Tabs items={["Agenda", "Week"]} v={layout} set={L} />
          <select
            aria-label="Post status"
            value={filter}
            onChange={(e) => F(e.target.value)}
          >
            {[
              "All",
              "Planned",
              "Draft",
              "Review",
              "Published",
              "Uncertain",
              "Canceled",
              "Held",
            ].map((f) => (
              <option key={f} value={f}>
                {f === "All" ? "All posts" : f}
              </option>
            ))}
          </select>
          <select
            aria-label="Account"
            value={acct}
            onChange={(e) => A(e.target.value)}
          >
            <option>All accounts</option>
            {accounts.map((a, i) => (
              <option key={i} value={i}>
                {a.p} · {a.h}
              </option>
            ))}
          </select>
          <B
            cls="line end"
            onClick={() => {
              patch(
                { paused: !s.paused },
                s.paused ? "Schedule resumed" : "Schedule paused",
              );
              flash(
                s.paused
                  ? "Account limits still apply"
                  : "All upcoming handoffs paused",
              );
            }}
          >
            {s.paused ? <Play /> : <Pause />}
            {s.paused ? "Resume" : "Pause"} schedule
          </B>
        </div>
        <PlannerSync />
        {s.paused && (
          <Hint warn>
            All handoffs paused. You can still edit and review drafts.
          </Hint>
        )}
        {layout === "Week" && (
          <div className="toolbar">
            <B cls="line" onClick={() => W(0)}>
              Today
            </B>
            <B aria-label="Previous week" onClick={() => W(week - 1)}>
              <ChevronLeft />
            </B>
            <b>
              {fmt(days[0], { month: "short", day: "numeric" })} –{" "}
              {fmt(days[6], { month: "short", day: "numeric" })} · {prefs.zone}
            </b>
            <B aria-label="Next week" onClick={() => W(week + 1)}>
              <ChevronRight />
            </B>
          </div>
        )}
        <div className={layout === "Week" ? "calendar" : ""}>
          {(layout === "Week"
            ? days
            : [...new Set(list.map((p) => p.d))].sort(
                (a, b) =>
                  (a < date) - (b < date) ||
                  (a < date ? b.localeCompare(a) : a.localeCompare(b)),
              )
          ).map((d) => (
            <section key={d}>
              <div className="heading">
                <b className={date === d ? "blue" : ""}>
                  {d === date ? "Today" : fmt(d)}
                </b>
                {d >= date && (
                  <B
                    aria-label={"New post on " + d}
                    onClick={() => edit(null, d)}
                  >
                    <Plus />
                  </B>
                )}
              </div>
              <div className="paper">
                {list.filter((p) => p.d === d).map(postRow)}
              </div>
            </section>
          ))}
        </div>
        {!list.length && (
          <Blank>
            No matching posts
            <B
              cls="link"
              onClick={() => {
                F("All");
                A("All accounts");
              }}
            >
              Clear filters
            </B>
          </Blank>
        )}
      </>
    );
  }

  return planner();
}

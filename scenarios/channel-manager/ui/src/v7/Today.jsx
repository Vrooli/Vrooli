import React from "react";
import {
  B,
  Net,
  Sparkles,
  fmt,
  date,
  Search,
  ArrowRight,
  Reply,
  Pause,
  ClipboardCheck,
  Thumb,
  time,
  TriangleAlert,
  Blank,
  dayAt,
  ChevronRight,
} from "./shared";
import { FirstDay } from "./setup";
import { HeroTotals } from "./outcomes";
import { ageOf } from "./inbox";
import { Face } from "./ConversationFace";
export function Today({
  s,
  posts,
  visit,
  prefs,
  acc,
  get,
  reply,
  detail,
  edit,
  open,
  showProfile,
  tasks,
  unread,
  pend,
  next,
  logs,
}) {
  function hero() {
    return <HeroTotals {...{ s, posts, visit, prefs }} />;
  }
  function taskCard(m) {
    return (
      <article className="task">
        <Face {...{ m, acc, get }} />
        <div className="grow">
          <div className="row">
            <strong>{m.n}</strong>
            <small>{ageOf(m)}</small>
          </div>
          <small>On “{get(m.from).name}”</small>
          <p>{m.q}</p>
          <B cls="primary" onClick={() => reply(m)}>
            <Reply />
            Reply
          </B>{" "}
          <B cls="subtle" onClick={() => detail(get(m.from))}>
            View post
          </B>
        </div>
      </article>
    );
  }
  function review(p) {
    let u = p.st === "Uncertain",
      h = p.st === "Held";
    return (
      <article className="task" key={p.id}>
        <div className={"tile " + (u || h ? "hot" : "")}>
          {u ? <Search /> : h ? <Pause /> : <ClipboardCheck />}
        </div>
        <div className="grow">
          <strong>
            {u
              ? "Did this post go live?"
              : h
                ? "The destination changed"
                : "Ready for review"}
          </strong>
          <div className="row prev">
            <Thumb {...p} />
            <div>
              <b>{p.name}</b>
              <small className="row">
                <Net p={acc(p).p} />
                {acc(p).p} · {p.d === date ? "Today" : fmt(p.d)} at {time(p.t)}
              </small>
            </div>
          </div>
          {u && <p>Connection lost. Check before posting again.</p>}
          <B cls="line" onClick={() => detail(p)}>
            {u ? "Check post" : h ? "Review change" : "Review post"}
            <ArrowRight />
          </B>
        </div>
      </article>
    );
  }
  function agenda(p) {
    return (
      <button key={p.id} className="up" onClick={() => detail(p)}>
        <div className="grow">
          <small className="row">
            <Net p={acc(p).p} />
            {acc(p).mode !== "Ready" ? "Paused" : time(p.t)} · {acc(p).p}
          </small>
          <b>{p.name}</b>
        </div>
        <Thumb {...p} />
      </button>
    );
  }
  function today() {
    if (
      s.custom &&
      (!s.posts.length ||
        (s.accounts[0]?.mode === "Setup" &&
          !s.accounts.some((a) => a.mode === "Ready")))
    )
      return <FirstDay {...{ s, edit, open, showProfile, detail }} />;
    return (
      <>
        {hero()}
        {s.broken && (
          <B cls="alert" onClick={() => open("change")}>
            <TriangleAlert />
            Link flagged · Review affected posts
            <ArrowRight />
          </B>
        )}
        <div className="split">
          <section>
            <div className="heading">
              <h2>Needs you</h2>
              <span className="count">{tasks}</span>
            </div>
            <div className="paper">
              {!!unread.length && taskCard(unread[0])}
              {pend.map(review)}
              {!tasks && (
                <Blank>
                  You’re caught up.{" "}
                  <B cls="link" onClick={() => edit()}>
                    Plan a post <ArrowRight />
                  </B>
                </Blank>
              )}
            </div>
          </section>
          <section>
            <div className="heading">
              <h2>Up next</h2>
              <B cls="link" onClick={() => visit("Planner")}>
                Planner <ArrowRight />
              </B>
            </div>
            <div className="paper plan">
              {[...new Set(next.slice(0, 4).map((p) => p.d))].map((d) => (
                <React.Fragment key={d}>
                  <div className="cap">
                    {d === date
                      ? "Today"
                      : d === dayAt(1)
                        ? "Tomorrow"
                        : fmt(d)}{" "}
                    · {s.paused ? "Paused" : prefs.zone}
                  </div>
                  {next
                    .slice(0, 4)
                    .filter((p) => p.d === d)
                    .map(agenda)}
                </React.Fragment>
              ))}
              {!next.length && (
                <Blank>
                  No posts scheduled
                  <B cls="link" onClick={() => edit()}>
                    Create a post
                  </B>
                </Blank>
              )}
            </div>
            {logs.length > 0 && (
              <button className="report" onClick={() => visit("Activity")}>
                <Sparkles />
                <div className="grow">
                  <strong>{logs[0][0]}</strong>
                  <small>{logs[0][1]}</small>
                </div>
                <ChevronRight />
              </button>
            )}
          </section>
        </div>
      </>
    );
  }

  return today();
}

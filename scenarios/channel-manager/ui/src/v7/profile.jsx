import { useState, useCallback } from "react";
import {
  ArrowRight,
  CalendarClock,
  ChevronRight,
  Clapperboard,
  Clock3,
  Eye,
  Globe2,
  Grid3x3,
  Import,
  MessageCircle,
  PenLine,
  Plus,
  Search,
  Settings2,
  ShieldCheck,
} from "lucide-react";
import { B, Hint, Net, Thumb, fmt, sky, time } from "./shared";
import { Logo, ProfilePost, profileIdentity, sortNew } from "./profilePosts";
export { isPermalink, receiptKey } from "./links";
export { PublicView, BringIn } from "./publishedPosts";
export { Movie, PostMedia } from "./profilePosts";

export function Accounts({ s, open, showProfile }) {
  return (
    <>
      <div className="heading">
        <h2>Your profiles</h2>
        <B cls="line" onClick={() => open("add")}>
          <Plus />
          Add account
        </B>
      </div>
      <div className="accList">
        {s.accounts
          .map((a, i) => [a, i])
          .sort(([a], [b]) => (b.p === "Instagram") - (a.p === "Instagram"))
          .map(([a, i]) => {
            let list = s.posts
              .filter((p) => p.a === i && p.st !== "Canceled")
              .sort(sortNew);
            return (
              <button
                key={i}
                className="accRow paper"
                onClick={() => showProfile(i)}
              >
                <Net p={a.p} />
                <div className="grow">
                  <strong>{a.p}</strong>
                  <small>{a.label || a.h}</small>
                </div>
                <div className="accStrip">
                  {list.slice(0, 3).map((p) => (
                    <Thumb key={p.id} {...p} />
                  ))}
                </div>
                <div className="accStatus">
                  <b>
                    <span
                      className={"dot " + (a.mode === "Ready" ? "" : "amber")}
                    />
                    {a.mode}
                  </b>
                  <small>
                    {list.filter((p) => p.st === "Scheduled").length} scheduled
                  </small>
                </div>
                <ChevronRight />
              </button>
            );
          })}
      </div>
      <B cls="link" onClick={() => open("access")}>
        <ShieldCheck />
        Review agent access <ArrowRight />
      </B>
    </>
  );
}

export function Profile({ s, idx, open, detail, edit, reply }) {
  const focusSearch = useCallback((node) => node?.focus(), []);
  const a = s.accounts[idx];
  const { net, ig, yt, li, site, person } = profileIdentity(a);
  let posts = s.posts
      .filter((p) => p.a === idx && p.st !== "Canceled")
      .sort(sortNew),
    live = posts.filter((p) => p.st === "Published"),
    planned = posts.filter((p) => p.st === "Scheduled").reverse(),
    others = posts.filter((p) => !["Published", "Scheduled"].includes(p.st)),
    paused = a.mode !== "Ready" || s.paused;
  let [selection, view] = useState("Preview"),
    [tab, setTab] = useState("All"),
    [until, limit] = useState(null),
    [find, search] = useState(""),
    [showFind, display] = useState(false);
  const scope =
    selection === "Pending" && !others.length ? "Preview" : selection;
  let end = planned.find((p) => p.id === until),
    future =
      scope === "Preview" && !paused
        ? planned.filter((p) => !end || sortNew(p, end) >= 0)
        : [],
    list = (
      scope === "Pending"
        ? others
        : scope === "Imported"
          ? live.filter((p) => p.external)
          : [...future].reverse().concat(live)
    ).filter(
      (p) =>
        (tab === "All" || p.format === "Reel" || p.art === 2) &&
        (p.name + " " + p.copy).toLowerCase().includes(find.toLowerCase()),
    );
  let latest = (next) => {
    limit(null);
    view(next);
    setTab("All");
    search("");
    display(false);
  };
  let goTo = (p) => {
    latest("Preview");
    limit(p.id);
    document
      .getElementById("focus" + idx)
      ?.scrollIntoView?.({ block: "nearest" });
  };
  let talks = s.msgs.filter(
    (m) => !m.done && posts.find((p) => p.id === m.from),
  );
  return (
    <div
      className={
        "profileHome " +
        (ig
          ? "gram"
          : yt
            ? "tube"
            : li
              ? "linkedin"
              : site
                ? "journal"
                : "stream")
      }
    >
      {a.mode === "Setup" && (
        <div className="setupNudge">
          <div className="grow">
            <b>Choose your {net} account</b>
            <small>Drafts are private until setup and approval.</small>
          </div>
          <B cls="primary" onClick={() => open("account", idx)}>
            Set up
          </B>
        </div>
      )}
      <div className="profileColumns">
        <section className="social">
          {!ig && (
            <div
              className="coverPhoto"
              style={{ backgroundImage: "url(" + sky + ")" }}
            />
          )}
          <div className="bio">
            <Logo ig={ig} who={person} />
            <div className="bioHead">
              <h2>{ig ? a.h.replace(/^@/, "") : person}</h2>
              <B
                aria-label="Account settings"
                onClick={() => open("account", idx)}
              >
                <Settings2 />
              </B>
            </div>
            <div className="socialStats">
              <div>
                <b>{live.length}</b>{" "}
                {site ? "articles" : yt ? "videos" : "posts"}
              </div>
              <div>
                <b>{planned.length}</b> scheduled
              </div>
              <div>
                <b>{live.filter((p) => p.external).length}</b> imported
              </div>
            </div>
            <div className="bioCopy">
              {ig && <b>{person}</b>}
              {!ig && a.h !== person && <small>{a.h}</small>}
            </div>
            <div className="bioActions">
              <B cls="line" onClick={() => open("public", idx)}>
                <Eye />
                Public view
              </B>
              <B
                cls="line"
                disabled={a.mode !== "Ready"}
                onClick={() => open("import", idx)}
              >
                <Import />
                Add published post
              </B>
            </div>
          </div>
          <div className="scopeBar" id={"focus" + idx}>
            <div className="scopeButtons">
              {[
                "Preview",
                "Live only",
                "Imported",
                ...(others.length ? ["Pending"] : []),
              ].map((n, i) => (
                <B key={n} aria-pressed={scope === n} onClick={() => latest(n)}>
                  {i === 0 ? (
                    <Grid3x3 />
                  ) : i === 1 ? (
                    <Globe2 />
                  ) : i === 2 ? (
                    <Import />
                  ) : (
                    <PenLine />
                  )}
                  {n}
                  {n === "Pending" ? " · " + others.length : ""}
                </B>
              ))}
            </div>
            {ig && (
              <B
                cls={"reels " + (tab === "Reels" ? "blue" : "")}
                aria-label="Reels only"
                title="Reels only"
                aria-pressed={tab === "Reels"}
                onClick={() => setTab(tab === "All" ? "Reels" : "All")}
              >
                <Clapperboard />
              </B>
            )}
            <B
              aria-label="Search posts"
              onClick={() => {
                display(!showFind);
                search("");
              }}
            >
              <Search />
            </B>
          </div>
          {showFind && (
            <input
              aria-label="Find posts"
              className="findPost"
              ref={focusSearch}
              value={find}
              onChange={(e) => search(e.target.value)}
              placeholder="Search titles and captions"
            />
          )}
          {planned.length > 0 && scope === "Live only" && (
            <div className="livePlan">
              <span>
                <Clock3 />
                {planned.length} scheduled
              </span>
              <B cls="link" onClick={() => latest("Preview")}>
                Include in preview <ArrowRight />
              </B>
            </div>
          )}
          {scope === "Preview" && planned.length > 0 && (
            <div className="horizon">
              <Clock3 />
              <span>
                {paused
                  ? "Planned posts hidden while paused"
                  : end
                    ? "Through " + fmt(end.d) + " · " + time(end.t)
                    : future.length +
                      " scheduled · " +
                      live.length +
                      " published"}
              </span>
              {!end && !paused && planned.length > 1 && (
                <B cls="link nextHorizon" onClick={() => goTo(planned[0])}>
                  After next <ArrowRight />
                </B>
              )}
              {end && (
                <B cls="link" onClick={() => latest("Preview")}>
                  Show all
                </B>
              )}
            </div>
          )}
          <div className="gallery" key={scope + (end?.id || "") + tab}>
            {list.map((p) => (
              <ProfilePost key={p.id} p={p} a={a} detail={detail} />
            ))}
          </div>
          {!list.length && (
            <div className="blank">
              <Grid3x3 />
              <strong>
                {find || tab === "Reels"
                  ? "No matches"
                  : scope === "Imported"
                    ? "No imported posts"
                    : "No posts here yet"}
              </strong>
              {find || tab === "Reels" ? (
                <B cls="link" onClick={() => latest(scope)}>
                  Clear filters
                </B>
              ) : a.mode === "Setup" ? (
                <B cls="line" onClick={() => open("account", idx)}>
                  Set up account
                </B>
              ) : a.mode !== "Ready" ? (
                <B cls="line" onClick={() => open("account", idx)}>
                  Account settings
                </B>
              ) : scope === "Live only" || scope === "Imported" ? (
                <B
                  cls="line"
                  disabled={a.mode !== "Ready"}
                  onClick={() => open("import", idx)}
                >
                  Add published post
                </B>
              ) : (
                <B cls="primary" onClick={() => edit()}>
                  Plan a post
                </B>
              )}
            </div>
          )}
        </section>
        <div className="scheduleBox">
          <div className="scheduleHead row">
            <h2>Up next</h2>
            <B cls="link end" aria-label="Plan a post" onClick={() => edit()}>
              <Plus />
            </B>
          </div>
          {paused && (
            <Hint warn>
              {s.paused ? "Schedule paused" : a.mode} · Check settings before
              publishing.
            </Hint>
          )}
          {planned.map((p) => (
            <div key={p.id} className={"coming " + (p === end ? "at" : "")}>
              <button onClick={() => detail(p)}>
                <Thumb {...p} />
                <div className="grow">
                  <small>
                    {fmt(p.d)} · {time(p.t)}
                  </small>
                  <b>{p.name}</b>
                </div>
                <ChevronRight />
              </button>
              {!paused && (
                <B cls="link" onClick={() => goTo(p)}>
                  <Eye />
                  {ig ? "See grid after this" : "Preview through this post"}
                </B>
              )}
            </div>
          ))}
          {!planned.length && (
            <div className="stack">
              <small>No reminders scheduled.</small>
              <B cls="line" onClick={() => edit()}>
                Create a post
              </B>
            </div>
          )}
          {planned.length > 0 && (
            <small className="publishNote">
              <CalendarClock />
              Manual reminders · You publish on {net}.
            </small>
          )}
          {others.map((p) => (
            <button className="origin" onClick={() => detail(p)} key={p.id}>
              <div className="grow">
                <small>
                  {p.st === "Uncertain" ? "Check before retrying" : p.st}
                </small>
                <b>{p.name}</b>
              </div>
              <ChevronRight />
            </button>
          ))}
          {talks.map((m) => (
            <button className="origin" onClick={() => reply(m)} key={m.id}>
              <MessageCircle />
              <div className="grow">
                <small>{m.n}</small>
                <b>{m.q}</b>
              </div>
              <ChevronRight />
            </button>
          ))}
          <div className="importBox">
            <b>Manual account</b>
            <small>Add your existing posts using their public links.</small>
            <B cls="link" onClick={() => open("account", idx)}>
              Account settings <ArrowRight />
            </B>
          </div>
        </div>
      </div>
    </div>
  );
}

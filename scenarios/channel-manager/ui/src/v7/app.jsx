import { rezone } from "./clock";
import { campaignView, mergeCampaign, switchCampaign } from "./campaigns";
import React, { useState, useRef, useEffect } from "react";
import {
  post,
  B,
  refreshDay,
  nav,
  ChevronRight,
  CircleCheck,
  Mark,
  Radio,
  Sheet,
} from "./shared";
import { blank, Setup } from "./setup";
import { defaults, Preferences } from "./preferences";
import { Today } from "./Today";
import { Planner } from "./Planner";
import { WorkspaceHeader } from "./WorkspaceHeader";
import { Navigation } from "./Navigation";
import { postReview } from "./postReview";
import { workspaceDialogs } from "./workspaceDialogs";
import { workspacePages } from "./workspacePages";
function route() {
  const key = location.hash.slice(2) || location.pathname.split("/").pop();
  return (
    [...nav.map(([name]) => name), "Settings"].find(
      (name) => name.toLowerCase() === key,
    ) || "Today"
  );
}
export function Workspace({ initial, persist }) {
  const fresh = !initial?.s.url,
    onRecover = () => location.reload();
  let [prefs, configure] = useState(() => ({
      ...defaults(),
      ...initial?.prefs,
    })),
    [section, changeSection] = useState("home"),
    [previous, rememberPage] = useState("Today");
  const save = (data, note) => {
    if (data.zone && data.zone !== prefs.zone) {
      set((old) => ({
        ...old,
        posts: rezone(old.posts, prefs.zone, data.zone),
      }));
    }
    configure((old) => ({ ...old, ...data }));
    if (note) patch({}, note, prefs.name + " · Settings");
  };
  function jump(to = "home") {
    if (page !== "Settings") rememberPage(page);
    changeSection(to);
    close();
    go("Settings");
    tell("");
    window.scrollTo(0, 0);
  }
  function leave() {
    close();
    go(previous === "Profile" && !s.accounts[idx] ? "Today" : previous);
    tell("");
    window.scrollTo(0, 0);
  }
  let [savedPost, remember] = useState(null),
    [idx, select] = useState(0),
    [first, setup] = useState(fresh);
  function showProfile(i) {
    select(i);
    visit("Profile");
  }
  function start(data) {
    set({ ...blank(), ...data, logs: [...data.logs, ...all.logs] });
    select(0);
    setup(false);
    visit("Today");
  }

  let [all, set] = useState(() => initial?.s ?? blank()),
    [page, go] = useState(route),
    [stack, push] = useState([]),
    [toast, tell] = useState(""),
    [filter, F] = useState("All"),
    [layout, L] = useState("Agenda"),
    [week, W] = useState(0),
    [acct, A] = useState("All accounts"),
    timer = useRef();
  const s = React.useMemo(() => campaignView(all), [all]);
  const { msgs, posts, accounts, logs } = s,
    unread = msgs.filter((m) => !m.done),
    acc = (p) => accounts[p.a],
    get = (id) => posts.find((p) => p.id === id),
    pend = posts.filter((p) => ["Review", "Uncertain", "Held"].includes(p.st)),
    next = posts.filter((p) => p.st === "Scheduled").sort(bydate),
    tasks = pend.length + Number(!!unread.length);

  function bydate(p, q) {
    return (p.d + p.t).localeCompare(q.d + q.t);
  }
  function flash(m, item) {
    remember(item || null);
    tell(m);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => tell(""), 3600);
  }
  function patch(fields, what, detail) {
    const stamp = new Date().toLocaleString(undefined, {
      timeZone: prefs.zone,
    });
    set((old) => ({
      ...mergeCampaign(old, fields),
      ...(what
        ? {
            logs: [
              [what, [detail, stamp].filter(Boolean).join(" · ")],
              ...old.logs,
            ],
          }
        : {}),
    }));
  }
  function update(p, fields, what) {
    patch(
      { posts: posts.map((x) => (x.id === p.id ? { ...x, ...fields } : x)) },
      what,
      what && p.name + " · " + acc(p).p,
    );
  }
  let open = (...x) =>
      first && x[0] === "add" ? visit("Today") : push((a) => [...a, x]),
    close = () => push([]),
    back = () => push((a) => a.slice(0, -1)),
    done = (m, item) => {
      close();
      flash(m, item);
    };
  const inboxProps = {
    all,
    s,
    prefs,
    patch,
    done,
    visit,
    edit,
    open,
    detail,
    back,
    flash,
  };
  const [initialMetric, focusMetric] = useState();
  function visit(v, metric) {
    focusMetric(metric);
    close();
    tell("");
    go(v);
    window.scrollTo(0, 0);
    F("All");
    A("All accounts");
    W(0);
  }
  function detail(p) {
    open("post", p.id);
  }
  function edit(p, day) {
    if (!accounts.length) return visit("Today");
    open(
      "edit",
      p ||
        post(
          Date.now(),
          "",
          page === "Profile"
            ? idx
            : Math.max(
                0,
                accounts.findIndex((a) => a.mode === "Ready"),
              ),
          4,
          "10:00",
          "Draft",
          4,
          "",
          s.url,
        ),
      day,
    );
  }
  function reply(m) {
    open("reply", m.id);
  }
  function navBtn([n, I]) {
    return (
      <B
        key={n}
        cls={page === n ? "here" : ""}
        onClick={() => visit(n)}
        aria-current={page === n ? "page" : undefined}
      >
        <I />
        {n}
        {n === "Inbox" && !!unread.length && (
          <b className="count">{unread.length}</b>
        )}
      </B>
    );
  }
  refreshDay(prefs.zone);
  const mounted = useRef({ s: all, prefs });
  useEffect(() => {
    if (mounted.current.s !== all || mounted.current.prefs !== prefs) {
      mounted.current = { s: all, prefs };
      persist({ s: all, prefs });
    }
  }, [s, prefs, first]);
  useEffect(() => {
    if (first) return;
    const fn = (e) => {
      if (document.querySelector("dialog[open]")) return;
      if ((e.metaKey || e.ctrlKey) && e.key === "k" && !stack.length) {
        e.preventDefault();
        open("search");
      }
      if (
        !/INPUT|TEXTAREA|SELECT/.test(e.target.tagName) &&
        !stack.length &&
        !e.ctrlKey &&
        !e.metaKey &&
        e.key === "n"
      )
        edit();
    };
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  });
  useEffect(() => {
    const mq = matchMedia("(prefers-color-scheme:dark)");
    const apply = () => {
      document.documentElement.dataset.look =
        prefs.theme === "System"
          ? mq.matches
            ? "Dark"
            : "Light"
          : prefs.theme;
      document.documentElement.dataset.still = prefs.still ? "yes" : "no";
    };
    apply();
    mq.addEventListener("change", apply);
    return () => mq.removeEventListener("change", apply);
  }, [prefs.theme, prefs.still]);
  useEffect(() => {
    const navigate = () => visit(route());
    window.addEventListener("hashchange", navigate);
    return () => window.removeEventListener("hashchange", navigate);
  });
  useEffect(() => {
    if (page !== "Profile" && route() !== page)
      history.replaceState(null, "", "#/" + page.toLowerCase());
  }, [page]);
  if (first && page === "Today")
    return (
      <div data-testid="page-dashboard">
        <Setup finish={start} />
      </div>
    );
  function activate(c) {
    set((old) => switchCampaign(old, c));
    select(0);
    visit("Today");
  }
  const today = () => (
      <Today
        {...{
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
        }}
      />
    ),
    planner = () => (
      <Planner
        {...{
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
        }}
      />
    ),
    navigation = () => (
      <Navigation
        {...{
          first,
          visit,
          open,
          s,
          navBtn,
          accounts,
          page,
          idx,
          showProfile,
          jump,
          prefs,
        }}
      />
    ),
    top = () => (
      <WorkspaceHeader {...{ open, page, accounts, idx, s, jump, edit }} />
    );
  const { inbox, results, accountList, profile, activity } = workspacePages({
    inboxProps,
    prefs,
    initialMetric,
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
    idx,
    onRecover,
    patch,
    flash,
    reply,
    logs,
  });
  const { bodyPost, problem, Preview, text } = postReview({
    acc,
    all,
    s,
    prefs,
    msgs,
    update,
    done,
    showProfile,
    open,
    edit,
    stack,
    reply,
    get,
  });
  const { titles, content } = workspaceDialogs({
    get,
    msgs,
    s,
    open,
    detail,
    showProfile,
    all,
    patch,
    done,
    navigation,
    bodyPost,
    prefs,
    save,
    flash,
    back,
    problem,
    Preview,
    visit,
    inboxProps,
    acc,
    text,
    update,
    posts,
    close,
    accounts,
    reply,
    jump,
    page,
    idx,
    A,
    activate,
  });
  const settingsProps = {
    prefs,
    save,
    jump,
    leave,
    section,
    navigation,
    idx,
    previous,
    showProfile,
    s,
    flash,
    open,
    patch,
    visit,
    detail,
  };
  return (
    <>
      {page === "Settings" ? (
        <div data-testid="page-settings">
          <Preferences {...settingsProps} />
        </div>
      ) : (
        <>
          <aside>
            <div className="brand">
              <Mark />
              Channel Manager
            </div>
            {navigation()}
          </aside>
          <main
            data-testid={
              page === "Today" ? "page-dashboard" : "page-" + page.toLowerCase()
            }
          >
            <div className="wrap">
              {top()}
              {{
                Profile: profile,
                Today: today,
                Planner: planner,
                Inbox: inbox,
                Results: results,
                Accounts: accountList,
                Activity: activity,
              }[page]()}
            </div>
          </main>
          <nav className="tabbar">
            {nav.slice(0, 4).map(navBtn)}
            <B
              cls={["Profile", "Accounts"].includes(page) ? "here" : ""}
              onClick={() => visit("Accounts")}
            >
              <Radio />
              Accounts
            </B>
          </nav>
        </>
      )}
      {stack.map(([v, k, a], i) => (
        <Sheet
          key={i + v}
          close={close}
          back={i > 0 ? back : null}
          title={titles[v]}
          wide={v === "edit" || v === "operations"}
        >
          <div className="body">{content(v, k, a)}</div>
        </Sheet>
      ))}
      {toast && (
        <div className="toast" role="status">
          <CircleCheck />
          {toast}
          {savedPost && get(savedPost) && (
            <B
              onClick={() => {
                tell("");
                detail(get(savedPost));
              }}
            >
              View post
              <ChevronRight />
            </B>
          )}
        </div>
      )}
    </>
  );
}

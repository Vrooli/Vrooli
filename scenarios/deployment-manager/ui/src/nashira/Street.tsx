import { reviewSignal, nextStep } from "./storeReview";
import { questionDeadline } from "./questionDeadline";
import { usePendingMessages } from "./pendingMessages";
import { appName, appNames, matchesApp } from "./appNames";
import { useQueries } from "@tanstack/react-query";
import { automaticStop, stopDetail, trialOptions } from "./trial";
import { StreetSales } from "./Money";
import { OpeningDays } from "./OpeningDays";
import { useOffice } from "./officeState";
import { useLayoutEffect, useRef, useState } from "react";
import {
  LayoutGrid,
  Plus,
  Store,
  Hand,
  ShieldAlert,
  MessageCircleQuestion,
} from "lucide-react";
import { appIcon } from "./icons";
import { Panorama } from "./Panorama";
import { summarize, type Row } from "./storefront";
import { status, type Shop } from "./shops";

import { preparation, preparationWork } from "./preparation";
interface Props {
  activity?: React.ReactNode;
  reviewRows?: { app: string; profile: string; shops: Shop[] }[];
  rows: Row[];
  catalog: Shop[];
  selected: string;
  choose: (id: string) => void;
  visit: (id: string, app: string, profile?: string) => void;
  add: () => void;
  plan?: () => void;
  people?: (app: string) => void;
  money: () => void;
  office: (turn: boolean) => void;
  seller?: () => void;
  versions?: (app: string, profile: string) => void;
  answers?: (app: string) => void;
  phone: boolean;
}

export function Street({
  activity,
  reviewRows,
  rows,
  catalog,
  selected,
  choose,
  visit,
  add,
  plan,
  people,
  money,
  office,
  seller,
  versions,
  answers,
  phone,
}: Props) {
  const [pictures, setPictures] = useState(false);
  const [query, setQuery] = useState("");
  const scope = rows.filter((r) => !selected || r.app === selected);
  const names = appNames(rows);
  const matches =
    scope.length > 5 ? scope.filter((r) => matchesApp(r, query)) : scope;
  const items = catalog.map((shop) => summarize(shop, scope));
  const open = items.filter((i) => i.open).length;
  const noWalk =
    selected && open > 0 && items.filter((i) => i.untried).length === open;
  const settings = useOffice();
  const tasks = preparationWork(scope);
  const needs: {
    title: string;
    detail: string;
    tone: string;
    button: string;
    run: () => void;
    question?: string;
  }[] = scope.flatMap((row) =>
    row.shops
      .filter((shop) => ["bad", "go"].includes(status(shop.state).tone))
      .map((shop) => ({
        title: appName(names, row.app) + " · " + shop.name,
        detail: status(shop.state).label,
        tone: status(shop.state).tone,
        button: "Look",
        run: () => visit(shop.id, row.app),
      })),
  );
  if (settings.isError)
    needs.unshift({
      title: "Couldn’t check your papers",
      detail: "Open the office to try again.",
      tone: "bad",
      button: "Office",
      run: () => office(false),
    });
  else if (
    settings.data &&
    !settings.data.seller.kind &&
    scope.some((r) => preparation(r).length)
  )
    needs.unshift({
      title: "Who’s selling, you or a company?",
      detail: "Compare the paperwork and testing time for each choice.",
      tone: "go",
      button: "Choose",
      run: seller ?? (() => office(true)),
    });
  else if (tasks.count)
    needs.unshift({
      title: "Do your part, in one sitting",
      detail: `${tasks.count} tasks · ${tasks.minutes} minutes`,
      tone: "go",
      button: "Start",
      run: () => office(true),
    });
  for (const paper of settings.data?.papers ?? []) {
    if (paper.state === "soon" || paper.state === "expired")
      needs.unshift({
        title:
          paper.name +
          (paper.state === "expired"
            ? " expired"
            : ` ends in ${paper.days} days`),
        detail: paper.shops.join(" · "),
        tone: "bad",
        button: "Renew",
        run: () => office(false),
      });
  }
  // A second deployment can have a separate deadline at the same store.
  for (const { app, shops, profile } of reviewRows ??
    scope.map((row) => ({
      app: row.app,
      shops: preparation(row),
      profile: undefined,
    }))) {
    for (const shop of shops) {
      const review = shop.store_review;
      const signal = reviewSignal(shop);
      if (review && signal?.action) {
        const entry = review.latest;
        needs.unshift({
          title: [
            appName(names, app),
            profile &&
            reviewRows?.some((p) => p.app === app && p.profile !== profile)
              ? profile
              : "",
            shop.name,
            entry?.version,
            signal.label,
          ]
            .filter(Boolean)
            .join(" · "),
          detail: nextStep(review),
          tone: signal.tone,
          button: "Review",
          run: () =>
            profile ? visit(shop.id, app, profile) : visit(shop.id, app),
        });
      }
    }
  }
  for (const row of scope)
    for (const shop of preparation(row)) {
      const test = shop.opening?.play;
      if (test?.pending && test.checked && test.checked !== test.today)
        needs.unshift({
          title: `${appName(names, row.app)} · Google Play · Check testers`,
          detail: test.reason,
          tone: "go",
          button: "Review",
          run: () => visit(shop.id, row.app),
        });
      for (const change of shop.changes ?? []) {
        const n = Object.keys(change.questions).length;
        if (n)
          needs.unshift({
            title: `${appName(names, row.app)} · ${shop.name} · ${n} new question${n === 1 ? "" : "s"}`,
            detail: questionDeadline(change.due),
            question: change.source,
            tone: "bad",
            button: n === 1 ? "Read it" : "Read them",
            run: () => (answers ? answers(row.app) : visit(shop.id, row.app)),
          });
      }
    }
  const tracked = scope.flatMap((row) => {
    const shop = row.shops.find((s) => s.trial_profile);
    return shop?.trial_profile
      ? [{ row, profile: shop.trial_profile, id: shop.id }]
      : [];
  });
  const trials = useQueries({
    queries: tracked.map(({ row, profile, id }) =>
      trialOptions(row.app, profile, id),
    ),
  });
  const inbox = usePendingMessages();
  if (people) {
    if (inbox.isError)
      needs.unshift({
        title: "Couldn’t check messages",
        detail: "Open People to try again.",
        tone: "bad",
        button: "Read",
        run: () => people(selected),
      });
    else
      for (const item of [...(inbox.data ?? [])].reverse()) {
        if (selected && selected !== item.app) continue;
        needs.unshift({
          title:
            appName(names, item.app) +
            " · " +
            (item.count === 1
              ? "One message needs an answer"
              : String(item.count) + " messages need an answer"),
          detail: item.due
            ? "Refund reply due " +
              new Date(item.due).toLocaleString(undefined, {
                dateStyle: "medium",
                timeStyle: "short",
              })
            : item.refusals
              ? "A shop refused a change."
              : "Check the draft before replying.",
          tone: item.refunds || item.refusals ? "bad" : "go",
          button: "Read messages",
          run: () => people(item.app),
        });
      }
  }
  trials.forEach(({ data, isError }, i) => {
    const entry = tracked[i];
    if (!entry) return;
    const { row, profile, id } = entry;
    if (isError || data?.state === "unconnected") {
      needs.unshift({
        title: `${appName(names, row.app)} · Trial status unavailable`,
        detail: "Check the website connection.",
        tone: "bad",
        button: "Check",
        run: () => visit(id, row.app),
      });
    } else if (data?.state === "stopped") {
      needs.unshift({
        title: `${appName(names, row.app)} ${data.version} ${automaticStop(data) ? "stopped itself" : "is stopped"}`,
        detail: stopDetail(data),
        tone: "bad",
        button: "See why",
        run: () => (versions ? versions(row.app, profile) : visit(id, row.app)),
      });
    }
  });
  const [expanded, expand] = useState(false);
  const empty = !rows.length;
  const tray = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const strip = tray.current;
    const active = strip?.querySelector<HTMLButtonElement>(
      'button[aria-pressed="true"]',
    );
    if (!strip || !active) return;
    // Move only the horizontal tray. Returning from a door must leave the
    // Street and the page scroll position under the operator’s control.
    const reveal = () => {
      const bounds = strip.getBoundingClientRect(),
        choice = active.getBoundingClientRect();
      if (choice.left < bounds.left || choice.right > bounds.right)
        strip.scrollLeft +=
          choice.left - bounds.left + (choice.width - bounds.width) / 2;
    };
    reveal();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(reveal);
    observer.observe(strip);
    return () => observer.disconnect();
  }, [selected, rows.length, phone]);
  return (
    <>
      <section
        className={
          "sky " +
          (pictures ? "wall" : rows.length > 5 ? "street portfolio" : "street")
        }
      >
        <div className="sh">
          <div
            className="tray"
            ref={tray}
            data-testid="app-tray"
            role="group"
            aria-label="Apps"
          >
            <button aria-pressed={!selected} onClick={() => choose("")}>
              All apps
            </button>
            {rows.map((row) => (
              <button
                key={row.app}
                aria-pressed={row.app === selected}
                onClick={() => choose(row.app)}
              >
                <img
                  width="24"
                  height="24"
                  alt=""
                  src={appIcon(row.app)}
                  onError={(e) => {
                    e.currentTarget.hidden = true;
                  }}
                />{" "}
                {appName(names, row.app)}
              </button>
            ))}
            <button data-testid="add-app" className="plus" onClick={add}>
              <Plus size={18} />
              Add an app
            </button>
          </div>
          <div className="hd">
            <div>
              <h1 data-testid="street-heading">
                {empty
                  ? "Your street is empty"
                  : noWalk
                    ? `No shopper walk for ${scope[0]?.name}`
                    : selected
                      ? `${scope[0]?.name} is open in ${open} ${open === 1 ? "shop" : "shops"}`
                      : `Open in ${open} of ${items.length} shops`}
              </h1>
              <p>
                {empty ? (
                  "Choose an app to deploy or plan its first shop."
                ) : (
                  <>
                    {noWalk && (
                      <>
                        Open in {open} {open === 1 ? "shop" : "shops"}.{" "}
                      </>
                    )}
                    <StreetSales app={selected} open={money} />
                  </>
                )}
              </p>
            </div>
            {!empty && (
              <div className="vsw" role="group" aria-label="Show as">
                <button
                  aria-label="Street"
                  aria-pressed={!pictures}
                  onClick={() => setPictures(false)}
                >
                  <Store size={20} />
                </button>
                <button
                  aria-label="Pictures"
                  aria-pressed={pictures}
                  onClick={() => setPictures(true)}
                >
                  <LayoutGrid size={20} />
                </button>
              </div>
            )}
          </div>
        </div>
        {pictures ? (
          <div className="wall all">
            {scope.length > 5 && (
              <label className="find">
                <input
                  aria-label="Search apps"
                  placeholder="Search"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
            )}
            {!matches.length && query && (
              <p role="status">No apps match this search.</p>
            )}
            <div className="tblw">
              <table className="grid">
                <thead>
                  <tr>
                    <th>App</th>
                    {catalog.map((s) => (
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
                      {catalog.map((s) => {
                        const entry = r.shops.find((x) => x.id === s.id);
                        const state =
                          reviewSignal(entry) ?? status(entry?.state);
                        return (
                          <td key={s.id}>
                            <button
                              className={"dot " + state.tone}
                              onClick={() => visit(s.id, r.app)}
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
          </div>
        ) : (
          <Panorama items={items} phone={phone} visit={visit} />
        )}
      </section>
      {activity && <div className="needs work-pending">{activity}</div>}
      {selected &&
        scope.map((row) => (
          <OpeningDays
            key={row.app}
            shops={preparation(row)}
            visit={(id) => visit(id, row.app)}
          />
        ))}
      <section className="needs" data-testid="needs">
        {empty ? (
          <div className="need big">
            <span className="ni">
              <Store />
            </span>
            <div>
              <b>Add your first app</b>
              <small>Start with a private setup</small>
            </div>
            <button className="b pri" onClick={add}>
              <Plus size={18} />
              Add an app
            </button>
          </div>
        ) : (
          <>
            <h2>
              {needs.length === 0
                ? settings.isPending
                  ? "Checking your papers…"
                  : trials.some((t) => t.isPending)
                    ? "Checking trials…"
                    : "No outstanding shop tasks"
                : needs.length === 1
                  ? "One thing needs you"
                  : `${["", "", "Two", "Three", "Four", "Five", "Six"][needs.length] ?? needs.length} things need you`}
            </h2>
            {(expanded || needs.length < 5 ? needs : needs.slice(0, 3)).map(
              (item) => (
                <div
                  key={item.title + (item.question ?? "")}
                  className={"need " + item.tone}
                >
                  <span className="ni">
                    {item.question ? (
                      <MessageCircleQuestion />
                    ) : item.tone === "bad" ? (
                      <ShieldAlert />
                    ) : (
                      <Hand />
                    )}
                  </span>
                  <div>
                    <b>{item.title}</b>
                    <small>{item.detail}</small>
                  </div>
                  <button className="b pri" onClick={item.run}>
                    {item.button}
                  </button>
                </div>
              ),
            )}
            {!expanded && needs.length > 4 && (
              <button className="b txt" onClick={() => expand(true)}>
                {needs.length - 3} more
              </button>
            )}
          </>
        )}
      </section>
      {selected && plan && (
        <section className="needs">
          <button className="b" onClick={plan}>
            Edit opening plan
          </button>
        </section>
      )}
    </>
  );
}

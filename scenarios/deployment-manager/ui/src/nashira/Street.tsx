import { appIcon } from "./icons";
import { useStreetTasks, type TaskActions } from "./useStreetTasks";

import { StreetQueue } from "./StreetQueue";
import { appName } from "./appNames";
import { StreetSales } from "./Money";
import { OpeningDays } from "./OpeningDays";
import { useLayoutEffect, useRef, useState } from "react";
import {
  List,
  Globe,
  Plus,
  Store,
  Hand,
  ShieldAlert,
  MessageCircleQuestion,
} from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { useWebsite, useWebsiteConnection } from "./websiteStatus";
import { Panorama } from "./Panorama";
import { summarize, downloadStatus } from "./storefront";
import type { AvailableApp, Shop } from "./shops";
import { preparation } from "./preparation";
interface Props extends TaskActions {
  activity?: React.ReactNode;
  catalog: Shop[];
  suggestedApp?: AvailableApp;
  choose: (id: string) => void;
  add: () => void;
  plan?: () => void;
  money: () => void;
  website: () => void;
  prepare: (app: string) => void;
  phone: boolean;
}
export function Street({
  activity,
  reviewRows,
  rows,
  catalog,
  suggestedApp,
  selected,
  choose,
  visit,
  add,
  plan,
  people,
  money,
  website,
  prepare,
  office,
  seller,
  versions,
  answers,
  phone,
}: Props) {
  const [params, navigate] = useSearchParams();
  const queue = params.has("queue");
  // Discovery is read-only. Keep an unsaved app out of portfolio queries,
  // shop counts and profile mutations until its owner saves a plan.
  const suggestion =
    !rows.length && suggestedApp
      ? {
          ...suggestedApp,
          name:
            suggestedApp.id === "web-console"
              ? "Web Console"
              : suggestedApp.name,
        }
      : undefined;
  const preview = !!suggestion && params.get("candidate") === suggestion.id;
  const landing = !selected && !preview && params.has("landing");
  function setQueue(enabled: boolean) {
    const next = new URLSearchParams(params);
    if (enabled) next.set("queue", "1");
    else next.delete("queue");
    navigate(next, { replace: true });
  }
  const site = useWebsite();
  const domain = site.data?.domain || "Website";
  const live = !site.isError && site.data?.live;
  const checking = site.isPending;
  const siteTitle = checking
    ? "Checking website…"
    : live
      ? domain + " is live"
      : "Check website";
  const siteDetail = checking
    ? "Checking the public page"
    : !live
      ? "Couldn’t confirm availability"
      : site.data?.mode === "Waitlist"
        ? "Waitlist open"
        : "Downloads, sign-in and payments need checks";
  const { scope, names, needs, tasks } = useStreetTasks({
    rows,
    selected,
    reviewRows,
    office,
    visit,
    seller,
    people,
    versions,
    answers,
  });
  // The website receipt records app distribution. Only a public probe can
  // say whether the landing page is serving visitors.
  const destinations = catalog.map((shop) =>
    shop.id === "website" ? { ...shop, name: "Downloads" } : shop,
  );
  const items = destinations.map((shop) => summarize(shop, scope));
  const street = items
    .filter((item) => !landing || item.shop.id === "website")
    .map((item) => {
      if (selected || preview || item.shop.id !== "website") return item;
      return {
        ...item,
        shop: { ...item.shop, name: domain },
        app: "",
        untried: false,
        front: { pose: live ? ("open" as const) : ("work" as const), apps: [] },
        open: !!live,
        label: live ? "Live" : checking ? "Checking" : "Check",
        tone: live ? "ok" : checking ? "calm" : "bad",
      };
    });
  const open = items.filter((i) => i.open).length;
  const noWalk =
    selected && open > 0 && items.filter((i) => i.untried).length === open;
  const [expanded, expand] = useState(false);
  const empty = !rows.length;
  const current = scope[0];
  const selectedName = current ? appName(names, current.app) : "";
  const headline = preview
    ? `${suggestion.name} downloads`
    : !selected
      ? siteTitle
      : noWalk
        ? "No shopper walk for " + selectedName
        : open
          ? selectedName +
            " is open in " +
            String(open) +
            (open === 1 ? " shop" : " shops")
          : selectedName + " downloads";
  function pick(app: string, siteOnly = false) {
    if (siteOnly)
      navigate({
        page: "street",
        landing: "1",
        ...(queue ? { queue: "1" } : {}),
      });
    else choose(app);
  }
  function openDestination(id: string, app: string) {
    if (id === "website" && !app && !preview) return website();
    if (suggestion) {
      if (["play", "ios", "win", "mac", "linux"].includes(id))
        navigate({ page: "stores", app: suggestion.id, shop: id });
      else if (["dir", "chrome"].includes(id))
        navigate({ page: "deploy", target: "plugin" });
      else prepare(suggestion.id);
      return;
    }
    const row = app
      ? scope.find((r) => r.app === app)
      : scope.length === 1
        ? current
        : undefined;
    const receipt = row?.shops.find((shop) => shop.id === id);
    if (
      row &&
      receipt?.state === "none" &&
      (receipt.mac_app_store ||
        (receipt.store_setup && !receipt.store_review?.latest))
    ) {
      navigate({ page: "stores", app: row.app, shop: id });
      return;
    }
    visit(id, app);
  }
  function openPaper(key: string) {
    const account =
      scope.length === 1 &&
      current?.shops.find((shop) => shop.store_setup?.account === key);
    if (current && account)
      navigate({ page: "stores", app: current.app, shop: account.id });
    else
      navigate({
        page: "turn",
        ...(selected ? { app: selected } : {}),
        paper: key,
      });
  }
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
  }, [selected, landing, preview, rows.length, phone]);
  return (
    <>
      <section
        className={
          "sky " +
          (queue ? "compact" : rows.length > 5 ? "street portfolio" : "street")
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
            <button
              aria-pressed={!selected && !landing && !preview}
              onClick={() => pick("")}
            >
              All apps
            </button>
            {suggestion && (
              <button
                aria-pressed={preview}
                title={suggestedApp?.name}
                onClick={() =>
                  navigate({
                    page: "street",
                    candidate: suggestion.id,
                    ...(queue ? { queue: "1" } : {}),
                  })
                }
              >
                {suggestion.name}
              </button>
            )}
            {rows.map((row) => (
              <button
                key={row.app}
                aria-pressed={row.app === selected}
                onClick={() => pick(row.app)}
              >
                {rows.length > 5 && (
                  <img
                    alt=""
                    width={24}
                    height={24}
                    src={appIcon(row.app)}
                    onError={(e) => {
                      e.currentTarget.hidden = true;
                    }}
                  />
                )}
                {appName(names, row.app)}
              </button>
            ))}
            <button aria-pressed={landing} onClick={() => pick("", true)}>
              Landing page
            </button>
            <button data-testid="add-app" className="plus" onClick={add}>
              <Plus size={18} />
              Add an app
            </button>
          </div>
          <div className="hd">
            <div>
              <h1 data-testid="street-heading" aria-live="polite">
                {headline}
              </h1>
              <p>
                {preview ? (
                  "No saved release"
                ) : selected && current ? (
                  open ? (
                    <>
                      {noWalk && (
                        <span>
                          Open in {open} {open === 1 ? "shop" : "shops"}.{" "}
                        </span>
                      )}
                      <StreetSales app={selected} open={money} />
                    </>
                  ) : (
                    downloadStatus(current)
                  )
                ) : (
                  siteDetail
                )}
              </p>
            </div>
            <div className="vsw" role="group" aria-label="Show as">
              <button
                aria-label="Street view"
                aria-pressed={!queue}
                onClick={() => setQueue(false)}
              >
                <Store size={20} />
              </button>
              <button
                aria-label="Queue"
                aria-pressed={queue}
                onClick={() => setQueue(true)}
              >
                <List size={20} />
              </button>
            </div>
          </div>
        </div>
        {!queue && street.length > 0 && (
          <Panorama
            key={selected || (landing ? "site" : "all")}
            phone={phone}
            items={street}
            visit={openDestination}
          />
        )}
      </section>
      <section className="needs dm" data-testid="needs">
        <h2>{queue ? "Destinations" : "Needs you"}</h2>
        {!selected && !landing && open > 0 && (
          <StreetSales app="" open={money} />
        )}
        {!selected && !preview && (
          <div className="drow">
            <Globe size={23} />
            <div>
              <strong>
                {queue ? (
                  domain
                ) : live ? (
                  <WebsiteTask domain={domain} />
                ) : (
                  siteTitle
                )}
              </strong>
              <small>
                {queue
                  ? live
                    ? "Live · " +
                      (site.data?.mode === "Waitlist"
                        ? "Waitlist open"
                        : site.data?.mode === "Testing"
                          ? "Test payments"
                          : site.data?.build
                            ? "Build identified"
                            : "Release unknown")
                    : siteDetail
                  : domain + " · Landing page"}
              </small>
            </div>
            <button className={queue ? "b" : "b pri"} onClick={website}>
              View site
            </button>
          </div>
        )}
        {!landing && (
          <StreetQueue
            key={selected}
            queue={queue}
            scope={scope}
            names={names}
            destinations={destinations}
            papers={tasks.papers}
            suggestion={suggestion}
            openDestination={openDestination}
            openPaper={openPaper}
            prepare={prepare}
            showAll={() => setQueue(true)}
            choose={choose}
            add={add}
          />
        )}
      </section>
      {!landing && (
        <>
          {activity && <div className="needs work-pending">{activity}</div>}
          {selected &&
            scope.map((row) => (
              <OpeningDays
                key={row.app}
                shops={preparation(row)}
                visit={(id) => visit(id, row.app)}
              />
            ))}
          {!empty && needs.length > 0 && (
            <section className="needs dm" aria-label="Shop tasks">
              <h2>Shop tasks</h2>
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
            </section>
          )}
          {selected && plan && (
            <section className="needs">
              <button className="b" onClick={plan}>
                Edit opening plan
              </button>
            </section>
          )}
        </>
      )}
    </>
  );
}

function WebsiteTask({ domain }: { domain: string }) {
  const { inventory, failed, connected } = useWebsiteConnection(domain);
  if (inventory.isPending) return <>Checking deployment history…</>;
  if (failed) return <>Check server access</>;
  return connected ? (
    <>Review customer checks</>
  ) : (
    <>Connect deployment history</>
  );
}

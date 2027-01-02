import { strings } from "../consts/strings";
import { getCurrentLocale, i18n, useTranslation } from "../i18n";
import { useRef, useState } from "react";
import { RouteSource } from "../api/routes";
import { Icon, Label, Square } from "./parts";
import { deadline, remaining } from "./library";
import { phoneConfirmed, readActivityDays } from "./preferences";
import type { RemoteApp, SharedProps } from "./types";

const optionLabels = new Map([
  ["Blocked", strings.remote.blocked],
  ["Sign-ins", strings.remote.signIns],
  ["Saved", strings.remote.saved],
  ["Active", strings.remote.active],
  ["Off", strings.remote.off],
  ["New to setup", strings.remote.newToSetup],
  ["Never ends", strings.remote.neverEnds],
  ["Local web apps", strings.remote.localWebApps],
  ["All events", strings.remote.allEvents],
  ["Access changes", strings.remote.accessChanges],
  ["Checks & settings", strings.remote.checksSettings],
  ["All categories", strings.remote.allCategories],
  ["All states", strings.remote.allStates],
  ["Newest first", strings.remote.newestFirst],
  ["Oldest first", strings.remote.oldestFirst],
  ["Event A–Z", strings.remote.eventAZ],
  ["Name A–Z", strings.remote.nameAZ],
  ["Name Z–A", strings.remote.nameZA],
  ["Active first", strings.remote.activeFirst],
  ["Ending soon", strings.remote.endingSoon],
]);
export interface Entry {
  title: string;
  detail: string;
  time: number;
  kind: string;
}
type Start = SharedProps["start"];
interface Props {
  apps?: RemoteApp[];
  entries?: Entry[];
  mode: "picker" | "library" | "history";
  start: Start;
}

export function AppRow({
  app,
  index,
  start,
}: {
  app: RemoteApp;
  index: number;
  start: Start;
}) {
  const { t } = useTranslation();
  const confirmed = phoneConfirmed(app.lease?.id ?? "");
  const saved = !!app.route;
  const status = app.active
    ? confirmed
      ? t(strings.remote.confirmedOnPhone)
      : t(strings.remote.awaitingTest)
    : t(strings.remote.saved);
  return (
    <div className="row item app">
      <Square name={app.icon} className={"s" + String(index % 5)} />
      <Label
        title={app.name}
        detail={
          saved || app.active
            ? t(strings.remote.cloudflareLabel) + status
            : t(strings.remote.onlyOnThisComputer)
        }
      />
      <span className={app.active ? "tag" : "tag idle"}>{remaining(app)}</span>
      {app.active ? (
        <button className="link" onClick={() => start("handoff", app)}>
          <Icon name="qr-code" />
          {t(strings.remote.openLink)}
        </button>
      ) : (
        <button onClick={() => start("begin", app)}>
          {saved ? t(strings.remote.turnOn) : t(strings.remote.setUp)}
        </button>
      )}
      <button
        className="ico flat"
        aria-label={t(strings.remote.manage) + app.name}
        onClick={() => start("manage", app)}
      >
        <Icon name="ellipsis" />
      </button>
    </div>
  );
}
export function EventRow({ entry }: { entry: Entry }) {
  const date = new Date(entry.time);
  return (
    <div className="row item">
      <Square
        name={
          entry.kind === "Blocked"
            ? "ban"
            : entry.kind === "Sign-ins"
              ? "smartphone"
              : "history"
        }
      />
      <Label title={entry.title} detail={entry.detail} />
      <small>
        {date.toLocaleString(getCurrentLocale(), {
          month: "short",
          day: "numeric",
          hour: "numeric",
          minute: "2-digit",
        })}
      </small>
    </div>
  );
}

function category(app: RemoteApp) {
  return (app.category || i18n.t(strings.remote.other))
    .replace(/[-_]/g, " ")
    .replace(/\b\w+/g, (w) =>
      w === "ai" ? "AI" : w.charAt(0).toUpperCase() + w.slice(1),
    );
}
function byState(app: RemoteApp, filter: string) {
  switch (filter) {
    case "Active":
      return app.active;
    case "Off":
      return !app.active;
    case "Saved":
      return !!app.route;
    case "New to setup":
      return !app.route;
    case "Never ends":
      return app.active && (!app.lease || app.lease.untilStopped);
    case "Local web apps":
      return app.route?.source === RouteSource.EXTERNAL;
    default:
      return true;
  }
}
export function Catalog(props: Props) {
  return <Browse key={props.mode} {...props} />;
}
function Browse({ mode, start, entries = [], apps = [] }: Props) {
  const { t } = useTranslation();
  const history = mode === "history",
    picker = mode === "picker";
  const days = readActivityDays();
  const filters = history
    ? [
        "All events",
        "Sign-ins",
        "Access changes",
        "Blocked",
        "Checks & settings",
      ]
    : picker
      ? ["All categories", ...Array.from(new Set(apps.map(category))).sort()]
      : [
          "All states",
          "Active",
          "Off",
          "Saved",
          "New to setup",
          "Never ends",
          "Local web apps",
        ];
  const sorts = history
    ? ["Newest first", "Oldest first", "Event A–Z"]
    : picker
      ? ["Name A–Z", "Name Z–A"]
      : ["Active first", "Name A–Z", "Name Z–A", "Ending soon"];
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  const [sort, setSort] = useState("");
  const [range, setRange] = useState(days);
  const [page, setPage] = useState(0);
  const top = useRef<HTMLDivElement>(null);
  const order = sort || sorts[0];
  const matches = (text: string) =>
    text.toLowerCase().includes(query.trim().toLowerCase());
  const since = Date.now() - range * 86400000;
  const pool: (RemoteApp | Entry)[] = history ? entries : apps;
  const list = pool
    .filter((item) => {
      if ("time" in item)
        return (
          item.time >= since &&
          (!filter || filter === item.kind) &&
          matches(item.title + " " + item.detail)
        );
      return (
        matches(item.name + " " + item.id) &&
        (picker ? !filter || filter === category(item) : byState(item, filter))
      );
    })
    .sort((a, b) => {
      if ("time" in a && "time" in b)
        return order === "Event A–Z"
          ? a.title.localeCompare(b.title)
          : order === "Oldest first"
            ? a.time - b.time
            : b.time - a.time;
      if ("time" in a || "time" in b) return 0;
      const alpha = a.name.localeCompare(b.name);
      if (order === "Ending soon")
        return (
          (a.active ? deadline(a) : Infinity) -
            (b.active ? deadline(b) : Infinity) ||
          Number(b.active) - Number(a.active) ||
          alpha
        );
      if (order === "Active first") return Number(b.active) - Number(a.active);
      return order === "Name Z–A" ? -alpha : alpha;
    });
  const size = picker ? 6 : 10;
  const current = Math.min(
    page,
    Math.max(0, Math.ceil(list.length / size) - 1),
  );
  const lo = current * size,
    hi = Math.min(lo + size, list.length);
  function turn(next: number) {
    setPage(next);
    top.current?.focus();
  }
  function reset() {
    setQuery("");
    setFilter("");
    setSort("");
    setRange(days);
    turn(0);
  }
  function select(
    label: string,
    options: string[],
    value: string,
    set: (value: string) => void,
  ) {
    return (
      <select
        aria-label={label}
        value={value}
        onChange={(event) => {
          set(event.target.value);
          setPage(0);
        }}
      >
        {options.map((name, i) => {
          const key = optionLabels.get(name);
          return (
            <option key={name} value={i ? name : ""}>
              {key ? t(key) : name}
            </option>
          );
        })}
      </select>
    );
  }
  return (
    <div className="browse stack" data-k={mode} ref={top} tabIndex={-1}>
      <div className="searchline">
        <input
          type="search"
          aria-label={
            history
              ? t(strings.remote.searchActivity)
              : t(strings.remote.searchApps)
          }
          placeholder={
            history
              ? t(strings.remote.appDeviceOrEvent)
              : t(strings.remote.searchApps)
          }
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setPage(0);
          }}
        />
        {select(
          history
            ? t(strings.remote.filterByEvent)
            : picker
              ? t(strings.remote.filterByCategory)
              : t(strings.remote.filterByStatus),
          filters,
          filter,
          setFilter,
        )}
        {history && (
          <select
            aria-label={t(strings.remote.timeRange)}
            value={range}
            onChange={(event) => {
              setRange(Number(event.target.value));
              setPage(0);
            }}
          >
            <option value={days}>
              {t(strings.remote.last)} {days} {t(strings.remote.days)}
            </option>
            <option value={1}>{t(strings.remote.lastDay)}</option>
            {days > 7 && (
              <option value={7}>{t(strings.remote.last7Days)}</option>
            )}
          </select>
        )}
        {select(t(strings.remote.sortResults), sorts, sort, setSort)}
      </div>
      <div className="results">
        <div className="row spread count">
          <small role="status">
            {hi
              ? t(strings.remote.rangeSummary, {
                  start: lo + 1,
                  end: hi,
                  total: list.length,
                })
              : t(strings.remote.noMatches)}
          </small>
          {(query || filter || sort || range !== days) && (
            <button className="flat link" onClick={reset}>
              {t(strings.remote.reset)}
            </button>
          )}
        </div>
        {hi ? (
          <div className="box">
            {list.slice(lo, hi).map((item, i) => {
              if ("time" in item) return <EventRow entry={item} key={lo + i} />;
              if (picker)
                return (
                  <button
                    className="choice"
                    key={item.id}
                    onClick={() => start("begin", item)}
                  >
                    <Square name={item.icon} />
                    <Label
                      title={item.name}
                      detail={category(item) + t(strings.remote.thisComputer)}
                    />
                    <Icon name="chevron-right" />
                  </button>
                );
              return (
                <AppRow
                  key={item.route?.id || item.id}
                  app={item}
                  start={start}
                  index={apps.indexOf(item)}
                />
              );
            })}
          </div>
        ) : (
          <div className="box pad">
            <h3>
              {pool.length
                ? t(strings.remote.tryADifferentSearch)
                : t(strings.remote.nothingHereYet)}
            </h3>
            <p>
              {pool.length
                ? t(strings.remote.clearTheFiltersOrCheckThe)
                : picker
                  ? t(strings.remote.noOtherInstalledAppsWithA)
                  : history
                    ? t(strings.remote.accessChangesAndSignInsWill)
                    : t(strings.remote.addAnAppToSetUp)}
            </p>
          </div>
        )}
        {list.length > size && (
          <div className="row spread paging">
            {lo ? (
              <button onClick={() => turn(current - 1)}>
                <Icon name="arrow-left" />
                {t(strings.remote.previous)}
              </button>
            ) : (
              <span />
            )}
            {hi < list.length && (
              <button onClick={() => turn(current + 1)}>
                <Icon name="arrow-right" />
                {t(strings.remote.next)}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

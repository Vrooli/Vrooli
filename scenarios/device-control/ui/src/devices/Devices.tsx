import {
  ChevronDown,
  ListFilter,
  FolderOpen,
  Cloud,
  Ellipsis,
  Globe,
  Layers,
  LayoutGrid,
  List,
  Plus,
  RefreshCw,
  Search,
  SearchX,
  Unplug,
  ShieldCheck,
  X,
} from "lucide-react";
import { type CSSProperties, useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";

import { type Surface, detailPath, useSurfaces, temporaryAndroid } from "../api/surfaces";
import { usePreview } from "../app/previews";
import { usePreferences, updatePreferences } from "../app/preferences";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Failure, Loading } from "../components/Feedback";
import { GuestExpiry } from "./Guest";
import { availability, kinds, nameOf, surfaceInfo, typeOf, type Kind } from "./identity";
import { Cover } from "./Cover";
import { Ambient, PlayableHero } from "./tour/Hero";
import { Connect, type ConnectionKind } from "./Connect";
import { DeviceDetails } from "./DeviceDetails";
import "./devices.css";

type ConnectAction = (kind?: ConnectionKind) => void;

function Welcome({ connect, browser, live }: {
  connect: ConnectAction;
  browser: boolean;
  live: boolean;
}) {
  const { t } = useTranslation();
  const { welcome } = strings;
  const description = !browser ? welcome.subtitle : live ? strings.inventory.startLive : welcome.tryHere;
  return (
    <section className="welcome workspace-welcome" data-testid={selectors.pages.welcome}>
      <div className="welcome-hero">
        <Ambient />
        <div className="stack welcome-intro">
          <div className="eyebrow tour-rise">{t(welcome.eyebrow)}</div>
          <h1 className="tour-rise" style={{ "--i": 1 } as CSSProperties}>
            {t(live ? strings.inventory.live : welcome.title)}
          </h1>
          <p className="tour-rise" style={{ "--i": 3 } as CSSProperties}>
            {t(description)}
          </p>
          <div className="row wrap tour-rise" style={{ "--i": 4.5 } as CSSProperties}>
            {browser && (
              <button className="primary" onClick={() => connect("browser")}>
                <Globe size={18} aria-hidden />
                {t(welcome.browser)}
              </button>
            )}
            <button
              className={browser ? "ghost" : "primary"}
              data-testid={selectors.pages.connect}
              onClick={() => connect()}
            >
              <Plus size={18} aria-hidden />
              {t(welcome.connect)}
            </button>
          </div>
        </div>
        <PlayableHero />
      </div>
      <div className="welcome-paths tour-rise" style={{ "--i": 8 } as CSSProperties}>
        <button onClick={() => connect("emulator")}>
          <Layers aria-hidden />
          <strong>{t(welcome.emulator)}</strong>
          <span>{t(welcome.emulatorHint)}</span>
        </button>
        <Link className="button" to="/library">
          <FolderOpen aria-hidden />
          <strong>{t(welcome.library)}</strong>
          <span>{t(welcome.libraryHint)}</span>
        </Link>
        <Link className="button" to="/settings?section=access">
          <ShieldCheck aria-hidden />
          <strong>{t(welcome.access)}</strong>
          <span>{t(welcome.accessHint)}</span>
        </Link>
      </div>
    </section>
  );
}

function Entry({
  surface,
  details,
  compact,
  variant,
}: {
  surface: Surface;
  details: () => void;
  compact: boolean;
  variant?: number;
}) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const { pathname, search } = useLocation();
  const kind = typeOf(surface);
  const Icon = kinds[kind];
  const name = nameOf(surface, prefs);
  const info = surfaceInfo(surface);
  const offline = surface.availability !== "ready";
  const preview = usePreview(surface.id);
  const hidden = prefs.privateCovers || prefs.devices[surface.id]?.cover === "private";

  return (
    <article className="device" data-offline={offline}>
      {!compact &&
        (!offline && !hidden && preview ? (
          <div className="artwork saved-preview">
            <img src={preview.src} alt="" />
            <time dateTime={preview.at.toISOString()}>
              {t(strings.preview.saved, {
                date: preview.at.toLocaleString(document.documentElement.lang, {
                  month: "short",
                  day: "numeric",
                  hour: "numeric",
                  minute: "2-digit",
                }),
              })}
            </time>
          </div>
        ) : (
          <Cover kind={kind} hidden={hidden} id={surface.id} variant={variant} />
        ))}
      <div className="device-body row">
        <Icon size={22} aria-hidden />
        <div className="grow">
          <h2 className="section-label">
            <Link to={detailPath(surface.id)} state={{ from: pathname + search }}>
              {name}
            </Link>
          </h2>
          {surface.pending_agent ? (
            <small>{t(strings.guest.requested)}</small>
          ) : temporaryAndroid(surface) ? (
            <small><GuestExpiry surface={surface} /></small>
          ) : (
            info && <small>{info}</small>
          )}
        </div>
        <div className="availability">
          <span />
          {t(availability(surface))}
        </div>
        <button className="ghost icon" aria-label={t(strings.common.options, { name })} onClick={details}>
          <Ellipsis size={19} aria-hidden />
        </button>
      </div>
    </article>
  );
}

export function Devices({ live = false }: { live?: boolean }) {
  const { t } = useTranslation();
  const { inventory, common } = strings;
  const { data, error, isLoading, isFetching, refetch } = useSurfaces();
  // A settled inventory includes the empty workspace and its actions.
  // Declare it only after the document paints and React commits the controls.
  const ready = !live && !!data && !error && !data.discovery_pending;
  useEffect(() => {
    if (
      !ready ||
      typeof PerformanceObserver === "undefined" ||
      !PerformanceObserver.supportedEntryTypes.includes("paint")
    )
      return;
    if (performance.getEntriesByName("app-interactive", "mark").length) return;
    let frame = 0;
    const observer = new PerformanceObserver((list) => {
      if (!list.getEntriesByName("first-contentful-paint", "paint").length) return;
      observer.disconnect();
      frame = requestAnimationFrame(() => {
        if (!document.hidden) performance.mark("app-interactive");
      });
    });
    observer.observe({ type: "paint", buffered: true });
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  }, [ready]);
  const { compact, ...prefs } = usePreferences();
  const [selection, setSelection] = useState("");
  const [connection, setConnection] = useState<ConnectionKind | "choose">();
  const [params, setParams] = useSearchParams();
  const input = useRef<HTMLInputElement>(null);
  const search = params.get("q") ?? "";
  const [searchOpen, setSearchOpen] = useState(!!search);
  const filter = params.get("kind") ?? "all";
  const surfaces = data?.surfaces ?? [];
  // Pick alternatives before filtering so a search never changes the cover
  // on a result. Per-ID hues remain stable across refreshes and sorting.
  const variants = useMemo(() => {
    const positions = new Map<Kind, number>();
    return new Map(
      data?.surfaces.map((surface) => {
        const kind = typeOf(surface);
        const number = positions.get(kind) ?? 0;
        positions.set(kind, number + 1);
        return [surface.id, number];
      }),
    );
  }, [data?.surfaces]);
  const selected = surfaces.find((s) => s.id === selection);
  const term = search.trim().toLocaleLowerCase();
  const connected = surfaces.filter((s) => s.availability === "ready");
  const show = (live ? connected : surfaces).filter(
    (s) =>
      (filter === "all" || typeOf(s) === filter) &&
      (!term ||
        [s.id, s.name, prefs.devices[s.id]?.name, s.device?.model, surfaceInfo(s)]
          .join(" ")
          .toLocaleLowerCase()
          .includes(term)),
  );
  if (live) show.sort((a, b) => Number(a.driver === "idle") - Number(b.driver === "idle"));
  const update = (key: string, value?: string) => {
    if (value) params.set(key, value);
    else params.delete(key);
    setParams(params, { replace: true, preventScrollReset: true });
  };
  const connect: ConnectAction = (kind) => setConnection(kind ?? "choose");
  const welcome = data && !error && !data.discovery_pending && surfaces.length === 0;
  const allOffline = live && !connected.length && filter === "all" && !term;
  const showList = compact || live;
  const types: Array<Kind | "all"> = ["all", "browser", "device", "desktop", "tv", "emulator"];
  if (surfaces.some((item) => typeOf(item) === "speaker")) types.push("speaker");
  if (surfaces.some((item) => typeOf(item) === "other")) types.push("other");
  const page = live ? selectors.pages.live : selectors.pages.devices;
  return (
    <section data-testid={page}>
      {welcome ? (
        <Welcome connect={connect} browser={data.browser_available !== false} live={live} />
      ) : (
        <>
          <div className="row headline inventory-head">
            <div className="grow">
              <h1>{t(live ? inventory.live : inventory.title)}</h1>
              <p>
                {live ? (
                  t(inventory.select)
                ) : (
                  <>
                    {data && t(inventory.connected, { count: connected.length })}
                    <span className={data ? "inventory-host" : undefined}>
                      {data && " · "}
                      {t(common.host)}
                    </span>
                  </>
                )}
              </p>
            </div>
            <Link
              className="button compute-link"
              to="/settings?section=compute"
              aria-label={t(common.compute)}
            >
              <Cloud aria-hidden size={17} />
              <span>{t(common.compute)}</span>
            </Link>
            <button className="primary" data-testid={selectors.pages.connect} onClick={() => connect()}>
              <Plus size={18} aria-hidden />
              {t(common.connect)}
            </button>
          </div>
          <div className="inventory-tools">
            <div className="strip" role="group" aria-label={t(inventory.filters)}>
              {types.map((kind) => (
                <button
                  className="ghost"
                  key={kind}
                  onClick={() => update("kind", kind === "all" ? undefined : kind)}
                  aria-pressed={filter === kind}
                >
                  {t(strings.kind[kind])}
                </button>
              ))}
            </div>
            <label className="device-filter">
              <ListFilter size={17} aria-hidden />
              <select
                aria-label={t(inventory.filters)}
                value={filter}
                onChange={(event) =>
                  update("kind", event.target.value === "all" ? undefined : event.target.value)
                }
              >
                {types.map((kind) => (
                  <option key={kind} value={kind}>
                    {t(kind === "all" ? inventory.allTypes : strings.kind[kind])}
                  </option>
                ))}
              </select>
              <ChevronDown size={16} aria-hidden />
            </label>
            <div className="row inventory-actions">
              <button
                className="ghost icon"
                aria-label={t(inventory.refreshSaved)}
                title={t(inventory.refreshSaved)}
                disabled={isFetching}
                onClick={() => void refetch()}
              >
                <RefreshCw size={17} aria-hidden className={isFetching ? "spin" : ""} />
              </button>
              {!live && (
                <button
                  className="ghost icon"
                  onClick={() => updatePreferences({ compact: !compact })}
                  aria-label={t(compact ? inventory.grid : inventory.compact)}
                  title={t(compact ? inventory.grid : inventory.compact)}
                >
                  {compact ? <LayoutGrid size={18} aria-hidden /> : <List size={20} aria-hidden />}
                </button>
              )}
              <button
                className="ghost icon"
                onClick={() => {
                  if (searchOpen) update("q");
                  else requestAnimationFrame(() => input.current?.focus());
                  setSearchOpen(!searchOpen);
                }}
                title={t(common.search)}
                aria-label={t(common.search)}
                aria-expanded={searchOpen}
              >
                {searchOpen ? <X size={18} aria-hidden /> : <Search size={18} aria-hidden />}
              </button>
            </div>
          </div>
          {searchOpen && (
            <div className="search row">
              <Search size={17} aria-hidden />
              <input
                type="search"
                ref={input}
                aria-label={t(inventory.search)}
                placeholder={t(inventory.search)}
                value={search}
                onChange={(event) => update("q", event.target.value)}
              />
            </div>
          )}
          <Failure heading={t(inventory.loadError)} error={error} retry={() => void refetch()} />
          {error && data && <p className="item muted">{t(inventory.lastKnown)}</p>}
          {(isLoading || data?.discovery_pending) && <Loading>{t(inventory.discovering)}</Loading>}
          {data && (
            <div
              data-testid={selectors.pages.inventory}
              className={showList ? "device-list" : "devices-grid"}
            >
              {show.map((surface) => (
                <Entry
                  key={surface.id}
                  surface={surface}
                  variant={variants.get(surface.id)}
                  compact={showList}
                  details={() => setSelection(surface.id)}
                />
              ))}
            </div>
          )}
          {!show.length && !error && data && !data.discovery_pending && (
            <div className="blank">
              {allOffline ? <Unplug size={30} aria-hidden /> : <SearchX size={30} aria-hidden />}
              <h2>{t(allOffline ? inventory.allOffline : inventory.none)}</h2>
              {!allOffline ? (
                <button onClick={() => setParams({}, { replace: true })}>{t(inventory.reset)}</button>
              ) : (
                <Link className="button" to="/">
                  {t(strings.detail.viewAll)}
                </Link>
              )}
            </div>
          )}
          {!showList && !!show.length && (
            <div className="item">
              <small>{t(inventory.covers)}</small>
            </div>
          )}
        </>
      )}
      {connection && <Connect initial={connection} close={() => setConnection(undefined)} />}
      {selected && <DeviceDetails surface={selected} close={() => setSelection("")} />}
    </section>
  );
}

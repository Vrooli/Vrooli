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
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { SwipeActions } from "@vrooli/react-component-library/SwipeActions/1";

import { type Surface, closeSurface, detailPath, surfacesKey, useSurfaces, useComputers, temporaryAndroid } from "../api/surfaces";
import { usePreview } from "../app/previews";
import { usePreferences, updatePreferences } from "../app/preferences";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Failure, Loading } from "../components/Feedback";
import { GuestExpiry } from "./Guest";
import { availability, computerInfo, computerName, kinds, nameOf, surfaceInfo, typeOf, type Kind } from "./identity";
import { Cover } from "./Cover";
import { Ambient, PlayableHero } from "./tour/Hero";
import { Connect, type ConnectionKind } from "./Connect";
import { ComputerCard, ComputerViewer } from "./DesktopSetup";
import { computerAvailable, computerState } from "./computerState";
import { CapacityOffers } from "./Capacity";
import { DeviceDetails } from "./DeviceDetails";
import { DeviceStatus } from "./status/DeviceStatus";
import { situationFromDevice } from "./status/situation";
import "./devices.css";

type ConnectAction = (kind?: ConnectionKind) => void;

function Welcome({ connect, browser, live }: { connect: ConnectAction; browser: boolean; live: boolean }) {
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
  onClose,
  closing = false,
}: {
  surface: Surface;
  details: () => void;
  compact: boolean;
  variant?: number;
  onClose?: () => void;
  closing?: boolean;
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
  const situation = situationFromDevice(surface);
  const [swipeOpen, setSwipeOpen] = useState(false);
  const closeable = Boolean(onClose && surface.dedicated_tab);

  const card = (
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
            <small>
              <GuestExpiry surface={surface} />
            </small>
          ) : (
            info && <small>{info}</small>
          )}
        </div>
        <div className="availability">
          <span />
          {t(availability(surface))}
        </div>
        {situation && <DeviceStatus situation={situation} compact floating subject={name} />}
        {closeable && (
          <button
            className="ghost icon"
            aria-label={t(strings.inventory.closeTabAria, { name })}
            title={t(strings.inventory.closeTab)}
            disabled={closing}
            onClick={(event) => {
              event.preventDefault();
              event.stopPropagation();
              onClose?.();
            }}
          >
            <X size={18} aria-hidden />
          </button>
        )}
        <button className="ghost icon" aria-label={t(strings.common.options, { name })} onClick={details}>
          <Ellipsis size={19} aria-hidden />
        </button>
      </div>
    </article>
  );
  if (!closeable || !compact) return card;
  return (
    <SwipeActions
      testId={`device-swipe-${surface.id}`}
      actions={[{ id: "close", label: t(strings.inventory.closeTab), icon: <X size={16} aria-hidden />, tone: "destructive", onSelect: () => onClose?.() }]}
      actionLabels="hidden"
      releaseMode="rest"
      label={t(strings.inventory.swipeActionsAria, { name })}
      open={swipeOpen}
      onOpenChange={setSwipeOpen}
      disabled={closing}
    >
      {card}
    </SwipeActions>
  );
}

export function Devices({ live = false }: { live?: boolean }) {
  const { t } = useTranslation();
  const { inventory, common } = strings;
  const { data, error, isLoading, isFetching, refetch } = useSurfaces();
  const query = useQueryClient();
  const closeTab = useMutation({
    mutationFn: closeSurface,
    onSuccess: () => { void query.invalidateQueries({ queryKey: surfacesKey }); },
  });
  const roster = useComputers();
  const computers = roster.data?.computers ?? [];
  const stale = !!(roster.isError || roster.data?.unavailable);
  const refresh = () => {
    void refetch();
    void roster.refetch();
  };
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
  const location = useLocation();
  const navigate = useNavigate();
  const missing = (location.state as { missingComputer?: "unknown" | "unchecked" | "noScreen" } | null)?.missingComputer;
  const input = useRef<HTMLInputElement>(null);
  const search = params.get("q") ?? "";
  const [searchOpen, setSearchOpen] = useState(!!search);
  const kind = params.get("kind") as Kind;
  const filter = Object.prototype.hasOwnProperty.call(kinds, kind) ? kind : "all";
  const chrome = params.get("connect") === "chrome";
  // The durable workspace browser profile is shown only while a browser is
  // actually running. Opening a fresh one lives under Connect → Browser.
  const surfaces = (data?.surfaces ?? []).filter(
    (surface) => !(surface.kind === "browser" && surface.is_default && surface.availability !== "ready"),
  );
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
  const online = stale ? [] : computers.filter((computer) => computerAvailable(computerState(computer)));
  const visibleComputers = (live ? online : computers).filter(
    (computer) =>
      (filter === "all" || filter === "desktop") &&
      (!term ||
        [computerName(computer), computerInfo(computer), t(strings.kind.desktop)]
          .join(" ")
          .toLocaleLowerCase()
          .includes(term)),
  );
  const selectedComputerID = params.get("computer");
  const computer = computers.find((machine) => machine.id === selectedComputerID);
  const computerView = computer ? computerState(computer, stale) : undefined;
  const rosterSettled = !roster.isLoading && (!!roster.data || roster.isError);
  const computerSelectionLost =
    !!selectedComputerID && rosterSettled && (!computer || computerView === "unknown");
  const viewableComputer = computer && !computerSelectionLost ? computer : undefined;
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
  const visibleReady =
    show.filter((surface) => surface.availability === "ready").length +
    visibleComputers.filter((computer) => computerAvailable(computerState(computer, stale))).length;
  if (live) show.sort((a, b) => Number(a.driver === "idle") - Number(b.driver === "idle"));
  const update = (key: string, value?: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    navigate(`?${next.toString()}${location.hash}`, { replace: true, preventScrollReset: true });
  };
  useEffect(() => {
    if (!computerSelectionLost) return;
    const next = new URLSearchParams(params);
    next.delete("computer");
    setParams(next, { replace: true, preventScrollReset: true });
  }, [computerSelectionLost, params, setParams]);
  const connect: ConnectAction = (kind) => setConnection(kind ?? "choose");
  const welcome =
    data &&
    !error &&
    !data.discovery_pending &&
    !roster.isLoading &&
    !surfaces.length &&
    !computers.length &&
    filter === "all" &&
    !term;
  const hasResults = !!(visibleComputers.length || show.length);
  const allOffline = live && !connected.length && !online.length && filter === "all" && !term;
  const showList = compact || live;
  const types: Array<Kind | "all"> = ["all", "browser", "device", "desktop", "tv", "emulator"];
  if (surfaces.some((item) => typeOf(item) === "speaker")) types.push("speaker");
  if (surfaces.some((item) => typeOf(item) === "other")) types.push("other");
  const page = live ? selectors.pages.live : selectors.pages.devices;
  if ((isLoading && !data && !error) || (roster.isLoading && !surfaces.length && !error)) {
    return (
      <section data-testid={page}>
        <Loading>{t(inventory.discovering)}</Loading>
      </section>
    );
  }
  return (
    <section data-testid={page}>
      {missing && (
        <p className="item" role="status">
          {t(
            missing === "unknown"
              ? strings.computers.unknown_id
              : missing === "noScreen"
                ? strings.computers.no_screen
                : strings.computers.rosterError,
          )}
        </p>
      )}
      {welcome ? (
        <Welcome connect={connect} browser={data.browser_available !== false} live={live} />
      ) : (
        <>
          <div className="row headline inventory-head">
            <div className="grow">
              <h1>{t(live ? inventory.live : inventory.title)}</h1>
              <p>{live ? t(inventory.select) : data && t(inventory.connected, { count: visibleReady })}</p>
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
                disabled={isFetching || roster.isFetching}
                onClick={refresh}
              >
                <RefreshCw size={17} aria-hidden className={isFetching || roster.isFetching ? "spin" : ""} />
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
          <Failure error={closeTab.error} />
          {error && data && <p className="item muted">{t(inventory.lastKnown)}</p>}
          {stale && (computers.length > 0 || filter === "desktop") && (
            <div className="row item">
              <small className="grow">{t(strings.computers.rosterError)}</small>
              <button className="ghost" onClick={refresh}>
                {t(strings.common.refresh)}
              </button>
            </div>
          )}
          {(isLoading || data?.discovery_pending || (roster.isLoading && !show.length)) && (
            <Loading>{t(inventory.discovering)}</Loading>
          )}
          {data && (
            <div
              data-testid={selectors.pages.inventory}
              className={showList ? "device-list" : "devices-grid"}
            >
              {visibleComputers.map((machine, i) => (
                <ComputerCard
                  key={machine.id}
                  computer={machine}
                  variant={i}
                  compact={showList}
                  stale={stale}
                />
              ))}
              {show.map((surface) => (
                <Entry
                  key={surface.id}
                  surface={surface}
                  variant={variants.get(surface.id)}
                  compact={showList}
                  details={() => setSelection(surface.id)}
                  onClose={surface.dedicated_tab ? () => closeTab.mutate(surface.id) : undefined}
                  closing={closeTab.isPending && closeTab.variables === surface.id}
                />
              ))}
            </div>
          )}
          {!hasResults && !roster.isLoading && !error && data && !data.discovery_pending && (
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
          {!showList && hasResults && (
            <div className="item">
              <small>{t(inventory.covers)}</small>
            </div>
          )}
        </>
      )}
      {viewableComputer && (
        <ComputerViewer
          key={viewableComputer.id}
          origin={roster.data?.origin}
          node={viewableComputer.id}
          computer={viewableComputer}
          state={computerView}
          close={() => {
            update("computer");
            void roster.refetch();
          }}
        />
      )}
      {!live && !term && !welcome && <CapacityOffers kind={filter} />}
      {(chrome || connection) && (
        <Connect
          initial={connection ?? "browser"}
          chrome={chrome}
          close={() => {
            setConnection(undefined);
            if (chrome) update("connect");
          }}
        />
      )}
      {selected && <DeviceDetails surface={selected} close={() => setSelection("")} />}
    </section>
  );
}

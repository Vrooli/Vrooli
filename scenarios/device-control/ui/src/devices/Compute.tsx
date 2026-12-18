import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, ChevronRight, Cloud, Globe, Layers, Radio, Server, Settings2 } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";

import { checkPrice, useCompute, type Estimate, type Offer, type Rental } from "../api/compute";
import { scenarioOrigin } from "../api/scenarioOrigin";
import { useSurfaces } from "../api/surfaces";
import { useOperatorGeneration } from "../app/operator";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { BrowserbaseSettings } from "../pages/BrowserbaseSettings";
import { Connect } from "./Connect";
import { browserUnavailable } from "./identity";
import "./capacity.css";

const copy = strings.capacity;
const sections = [
  ["browserbase", Cloud, copy.cloudBrowser],
  ["checks", Server, copy.checks],
  ["servers", Settings2, copy.servers],
] as const;

type Mode = "browser" | "emulator" | "browserbase";

export function Compute() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const [connect, setConnect] = useState<Mode>();
  const inventory = useSurfaces();
  const compute = useCompute(true);
  const { data } = inventory;
  const manager = scenarioOrigin(compute.data?.manager_url, "compute-manager");
  const selection = params.get("use");
  const current = sections.find(([key]) => key === selection)?.[0] ?? "browserbase";
  const ready = data?.surfaces.filter((item) => item.availability === "ready") ?? [];
  const browsers = ready.filter(
    (item) => item.kind === "browser" && item.provider !== "browserbase" && item.provider !== "chrome",
  ).length;
  const emulators = ready.filter((item) => item.kind === "emulator").length;
  const guest = data?.android_guest;
  const hosted = current === "browserbase";
  const rentals = compute.data?.rentals;
  return (
    <div className="capacity-manage">
      <nav className="capacity-choices" aria-label={t(copy.options)}>
        <h2>{t(copy.options)}</h2>
        {sections.map(([id, Icon, title]) => (
          <button
            key={id}
            type="button"
            aria-pressed={current === id}
            onClick={() => setParams({ section: "compute", use: id })}
          >
            <Icon size={20} aria-hidden />
            <span>{t(title)}</span>
            {id === "servers" && !!rentals?.length && <b>{rentals.length}</b>}
          </button>
        ))}
      </nav>
      {hosted ? (
        data ? (
          <BrowserbaseSettings inventory={data} connect={() => setConnect("browserbase")} />
        ) : inventory.isLoading ? (
          <Loading />
        ) : null
      ) : (
        <section className="panel stack capacity-detail">
          <div className="row wrap">
            <h2 className="grow">{t(current === "checks" ? copy.checkHost : copy.servers)}</h2>
            <button
              type="button"
              className="ghost"
              onClick={() => void compute.refetch()}
              disabled={compute.isFetching}
            >
              {t(strings.common.refresh)}
            </button>
          </div>
          {compute.isLoading ? (
            <Loading />
          ) : (
            <>
              {(!compute.data?.online || compute.isError || !manager) && (
                <p role="status">{t(copy.offline)}</p>
              )}
              {manager &&
                compute.data &&
                !compute.isError &&
                (current === "servers" ? (
                  <Rentals manager={manager} items={rentals} />
                ) : (
                  compute.data.online && (
                    <WebsiteChecks
                      manager={manager}
                      offers={compute.data.offers}
                      initial={params.get("host")}
                      canQuote={!!compute.data.can_quote}
                    />
                  )
                ))}
              {manager && (
                <div className="row wrap capacity-links">
                  <Out to={new URL(current === "servers" ? "/adopt" : "/setup", manager)}>
                    {t(current === "servers" ? copy.adopt : copy.providerSetup)}
                  </Out>
                  <Out to={manager}>{t(copy.manager)}</Out>
                </div>
              )}
            </>
          )}
        </section>
      )}
      <section className="panel capacity-local">
        <div>
          <h2>{t(copy.local)}</h2>
          <small>{t(copy.localCost)}</small>
        </div>
        <Failure error={inventory.error} retry={() => void inventory.refetch()} />
        {inventory.isLoading && <Loading />}
        {data && (
          <>
            <button
              type="button"
              disabled={data.browser_available === false}
              onClick={() => setConnect("browser")}
            >
              <Globe aria-hidden size={20} />
              <span>
                <strong>{t(copy.localBrowser)}</strong>
                <small>
                  {data.browser_available === false
                    ? t(browserUnavailable(data))
                    : browsers
                      ? t(strings.settings.active, { count: browsers })
                      : t(copy.start)}
                </small>
              </span>
              <ChevronRight aria-hidden size={16} />
            </button>
            <button type="button" onClick={() => setConnect("emulator")}>
              <Layers aria-hidden size={20} />
              <span>
                <strong>{t(copy.localAndroid)}</strong>
                <small>
                  {emulators
                    ? t(strings.settings.active, { count: emulators })
                    : t(guest?.available ? copy.start : copy.saved)}
                </small>
              </span>
              <ChevronRight aria-hidden size={16} />
            </button>
            {guest?.available && !!guest.max_duration_seconds && !!guest.idle_timeout_seconds && (
              <small>
                {t(copy.guestLimit, {
                  max: guest.max_duration_seconds / 60,
                  idle: guest.idle_timeout_seconds / 60,
                })}
              </small>
            )}
            <Link className="button ghost" to="/settings?section=connections">
              <Radio size={17} aria-hidden />
              {t(copy.runs)}
            </Link>
          </>
        )}
      </section>
      {connect && (
        <Connect
          initial={connect === "browserbase" ? "browser" : connect}
          initialProvider={connect === "browserbase" ? "browserbase" : "managed"}
          close={() => setConnect(undefined)}
        />
      )}
    </div>
  );
}

function Out({ to, children, primary }: { to: URL; children: string; primary?: boolean }) {
  return (
    <a
      className={"button " + (primary ? "primary" : "ghost")}
      href={to.href}
      target="_blank"
      rel="noopener noreferrer"
    >
      {children}
      <ArrowUpRight size={17} aria-hidden />
    </a>
  );
}

function WebsiteChecks({
  manager,
  offers,
  initial,
  canQuote,
}: {
  manager: URL;
  offers: Offer[];
  initial: string | null;
  canQuote: boolean;
}) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState(initial);
  const [region, setRegion] = useState("");
  const key = (offer: Offer) => offer.provider + "/" + offer.size;
  const offer = offers.find((item) => key(item) === choice) ?? offers[0];
  if (!offer) return <p>{t(copy.none)}</p>;
  const selected = offer.regions.includes(region) ? region : offer.regions[0];
  const review = offer.review_path.startsWith("/request#job?") && new URL(offer.review_path, manager);
  return (
    <>
      <p>{t(copy.checksHint)}</p>
      {offers.length > 1 && (
        <label className="field">
          {t(copy.chooseServer)}
          <select value={key(offer)} onChange={(event) => setChoice(event.currentTarget.value)}>
            {offers.map((item) => (
              <option key={key(item)} value={key(item)}>
                {item.name} {item.label}
              </option>
            ))}
          </select>
        </label>
      )}
      <div className="capacity-spec">
        <Server aria-hidden size={24} />
        <div>
          <h3>
            <bdi>
              {offer.name} {offer.label}
            </bdi>
          </h3>
          <small>{t(copy.checksSpecs, { cores: offer.cpus, memory: offer.memory_gb })}</small>
        </div>
        <dl>
          <div>
            <dt>{t(copy.slots)}</dt>
            <dd>{offer.slots}</dd>
          </div>
          <div>
            <dt>{t(copy.duration)}</dt>
            <dd>{t(copy.seconds, { seconds: offer.seconds })}</dd>
          </div>
          <div>
            <dt>{t(copy.lease)}</dt>
            <dd>{t(copy.minutes, { minutes: offer.lease_seconds / 60 })}</dd>
          </div>
        </dl>
      </div>
      {canQuote && selected && (
        <>
          <label className="field">
            {t(copy.region)}
            <select value={selected} onChange={(event) => setRegion(event.currentTarget.value)}>
              {offer.regions.map((id) => (
                <option key={id}>{id}</option>
              ))}
            </select>
          </label>
          <Price key={key(offer) + selected} offer={offer} region={selected} />
        </>
      )}
      <div className="stack tight">
        <p>{t(copy.managerHelp)}</p>
        {review && (
          <Out to={review} primary>
            {t(copy.managerReview)}
          </Out>
        )}
        <small>{t(copy.stop)}</small>
      </div>
    </>
  );
}

function money(minor: number, currency: string, locale: string) {
  return (minor / 100).toLocaleString(locale, {
    style: "currency",
    currency,
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function Monthly({ value }: { value: Estimate }) {
  const { t, i18n } = useTranslation();
  return (
    <div className="capacity-monthly">
      <small>{t(copy.estimate)}</small>
      <strong>
        <bdi>{money(value.monthly_minor, value.currency, i18n.language)}</bdi>
      </strong>
      <small>{t(value.tax === "pre-tax" ? copy.preTax : copy.withTax)}</small>
    </div>
  );
}

function Price({ offer, region }: { offer: Offer; region: string }) {
  const { t, i18n } = useTranslation();
  const generation = useOperatorGeneration();
  const query = useQuery({
    queryKey: ["compute-price", generation, offer.provider, offer.size, region],
    queryFn: ({ signal }) => checkPrice(offer, region, signal),
    enabled: false,
    gcTime: 0,
    retry: false,
  });
  const [now, setNow] = useState(Date.now);
  const price = query.data;
  const expiry = price?.expires ? Date.parse(price.expires) : 0;
  useEffect(() => {
    if (!expiry || expiry <= now) return;
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(Math.max(0, expiry - Date.now()), 2147483647),
    );
    return () => window.clearTimeout(timer);
  }, [expiry, now]);
  return (
    <div className="stack tight" aria-live="polite">
      <button type="button" disabled={query.isFetching} onClick={() => void query.refetch()}>
        {t(query.isFetching ? strings.common.loading : copy.checkPrice)}
      </button>
      {!query.isFetching &&
        query.isFetched &&
        (query.isError || !price?.estimate ? (
          <p>{t(copy.noPrice)}</p>
        ) : expiry <= now ? (
          <p>{t(copy.expired)}</p>
        ) : (
          <div className="capacity-quote stack tight">
            <Monthly value={price.estimate} />
            {price.cap_minor != null && (
              <p>
                {t(copy.cap)} <bdi>{money(price.cap_minor, price.estimate.currency, i18n.language)}</bdi>
              </p>
            )}
            <strong>{t(!price.within_cap ? copy.high : price.ready ? copy.ready : copy.blocked)}</strong>
            <small>{t(copy.valid, { time: new Date(expiry).toLocaleTimeString(i18n.language) })}</small>
            <small>{t(copy.selectAgain, { size: offer.label, region })}</small>
          </div>
        ))}
    </div>
  );
}

function Rentals({ manager, items }: { manager: URL; items?: Rental[] }) {
  const { t, i18n } = useTranslation();
  const date = (time: string) =>
    new Date(time).toLocaleString(i18n.language, { dateStyle: "medium", timeStyle: "short" });
  return (
    <>
      <p>{t(!items ? copy.terms : !items.length ? copy.empty : copy.stop)}</p>
      {items?.map((item) => (
        <article key={item.id} className="capacity-rental">
          <div>
            <h3>
              <bdi>{[item.provider, item.size, item.region].filter(Boolean).join(" · ")}</bdi>
            </h3>
            <p>
              {t(
                item.state === "running"
                  ? copy.running
                  : item.state === "draining"
                    ? copy.stopping
                    : item.state === "creating" || item.state === "requested"
                      ? copy.starting
                      : copy.uncertain,
              )}
            </p>
            {item.cleanup && <small>{t(copy.cleanup, { time: date(item.cleanup) })}</small>}
          </div>
          {item.estimate && (
            <div>
              <Monthly value={item.estimate} />
              <small>{t(copy.recorded, { time: date(item.estimate.observed) })}</small>
            </div>
          )}
          <Out to={new URL("/instances/" + encodeURIComponent(item.id), manager)}>{t(copy.manage)}</Out>
        </article>
      ))}
      <Out to={new URL("/request", manager)} primary>
        {t(copy.rent)}
      </Out>
    </>
  );
}

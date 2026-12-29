import { useState } from "react";
import {
  recordedDeployment,
  buildComparison,
  historyServer,
  useWebsiteRelease,
} from "./websiteRelease";
import { useSearchParams } from "react-router-dom";
import {
  ArrowRight,
  ChevronRight,
  Cloud,
  Construction,
  Fingerprint,
  RefreshCw,
  Store,
} from "lucide-react";
import { Agent } from "./Agent";
import { Folio } from "./Folio";
import { Retry, Waiting } from "./feedback";
import {
  landingApp,
  preferredSite,
  rememberSite,
  useWebsite,
  useWebsiteConnection,
  type WebsiteStatus,
} from "./websiteStatus";
import { SiteAccess, SiteSetup } from "./WebsiteAccess";
import { PublicMode, CustomerChecks } from "./WebsiteCustomer";
import "./cloud.css";
import "./website.css";

function Health({
  status,
  comparison,
}: {
  status: WebsiteStatus;
  comparison?: string;
}) {
  const code = (value: number) =>
    value ? "HTTP " + String(value) : "No response";
  return (
    <>
      <p>Homepage · {code(status.homepage)}</p>
      {(
        [
          ["UI", status.ui],
          ["API", status.api],
        ] as const
      ).map(([name, h]) => (
        <p key={name}>
          {name} · {code(h.http)} ·{" "}
          {h.ready ? "Ready" : "Readiness unconfirmed"}
          {h.build && " · " + h.build.slice(0, 7)}
        </p>
      ))}
      <p>
        {status.ui.build && status.api.build && !status.build
          ? "UI and API builds differ"
          : comparison || "Release freshness unverified"}
      </p>
      {status.live && (
        <a
          className="b"
          href={"https://" + status.domain}
          target="_blank"
          rel="noopener noreferrer"
        >
          Visit website
        </a>
      )}
    </>
  );
}

export function Website({ back }: { back: () => void }) {
  const [params, navigate] = useSearchParams();
  const view = params.get("view") || "site";
  const [domain, selectDomain] = useState(preferredSite);
  const [first, setFirst] = useState(false);
  const [issues, ask] = useState<string[]>([]);
  const observation = useWebsite(domain);
  const { inventory, failed, production, preview, connected } =
    useWebsiteConnection(domain);
  const status = observation.data;
  const server = connected ? historyServer(production) : undefined;
  const comparison = useWebsiteRelease(domain, server);
  const build = observation.error ? undefined : buildComparison(status);
  const release = comparison.isSuccess && server ? comparison.data : undefined;
  function show(next: string) {
    navigate({ page: "website", view: next });
  }
  function overview() {
    show("site");
  }
  function refresh() {
    void observation.refetch();
    void inventory.refetch();
    if (server) void comparison.refetch();
  }
  if (issues.length)
    return (
      <Agent
        app={landingApp}
        subject={view === "staging" ? "staging." + domain : domain}
        issues={issues}
        back={() => ask([])}
        done={() => {
          ask([]);
          refresh();
        }}
      />
    );
  if (view === "setup")
    return (
      <SiteSetup
        back={overview}
        choose={(host, isNew) => {
          setFirst(isNew);
          selectDomain(host);
          if (!isNew) rememberSite(host);
          show("access");
        }}
      />
    );
  if (view === "access" || view === "staging")
    return (
      <SiteAccess
        key={view + domain}
        domain={domain}
        staging={view === "staging"}
        first={first}
        choices={view === "staging" ? preview : production}
        busy={inventory.isFetching}
        failed={failed}
        refresh={refresh}
        ask={ask}
        back={overview}
      />
    );
  if (view === "checks")
    return (
      <CustomerChecks
        domain={domain}
        observation={observation}
        overview={overview}
        ask={ask}
      />
    );
  if (view === "mode")
    return (
      <PublicMode
        domain={domain}
        observation={observation}
        overview={overview}
        show={show}
      />
    );
  const busy = inventory.isPending;
  const date =
    status &&
    new Date(status.checked_at).toLocaleString(undefined, {
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
    });
  const shortcuts = [
    [Store, "Public mode", status?.mode || "Unknown", "mode"],
    [
      Fingerprint,
      "Customer checks",
      "Downloads, sign-in and payments unverified",
      "checks",
    ],
    [
      Construction,
      "Staging",
      failed
        ? "Check preview access"
        : preview.length
          ? "Preview server registered"
          : busy
            ? "Checking servers…"
            : "Set up a private preview",
      "staging",
    ],
  ] as const;
  return (
    <Folio
      page="site"
      title={domain}
      sub="Landing Page Business Suite"
      back={back}
      stub={
        <button
          className="stub"
          disabled={observation.isFetching}
          onClick={refresh}
          aria-label="Refresh website status"
        >
          <span>
            {status?.live && !observation.error && <i />}
            {observation.isFetching
              ? "Checking…"
              : status?.live && !observation.error
                ? "Live"
                : "Unverified"}
          </span>
          <small>{date}</small>
          <RefreshCw size={17} />
        </button>
      }
    >
      <div className="lead">
        <div className="sign">
          <Cloud size={27} />
        </div>
        <div>
          <h2>
            {failed
              ? "Server check failed"
              : busy
                ? "Checking server"
                : connected
                  ? release
                    ? release.matches === undefined
                      ? "Deployment recorded"
                      : release.matches
                        ? "Source matches"
                        : "Source changed"
                    : "Server found"
                  : "Connect your server"}
          </h2>
          <p>
            {failed
              ? "Cloud inventory unavailable. "
              : busy
                ? "Looking up deployments. "
                : connected
                  ? release
                    ? release.label
                    : status?.build && !observation.error
                      ? "Serving build " + status.build.slice(0, 7)
                      : "Release freshness unverified"
                  : (status?.live ? "The site is online. " : "") +
                    "Connect to see release history and publish updates."}
            {failed &&
              status?.live &&
              !observation.error &&
              "Your site is still live."}
          </p>
          {build && <p>{build}</p>}
          <button
            className="b pri"
            disabled={busy || inventory.isFetching}
            onClick={() => (failed ? refresh() : show("access"))}
          >
            {failed
              ? "Retry access"
              : connected
                ? "Prepare update"
                : "Connect server"}
            <ArrowRight size={18} />
          </button>
          {failed && (
            <button className="b txt" onClick={() => show("access")}>
              Get help
            </button>
          )}
        </div>
      </div>
      {observation.error ? (
        <Retry
          title="Website check failed"
          error={observation.error}
          retry={refresh}
        />
      ) : observation.isPending ? (
        <Waiting>Checking the homepage…</Waiting>
      ) : !status?.live ? (
        <p role="alert">
          Homepage unavailable. Check the address or try again.
        </p>
      ) : null}
      {shortcuts.map(([Icon, label, info, key]) => (
        <button key={key} className="shortcut" onClick={() => show(key)}>
          <span className={"sign " + key}>
            <Icon size={24} />
          </span>
          <span>
            <b>{label}</b>
            <small>{info}</small>
          </span>
          <ChevronRight size={20} />
        </button>
      ))}
      <details>
        <summary>Health and release details</summary>
        {status && <Health status={status} comparison={release?.label} />}
        {build && <p>Local build · {status?.local_build?.slice(0, 7)}</p>}
        {release && <p>{release.details}</p>}
        {server && comparison.isError && (
          <>
            {recordedDeployment(server) && <p>{recordedDeployment(server)}</p>}
            <p>Signed deployment history unavailable for this server.</p>
          </>
        )}
        {production.length > 1 && !failed && (
          <p>Choose a server under Prepare update to check its history.</p>
        )}
        <button className="b" onClick={() => show("setup")}>
          Connect another site
        </button>
        {failed && (
          <button className="b" onClick={() => show("access")}>
            Server setup
          </button>
        )}
      </details>
    </Folio>
  );
}

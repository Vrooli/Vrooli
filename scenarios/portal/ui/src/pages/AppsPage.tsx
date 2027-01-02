import { useQuery } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Availability, Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { ApplicationState, canOpenInPortal, canReview, getPlan, listApplications, needsGet, type Application } from "../api/applications";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";

const SCENARIO_ID = /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/;

const STATE_WORDS = {
  [ApplicationState.UNSPECIFIED]: strings.applications.stateUnknown,
  [ApplicationState.ON]: strings.applications.stateOn,
  [ApplicationState.STARTING]: strings.applications.stateStarting,
  [ApplicationState.ASLEEP]: strings.applications.stateAsleep,
  [ApplicationState.STOPPED]: strings.applications.stateStopped,
  [ApplicationState.TROUBLE]: strings.applications.stateTrouble,
  [ApplicationState.PUT_AWAY]: strings.applications.statePutAway,
  [ApplicationState.NOT_HERE]: strings.applications.stateNotHere,
};

/** How well an app fits the words searched for; smaller is better. */
function fit(application: Application, words: string): number {
  const label = application.label.toLocaleLowerCase();
  if (label.startsWith(words)) return 0;
  if (label.split(/\s+/).some((word) => word.startsWith(words))) return 1;
  if (label.includes(words)) return 2;
  if (application.scenario.includes(words)) return 3;
  return application.description.toLocaleLowerCase().includes(words) ? 4 : Infinity;
}

function bestFirst(applications: Application[], words: string): Application[] {
  return applications
    .map((application) => ({ application, rank: fit(application, words) }))
    .filter(({ rank }) => rank !== Infinity)
    .sort((a, b) => a.rank - b.rank || a.application.label.localeCompare(b.application.label))
    .map(({ application }) => application);
}

/**
 * The app library, the same list Vrooli Onboarding shows. Opening an app routes
 * to `/apps/:scenario`, which wakes it when it sleeps and embeds its real UI.
 * Portal adds nothing itself: Get leads to the ready plan in Onboarding, where
 * the person says yes.
 */
export function AppsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [search, setSearch] = useState("");
  const query = useQuery({
    queryKey: ["application-library"],
    queryFn: ({ signal }) => listApplications(signal),
    retry: false,
    staleTime: 15_000,
    // A person comes back from saying yes, or an app is still starting.
    refetchOnMount: "always",
    refetchOnWindowFocus: "always",
    refetchInterval: (current) => current.state.data?.applications.some((item) => item.state === ApplicationState.STARTING) ? 3_000 : false,
  });
  // Portal is not an application target, and invalid identities never render.
  const applications = useMemo(
    () => (query.data?.applications ?? []).filter((application) => application.scenario !== "portal" && SCENARIO_ID.test(application.scenario)),
    [query.data],
  );
  const normalized = search.trim().toLocaleLowerCase();
  // The list is in Portal's order from its API; only a search has its own, the
  // best fit first, whether the app is here or not.
  const visible = normalized ? bestFirst(applications, normalized) : applications;

  // Voice and direct links arrive with the app to get. It is shown, never got.
  const asked = params.get("get");
  useEffect(() => {
    if (!asked || !query.data) return;
    const application = applications.find((item) => item.scenario === asked);
    setParams({}, { replace: true });
    if (application && needsGet(application)) setSearch(application.label);
  }, [asked, query.data, applications, setParams]);

  const get = useGet(query.refetch);
  const site = query.data?.site;
  const partial = Boolean(query.data?.unreadable || site?.refusedReason || (site?.desktop && !site.fresh));

  return (
    <section data-testid={selectors.pages.apps} aria-labelledby="apps-heading" className="apps-page">
      <header className="mb-3">
        <h1 id="apps-heading" className="text-2xl font-semibold">{t(strings.applications.title)}</h1>
        <p className="mt-1 text-app-muted-foreground">{t(strings.applications.description)}</p>
      </header>
      <label className="block text-sm font-medium">
        <span className="sr-only">{t(strings.applications.search)}</span>
        <Input
          type="search"
          data-testid={selectors.apps.search}
          value={search}
          placeholder={applications.length ? t(strings.applications.searchCount, { count: applications.length }) : t(strings.applications.search)}
          onChange={(event) => setSearch(event.target.value)}
          className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3 py-2 text-app-foreground"
        />
      </label>
      {query.isPending && <p role="status" className="mt-3">{t(strings.applications.loading)}</p>}
      {query.isError && (
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <p role="alert">{t(query.data ? strings.applications.staleList : strings.applications.loadFailed)}</p>
          <Button type="button" size="sm" data-testid={selectors.apps.retry} disabled={query.isFetching} onClick={() => { void query.refetch(); }}>{t(strings.applications.retry)}</Button>
        </div>
      )}
      {partial && !query.isError && <p role="status" className="mt-3">{site?.refusedReason || t(strings.applications.incomplete)}</p>}
      {!partial && !query.isPending && !query.isError && applications.length === 0 && <p role="status" className="mt-3">{t(strings.applications.empty)}</p>}
      {!query.isPending && applications.length > 0 && visible.length === 0 && <p role="status" className="mt-3">{t(strings.applications.noMatches)}</p>}
      <ul data-testid={selectors.apps.list} className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {visible.map((application) => (
          <AppCard
            key={application.scenario}
            application={application}
            stale={query.isError}
            getting={get.scenario === application.scenario && !get.failed}
            refusal={get.scenario === application.scenario && get.failed ? get.blocker || t(strings.applications.getNoPage) : ""}
            onOpen={() => navigate(`/apps/${encodeURIComponent(application.scenario)}`)}
            onGet={() => get.start(application.scenario)}
          />
        ))}
      </ul>
    </section>
  );
}

const IDLE = { scenario: "", failed: false, blocker: "" };

/** One press of Get: find the ready plan and go there. Coming back with the
 * browser's own Back shows the list as it is now. */
function useGet(refresh: () => unknown) {
  const [state, setState] = useState(IDLE);
  const running = useRef<AbortController>();
  useEffect(() => {
    // A page restored from the back/forward cache still shows the old press.
    const restored = (event: PageTransitionEvent) => {
      if (!event.persisted) return;
      setState(IDLE);
      void refresh();
    };
    window.addEventListener("pageshow", restored);
    return () => {
      window.removeEventListener("pageshow", restored);
      running.current?.abort();
    };
  }, [refresh]);
  const start = (scenario: string) => {
    running.current?.abort();
    const controller = new AbortController();
    running.current = controller;
    setState({ ...IDLE, scenario });
    getPlan(scenario, controller.signal).then(
      (plan) => {
        if (controller.signal.aborted) return;
        if ("url" in plan) window.location.assign(plan.url);
        else setState({ scenario, failed: true, blocker: plan.blocker });
      },
      () => { if (!controller.signal.aborted) setState({ ...IDLE, scenario, failed: true }); },
    );
  };
  return { ...state, start };
}

function useStateLine(application: Application) {
  const { t } = useTranslation();
  if (application.state === ApplicationState.NOT_HERE && application.eligibility?.included) return t(strings.applications.included);
  if (application.state === ApplicationState.NOT_HERE && application.fromSite) return t(strings.applications.stateFromSite);
  const state = t(STATE_WORDS[application.state]);
  if (application.state !== ApplicationState.ON || application.memoryBytes === undefined) return state;
  const megabytes = Number(application.memoryBytes) / 1_048_576;
  const [value, unit] = megabytes < 1024 ? [megabytes, "megabyte"] : [megabytes / 1024, "gigabyte"];
  const memory = formatNumber(value, { style: "unit", unit, maximumFractionDigits: unit === "gigabyte" ? 1 : 0 });
  return t(strings.applications.stateMemory, { state, memory });
}

function AppCard({ application, stale, getting, refusal, onOpen, onGet }: {
  stale: boolean;
  application: Application;
  getting: boolean;
  refusal: string;
  onOpen: () => void;
  onGet: () => void;
}) {
  const { t } = useTranslation();
  const scenario = application.scenario;
  const stateLine = useStateLine(application);
  const check = application.eligibility;
  const mode = application.mode === Mode.ALWAYS_ON ? t(strings.applications.always) : application.mode === Mode.WHEN_NEEDED ? t(strings.applications.whenNeeded) : "";
  const allowed = needsGet(application) ? canReview(application) : canOpenInPortal(application);
  const reason = check?.reason || application.needsYou;
  return (
    <li data-testid={selectors.apps.card({ scenario })} className="flex min-w-0 flex-wrap items-center gap-3 rounded-lg border border-app-border bg-app-card p-3">
      {application.iconPath ? <img src={application.iconPath} alt="" loading="lazy" className="h-10 w-10 rounded object-cover" /> : null}
      <div className="min-w-0 flex-1">
        <h2 className="truncate font-medium">{application.label || scenario}</h2>
        {application.description && <p className="text-xs text-app-muted-foreground">{application.description}</p>}
        <p className="text-xs text-app-muted-foreground">{[stateLine, mode].filter(Boolean).join(" · ")}</p>
        {reason && <p className="mt-1 break-words text-sm font-medium">{check?.reason || t(strings.applications.needsYou, { what: reason })}</p>}
        {!allowed && !reason && <p className="mt-1 text-sm">{t(check?.state === Availability.READY && check.requiresDesktopWindow ? strings.applications.desktopOnly : strings.applications.unavailable)}</p>}
      </div>
      {allowed && (needsGet(application)
        ? <Button type="button" size="sm" variant="secondary" className="!border-app-primary !bg-transparent !text-app-primary" aria-busy={getting} disabled={stale || getting} data-testid={selectors.apps.get({ scenario })} onClick={onGet}>{t(getting ? strings.applications.opening : check?.state === Availability.NEEDS_CHECK ? strings.applications.check : strings.applications.get)}</Button>
        : <Button type="button" size="sm" disabled={stale} data-testid={selectors.apps.open({ scenario })} onClick={onOpen}>{t(strings.applications.open)}</Button>)}
      {refusal && <p role="alert" className="w-full break-words text-sm">{refusal}</p>}
    </li>
  );
}

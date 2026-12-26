import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { useMemo, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { listApplications, startApplication, isApplicationStopped, ApplicationStartAuthenticationError, type Application } from "../api/applications";
import { useChatAccess } from "../features/chat/ChatAccount";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const SCENARIO_ID = /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/;

/**
 * Application discovery surface. Lists the scenarios the control plane reports,
 * lets a running one be opened in the viewer, and starts a stopped one through
 * the operator-authorized lifecycle owner. Opening a card routes to
 * `/apps/:scenario`, which resolves and embeds the real owner UI.
 */
export function AppsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const access = useChatAccess();
  const [search, setSearch] = useState("");
  const [starting, setStarting] = useState("");
  const [error, setError] = useState<{ scenario: string; message: string } | null>(null);
  const query = useQuery({
    queryKey: ["application-library"],
    queryFn: ({ signal }) => listApplications(signal),
    retry: false,
    staleTime: 15_000,
  });
  // Portal is not an application target, and invalid identities never render.
  const applications = useMemo(
    () => (query.data?.applications ?? []).filter((application) => application.scenario !== "portal" && SCENARIO_ID.test(application.scenario)),
    [query.data],
  );
  const normalized = search.trim().toLocaleLowerCase();
  const visible = normalized
    ? applications.filter((application) => [application.label, application.scenario, application.description].some((value) => (value ?? "").toLocaleLowerCase().includes(normalized)))
    : applications;
  const runtimeLabel = (state: string) => t(isApplicationStopped(state) ? strings.applications.stopped : state === "running" ? strings.applications.running : strings.applications.unknown);

  const start = async (application: Application) => {
    if (!access?.account || access.account.expires <= Date.now()) {
      setError({ scenario: application.scenario, message: t(strings.applications.startRequiresAccount) });
      return;
    }
    setStarting(application.scenario);
    setError(null);
    try {
      await startApplication(application.scenario, access);
      await query.refetch();
      navigate(`/apps/${encodeURIComponent(application.scenario)}`);
    } catch (cause) {
      setError({
        scenario: application.scenario,
        message: cause instanceof ApplicationStartAuthenticationError ? t(strings.applications.startRequiresAccount) : t(strings.applications.startFailed),
      });
    } finally {
      setStarting("");
    }
  };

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
          placeholder={t(strings.applications.search)}
          onChange={(event) => setSearch(event.target.value)}
          className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3 py-2 text-app-foreground"
        />
      </label>
      {query.isPending && <p role="status" className="mt-3">{t(strings.applications.loading)}</p>}
      {query.isError && <p role="alert" className="mt-3">{t(strings.applications.loadFailed)}</p>}
      {!query.isPending && !query.isError && applications.length === 0 && <p role="status" className="mt-3">{t(strings.applications.empty)}</p>}
      {!query.isPending && applications.length > 0 && visible.length === 0 && <p role="status" className="mt-3">{t(strings.applications.noMatches)}</p>}
      <ul data-testid={selectors.apps.list} className="mt-3 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {visible.map((application) => {
          const stopped = isApplicationStopped(application.runtimeState);
          return (
            <li key={application.scenario} data-testid={selectors.apps.card({ scenario: application.scenario })} className="flex flex-wrap items-center gap-3 rounded-lg border border-app-border bg-app-card p-3">
              {application.iconPath ? <img src={application.iconPath} alt="" className="h-10 w-10 rounded object-cover" /> : null}
              <div className="min-w-0 flex-1">
                <h2 className="truncate font-medium">{application.label || application.scenario}</h2>
                <p className="text-xs text-app-muted-foreground">{application.description || application.scenario}</p>
                <p className="text-xs text-app-muted-foreground">{runtimeLabel(application.runtimeState)}</p>
                {error?.scenario === application.scenario && <p role="alert" className="mt-1 text-sm">{error.message}</p>}
              </div>
              {stopped
                ? <Button type="button" size="sm" variant="secondary" data-testid={selectors.apps.start({ scenario: application.scenario })} disabled={Boolean(starting)} onClick={() => void start(application)}>{starting === application.scenario ? t(strings.applications.starting) : t(strings.applications.start)}</Button>
                : <Button type="button" size="sm" data-testid={selectors.apps.open({ scenario: application.scenario })} onClick={() => navigate(`/apps/${encodeURIComponent(application.scenario)}`)}>{t(strings.applications.open)}</Button>}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

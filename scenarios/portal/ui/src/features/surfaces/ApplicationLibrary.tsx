import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Pin, PinOff } from "lucide-react";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { ApplicationStartAuthenticationError, ApplicationTargetUnavailableError, InvalidApplicationTargetError, isApplicationStopped, listApplications, resolveApplication, startApplication, type Application, type ApplicationTarget, type ApplicationTargetMode } from "../../api/applications";
import { useChatAccess } from "../chat/ChatAccount";
import { ScenarioViewerFrame } from "./ScenarioViewerFrame";
import { usePinnedApplications } from "./StudioSession";
export { usePinnedApplications } from "./StudioSession";

const APPLICATION_LIBRARY_QUERY_KEY = ["application-library"] as const;
type Layout = "home" | "gallery";
type Props = {
  onOpenInChat: (application: ApplicationTarget) => void;
  layout?: Layout;
  targetMode?: ApplicationTargetMode;
  onPin?: (scenario: string, pinned: boolean) => void;
};

export function ApplicationLibrary({ onOpenInChat, layout, targetMode = "direct", onPin }: Props) {
  const { t } = useTranslation();
  const [opening, setOpening] = useState("");
  const [starting, setStarting] = useState("");
  const [previewScenario, setPreviewScenario] = useState("");
  const [error, setError] = useState<{ scenario: string; message: string; requiresRefresh?: boolean } | null>(null);
  const [search, setSearch] = useState("");
  const queryClient = useQueryClient();
  const access = useChatAccess();
  const openingRequest = useRef<AbortController | null>(null);
  const { pinned, toggle: togglePin, isLoading: pinsLoading, isUpdating: pinsUpdating, error: pinsError, requiresAuthentication: pinsRequireAuthentication } = usePinnedApplications();
  const cancelOpening = useCallback(() => {
    openingRequest.current?.abort();
    openingRequest.current = null;
    setOpening("");
  }, []);
  useEffect(() => () => {
    const pending = openingRequest.current;
    openingRequest.current = null;
    pending?.abort();
  }, []);
  const prepareForCatalogRefresh = useCallback(() => {
    cancelOpening();
    setError(null);
  }, [cancelOpening]);
  const query = useQuery({
    queryKey: APPLICATION_LIBRARY_QUERY_KEY,
    queryFn: ({ signal }) => {
      if ((queryClient.getQueryState(APPLICATION_LIBRARY_QUERY_KEY)?.dataUpdatedAt ?? 0) > 0) prepareForCatalogRefresh();
      return listApplications(signal);
    },
    retry: false,
    staleTime: 15_000,
  });
  const open = async (application: Application) => {
    const controller = new AbortController();
    openingRequest.current = controller;
    setOpening(application.scenario);
    setError(current => current?.scenario === application.scenario ? null : current);
    try {
      const resolved = await resolveApplication(application.scenario, controller.signal, targetMode);
      if (controller.signal.aborted) return;
      onOpenInChat(resolved);
    } catch (cause) {
      if (controller.signal.aborted) return;
      const targetUnavailable = cause instanceof ApplicationTargetUnavailableError;
      if (targetUnavailable) {
        setPreviewScenario(current => current === application.scenario ? "" : current);
      }
      setError({
        scenario: application.scenario,
        message: targetUnavailable ? t(strings.appLibrary.targetAvailabilityUnknown) : cause instanceof InvalidApplicationTargetError ? t(strings.appLibrary.resolveFailed) : errorMessage(cause, t),
        requiresRefresh: targetUnavailable,
      });
    } finally {
      if (openingRequest.current === controller) { openingRequest.current = null; setOpening(""); }
    }
  };
  const retryUnavailableTarget = async (application: Application) => {
    // A failed resolution may mean the inventory changed while the card was
    // still visible. Refresh owner-owned inventory before trying resolution
    // again; never guess a URL, substitute another identity, or switch variant.
    const refreshed = await query.refetch();
    if (refreshed.error) return;
    const current = refreshed.data?.applications.find(item => item.scenario === application.scenario);
    if (!current || current.runtimeState !== "running") {
      setError({ scenario: application.scenario, message: t(strings.appLibrary.targetAvailabilityUnknown), requiresRefresh: true });
      return;
    }
    await open(current);
  };
  const start = async (application: Application) => {
    if (!access?.account || access.account.expires <= Date.now()) {
      setError({ scenario: application.scenario, message: t(strings.appLibrary.startRequiresAccount) });
      return;
    }
    setStarting(application.scenario);
    setError(null);
    let result: Awaited<ReturnType<typeof startApplication>> | undefined;
    let startError: unknown;
    try {
      result = await startApplication(application.scenario, access);
    } catch (cause) {
      startError = cause;
    }

    // A lifecycle reply can be lost after the owner accepts the start. Read the
    // same typed inventory once before surfacing the uncertain result; never
    // repeat the lifecycle command automatically.
    try {
      const refreshed = await query.refetch();
      const current = refreshed.data?.applications.find(item => item.scenario === application.scenario);
      const started = current?.runtimeState === "running" ? current : result?.application.runtimeState === "running" && result.outcome === "completed" ? result.application : undefined;
      if (started) {
        await open(started);
      } else {
        const message = startError instanceof ApplicationStartAuthenticationError
          ? t(strings.appLibrary.startRequiresAccount)
          : startError ? errorMessage(startError, t) : t(strings.appLibrary.startFailed);
        setError({ scenario: application.scenario, message });
      }
    } finally {
      setStarting("");
    }
  };
  const updateSearch = (value: string) => {
    cancelOpening();
    setError(current => current?.requiresRefresh ? current : null);
    setSearch(value);
  };
  const all = query.data?.applications ?? [];
  // Portal is not an app target, and invalid identities are never rendered as links.
  const eligible = all.filter(application => application.scenario !== "portal" && /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(application.scenario));
  const normalizedSearch = search.trim().toLocaleLowerCase();
  const applications = eligible.filter(application => [application.label, application.scenario, application.description].some(value => value.toLocaleLowerCase().includes(normalizedSearch)));
  const featured = useMemo(() => eligible.find(application => application.runtimeState === "running"), [eligible]);
  const previewApplication = layout === "home" ? featured : eligible.find(application => application.scenario === previewScenario) ?? featured;
  const preview = useQuery({
    queryKey: ["application-preview-target", previewApplication?.scenario],
    queryFn: ({ signal }) => {
      if (!previewApplication) throw new Error("No application selected for preview.");
      return resolveApplication(previewApplication.scenario, signal);
    },
    enabled: Boolean(previewApplication && previewApplication.runtimeState === "running" && layout),
    retry: false,
    staleTime: 15_000,
  });

  const pin = (application: Application) => {
    const isPinned = pinned.includes(application.scenario);
    togglePin(application.scenario);
    onPin?.(application.scenario, !isPinned);
  };
  const compact = layout === "home";
  const runtimeLabel = (runtimeState: string) => t(runtimeState === "running" ? strings.appLibrary.running : isApplicationStopped(runtimeState) ? strings.appLibrary.stopped : strings.appLibrary.unknown);

  return <section data-testid={selectors.appLibrary.panel} aria-labelledby="application-library-heading" className={`studio-app-library rounded-xl border border-app-border bg-app-card p-4${compact ? " studio-app-library-compact" : ""}`}>
    <div className="flex items-center justify-between gap-3">
      <h2 id="application-library-heading" className="font-semibold">{t(strings.appLibrary.title)}</h2>
      <Button  type="button" variant="secondary" size="sm" data-testid={selectors.appLibrary.refreshButton} onClick={() => { prepareForCatalogRefresh(); void query.refetch(); }} disabled={query.isFetching}>{t(query.isError ? strings.appLibrary.retry : strings.appLibrary.refresh)}</Button>
    </div>
    <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.appLibrary.description)}</p>
    {query.isPending && <p data-testid={selectors.appLibrary.state({ kind: "loading" })} role="status">{t(strings.appLibrary.loading)}</p>}
    {query.isError && <p data-testid={selectors.appLibrary.state({ kind: "error" })} role="alert" className="mt-2 text-sm">{t(strings.appLibrary.loadFailed)} {errorMessage(query.error, t)}</p>}
    {pinsRequireAuthentication && <p role="status" className="mt-2 text-sm">{t(strings.appLibrary.pinsAccountRequired)}</p>}
    {pinsError && !pinsRequireAuthentication && <p role="alert" className="mt-2 text-sm">{t(strings.appLibrary.pinsUnavailable)}</p>}
    {!query.isPending && query.data && eligible.length === 0 && <p data-testid={selectors.appLibrary.state({ kind: "empty" })} role="status" className="mt-3 text-sm">{t(strings.appLibrary.empty)}</p>}
    {layout && previewApplication && <section data-testid={selectors.appLibrary.feature} className="mt-4 rounded-xl border border-app-border p-3" aria-label={t(strings.appLibrary.featuredApp, { app: previewApplication.label })}>
      <div className="mb-3 flex items-center gap-3">
        {previewApplication.iconPath ? <img src={previewApplication.iconPath} alt="" className="h-10 w-10 rounded object-cover" /> : null}
        <div className="min-w-0 flex-1"><h3 className="truncate font-semibold">{previewApplication.label}</h3><p data-testid={selectors.appLibrary.readiness({ scenario: previewApplication.scenario })} className="text-xs text-app-muted-foreground">{runtimeLabel(previewApplication.runtimeState)}</p></div>
        <Button  type="button" variant="secondary" size="sm" onClick={() => void open(previewApplication)} disabled={Boolean(opening)}>{t(strings.appLibrary.openInChat)}</Button>
      </div>
      {preview.data ? <div data-testid={selectors.appLibrary.preview({ scenario: previewApplication.scenario })}><ScenarioViewerFrame scenario={previewApplication.scenario} src={preview.data.url} variant={preview.data.variant} shadowAvailable={preview.data.shadowAvailable} title={previewApplication.label} compact={compact} /></div> : <p data-testid={selectors.appLibrary.state({ kind: preview.isError ? "preview-unavailable" : "preview-loading" })} role="status" className="text-sm text-app-muted-foreground">{t(preview.isError ? strings.appLibrary.previewUnavailable : strings.appLibrary.previewResolving)}</p>}
    </section>}
    <label className="mt-3 block text-sm font-medium">
      <span>{t(strings.appLibrary.search)}</span>
      <RclInput data-testid={selectors.appLibrary.searchInput} type="search" value={search} onChange={event => updateSearch(event.target.value)} className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3 py-2 text-app-foreground" />
    </label>
    {!query.isPending && eligible.length > 0 && applications.length === 0 ? <p role="status" className="mt-3 text-sm">{t(strings.appLibrary.noMatches)}</p> : null}
    <ul data-testid={selectors.appLibrary.list} className={`mt-3 ${compact ? "flex gap-3 overflow-x-auto" : "grid gap-3 sm:grid-cols-2 xl:grid-cols-3"}`}>
      {applications.map(application => {
        const isPinned = pinned.includes(application.scenario);
        const requiresRefresh = error?.scenario === application.scenario && Boolean(error.requiresRefresh);
        return <li key={application.scenario} data-testid={selectors.appLibrary.card({ scenario: application.scenario })} className={`flex min-w-64 items-center gap-3 rounded-lg border border-app-border p-3 ${compact ? "max-w-sm shrink-0" : "flex-wrap"}`}>
          {application.iconPath ? <img src={application.iconPath} alt="" className="h-10 w-10 rounded object-cover" /> : null}
          <div className="min-w-0 flex-1">
            <h3 className="truncate font-medium">{application.label}</h3>
            <p className="text-xs text-app-muted-foreground">{application.description || application.scenario}</p>
            <p data-testid={selectors.appLibrary.readiness({ scenario: application.scenario })} className="text-xs text-app-muted-foreground">{runtimeLabel(application.runtimeState)}</p>
            {error?.scenario === application.scenario && <p role="alert" className="mt-2 text-sm">{error.message}</p>}
            {isApplicationStopped(application.runtimeState) && !access?.account && <p role="status" className="mt-2 text-xs">{t(strings.appLibrary.startRequiresAccount)}</p>}
            {error?.scenario === application.scenario && error.requiresRefresh && <Button  type="button" variant="secondary" size="sm" className="mt-2" onClick={() => void retryUnavailableTarget(application)} disabled={query.isFetching || Boolean(opening || starting)}>{t(strings.appLibrary.retry)}</Button>}
          </div>
          {layout === "gallery" && <Button  type="button" variant="secondary" size="sm" aria-label={t(previewApplication?.scenario === application.scenario ? strings.appLibrary.previewingApp : strings.appLibrary.previewApp, { app: application.label })} aria-pressed={previewApplication?.scenario === application.scenario} disabled={application.runtimeState !== "running" || requiresRefresh} className="disabled:cursor-not-allowed disabled:opacity-50" onClick={() => setPreviewScenario(current => current === application.scenario ? "" : application.scenario)}>{t(previewApplication?.scenario === application.scenario ? strings.appLibrary.previewing : strings.appLibrary.preview)}</Button>}
          <Button  type="button" variant="secondary" size="sm" data-testid={selectors.appLibrary.pinButton({ scenario: application.scenario })} aria-label={t(isPinned ? strings.appLibrary.unpinTarget : strings.appLibrary.pinTarget, { app: application.label })} aria-pressed={isPinned} disabled={pinsRequireAuthentication || pinsLoading || pinsUpdating || Boolean(pinsError)} onClick={() => pin(application)}>{isPinned ? <PinOff size={17} aria-hidden /> : <Pin size={17} aria-hidden />}</Button>
          {isApplicationStopped(application.runtimeState) && <Button  type="button" size="sm" variant="secondary" data-testid={selectors.appLibrary.startButton({ scenario: application.scenario })} aria-label={t(strings.appLibrary.startInChatFor, { scenario: application.label })} disabled={query.isFetching || query.isError || Boolean(opening || starting) || !access?.account || access.account.expires <= Date.now()} onClick={() => void start(application)}>
            {starting === application.scenario ? t(strings.appLibrary.starting) : t(strings.appLibrary.start)}
          </Button>}
          {layout === "gallery" && application.runtimeState === "running" && (requiresRefresh
            ? <Button  type="button" variant="secondary" size="sm" data-testid={selectors.appLibrary.routeButton({ scenario: application.scenario })} aria-label={t(strings.appLibrary.openFullAppFor, { scenario: application.label })} disabled className="disabled:cursor-not-allowed disabled:opacity-50">{t(strings.appLibrary.openFullApp)}</Button>
            : <Link to={`/apps/${application.scenario}`} data-testid={selectors.appLibrary.routeButton({ scenario: application.scenario })} aria-label={t(strings.appLibrary.openFullAppFor, { scenario: application.label })} className="inline-flex min-h-11 items-center justify-center rounded-control border border-app-border px-3 text-sm hover:bg-app-muted">{t(strings.appLibrary.openFullApp)}</Link>)}
          <Button  type="button" size="sm" variant="secondary" data-testid={selectors.appLibrary.openButton({ scenario: application.scenario })} aria-label={t(strings.appLibrary.openInChatFor, { scenario: application.label })} disabled={query.isFetching || query.isError || application.runtimeState !== "running" || Boolean(opening || starting) || requiresRefresh} className="disabled:cursor-not-allowed disabled:opacity-50" onClick={() => void open(application)}>
            {opening === application.scenario ? t(strings.appLibrary.opening) : t(strings.appLibrary.openInChat)}
          </Button>
        </li>;
      })}
    </ul>
  </section>;
}

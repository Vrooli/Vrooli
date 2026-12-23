import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { Link, useParams } from "react-router-dom";
import { resolveApplication } from "../../api/applications";
import { ScenarioViewerFrame } from "./ScenarioViewerFrame";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const SCENARIO_ID = /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/;

/**
 * Routed owner viewer. Resolution comes from the current catalog-backed owner
 * contract; the page never manufactures application state or embeds a Portal
 * proxy. The real owner UI renders through the shared `ScenarioViewerFrame`.
 */
export function ApplicationViewerPage() {
  const { scenario = "" } = useParams<{ scenario: string }>();
  const { t } = useTranslation();
  const valid = SCENARIO_ID.test(scenario) && scenario !== "portal";
  const query = useQuery({
    queryKey: ["application-viewer-target", scenario],
    queryFn: ({ signal }) => resolveApplication(scenario, signal, "direct", "live"),
    enabled: valid,
    retry: false,
    staleTime: 15_000,
  });
  if (!valid) return <main role="alert" data-testid={selectors.appLibrary.viewerUnavailable} className="p-6">{t(strings.applications.viewerUnavailable)}</main>;
  if (query.isPending) return <main role="status" data-testid={selectors.appLibrary.viewerLoading} className="p-6">{t(strings.applications.loading)}</main>;
  if (query.isError || !query.data) return (
    <main role="alert" data-testid={selectors.appLibrary.viewerUnavailable} className="p-6">
      <p>{t(strings.applications.viewerUnavailable)}</p>
      <Link to="/apps" className="underline">{t(strings.applications.backToApplications)}</Link>
    </main>
  );
  return (
    <main data-testid={selectors.appLibrary.viewerRoute} className="mx-auto flex min-h-[calc(100vh-8rem)] max-w-[1440px] flex-col p-3 sm:p-5">
      <Link to="/apps" data-testid={selectors.appLibrary.viewerBackToApps} className="mb-3 inline-flex min-h-11 w-fit items-center gap-2 rounded-control px-3">
        <ArrowLeft size={16} aria-hidden /> {t(strings.applications.backToApplications)}
      </Link>
      <ScenarioViewerFrame
        scenario={scenario}
        src={query.data.url}
        variant={query.data.variant}
        shadowAvailable={query.data.shadowAvailable}
        title={query.data.application.label || scenario}
        className="min-h-[calc(100vh-12rem)] flex-1"
      />
    </main>
  );
}

import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, PanelsTopLeft } from "lucide-react";
import { Link } from "react-router-dom";

import { isApplicationStopped, listApplications } from "../../api/applications";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

/** A small, catalog-backed Home shelf. It never renders or imitates owner UI. */
export function ApplicationTiles() {
  const { t } = useTranslation();
  const catalog = useQuery({
    queryKey: ["application-library"],
    queryFn: ({ signal }) => listApplications(signal),
    staleTime: 15_000,
    retry: false,
  });
  const applications = (catalog.data?.applications ?? [])
    .filter(app => app.scenario !== "portal" && /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(app.scenario))
    .slice(0, 3);

  return <section className="studio-app-tiles" data-testid={selectors.studio.homeAppTiles} aria-labelledby="studio-home-apps-heading">
    {catalog.isPending ? <p className="studio-inline-state" role="status">{t(strings.appLibrary.loading)}</p> : null}
    {catalog.isError ? <div className="studio-inline-state" role="status"><span>{t(strings.appLibrary.loadFailed)}</span><RclButton type="button" onClick={() => void catalog.refetch()} disabled={catalog.isFetching}>{t(strings.appLibrary.retry)}</RclButton></div> : null}
    {!catalog.isPending && !catalog.isError && applications.length === 0 ? <p className="studio-inline-state" role="status">{t(strings.appLibrary.empty)}</p> : null}
    {applications.length > 0 ? <ul className="studio-app-tiles-grid" data-testid={selectors.studio.homeAppTilesList}>
      {applications.map(app => <li key={app.scenario}>
        <Link to={`/apps/${encodeURIComponent(app.scenario)}`} aria-label={`${t(strings.appLibrary.openFullApp)}: ${app.label}`}>
          {app.iconPath ? <img src={app.iconPath} alt="" loading="lazy" /> : <span className="studio-app-tile-icon" aria-hidden="true"><PanelsTopLeft size={18} /></span>}
          <span className="studio-app-tile-copy"><strong>{app.label}</strong><span>{app.description || app.scenario}</span></span>
          <span className="studio-app-tile-state" data-state={app.runtimeState}>{t(app.runtimeState === "running" ? strings.appLibrary.running : isApplicationStopped(app.runtimeState) ? strings.appLibrary.stopped : strings.appLibrary.unknown)}</span>
          <ArrowUpRight size={16} aria-hidden="true" />
        </Link>
      </li>)}
    </ul> : null}
  </section>;
}

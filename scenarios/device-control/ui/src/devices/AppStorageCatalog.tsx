import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { getAppStorageCatalog, type StorageApplication } from "../api/deviceControl";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

function matchSummary(app: StorageApplication): string {
  return [...(app.names ?? []), ...(app.executables ?? [])].join(", ");
}

// AppStorageCatalog shows the declared known-application storage catalog and
// its operator overlay as the server reports them. The overlay is reloaded on
// disk changes, so Refresh reflects the current declaration without a restart.
export function AppStorageCatalog({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: ["app-storage-catalog"],
    queryFn: getAppStorageCatalog,
    retry: false,
    gcTime: 0,
  });
  const applications = query.data?.catalog.applications ?? [];
  return (
    <section className="panel stack app-storage-catalog" data-testid="app-storage-catalog">
      <div className="row wrap">
        <h2 className="grow">{t(strings.checks.storageCatalog)}</h2>
        <button disabled={query.isFetching} onClick={() => void query.refetch()}>
          <RefreshCw size={16} aria-hidden />
          {t(strings.checks.storageRefresh)}
        </button>
      </div>
      {!compact && <p className="muted">{t(strings.checks.storageCatalogHint)}</p>}
      {query.isLoading && <Loading />}
      {query.isError && <Failure error={query.error} retry={() => void query.refetch()} />}
      {query.isSuccess && (
        <>
          <small>
            {t(strings.checks.storageSource, {
              source: query.data.source,
              generation: query.data.generation,
            })}
          </small>
          {query.data.overlay_path && (
            <small>
              {t(strings.checks.storageOverlay, { path: query.data.overlay_path })}
            </small>
          )}
          {!applications.length && <p>{t(strings.checks.storageEmpty)}</p>}
          {applications.map((app) => (
            <div className="item stack tight" key={app.id}>
              <strong>{app.id}</strong>
              {matchSummary(app) && (
                <small>
                  {t(strings.checks.storageMatch, { names: matchSummary(app) })}
                </small>
              )}
              {Object.entries(app.directories ?? {}).map(([platform, directories]) => (
                <div className="stack tight" key={platform}>
                  <small>{platform}</small>
                  {directories.map((directory) => (
                    <code key={directory}>{directory}</code>
                  ))}
                </div>
              ))}
            </div>
          ))}
        </>
      )}
    </section>
  );
}

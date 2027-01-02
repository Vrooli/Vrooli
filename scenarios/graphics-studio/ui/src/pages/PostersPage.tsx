import { useEffect, useState } from "react";
import { buildApiUrl } from "@vrooli/api-base";
import { ExperienceSurface } from "@vrooli/react-component-library/ExperienceSurface/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";

import { API_BASE } from "../api/client";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type PosterFile = { object?: string; width?: number; height?: number; mime_type?: string };
type PosterVersion = {
  id: string;
  work_id: string;
  title: string;
  status?: string;
  style?: { archetype?: string; palette?: string; typeface?: string; seed?: number };
  files?: { png?: PosterFile };
  floors?: { passed?: boolean } | null;
  tags?: string[];
};
type PosterShowcase = {
  id: string;
  title: string;
  note?: string;
  version_ids?: string[];
  files?: { sheet?: PosterFile; html?: PosterFile };
};
type PosterCatalog = {
  versions?: PosterVersion[];
  showcases?: PosterShowcase[];
};

function apiURL(path: string): string {
  return buildApiUrl(path, { baseUrl: API_BASE });
}

export function PostersPage() {
  const { t } = useTranslation();
  const [catalog, setCatalog] = useState<PosterCatalog | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    fetch(apiURL("/api/v1/posters"), { cache: "no-store" })
      .then(async (res) => {
        if (!res.ok) throw new Error(`poster library returned ${res.status}`);
        return (await res.json()) as PosterCatalog;
      })
      .then((data) => {
        if (!cancelled) {
          setCatalog(data);
          setError("");
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const versions = catalog?.versions ?? [];
  const showcases = catalog?.showcases ?? [];

  return (
    <ExperienceSurface
      surfaceId="posters"
      state={loading ? "loading" : error ? "error" : versions.length ? "ready" : "empty"}
      statusMessage={loading ? t(strings.pages.posters.loading) : undefined}
      data-testid={selectors.pages.posters}
      aria-labelledby="posters-heading"
      className="flex flex-col gap-6"
    >
      <header className="flex flex-col gap-2">
        <h2 id="posters-heading" className="text-2xl font-semibold">
          {t(strings.pages.posters.title)}
        </h2>
        <p className="max-w-3xl text-app-muted-foreground">
          {t(strings.pages.posters.description)}
        </p>
      </header>

      {error && <div className="error-banner" role="alert">{error}</div>}

      {!loading && !error && versions.length === 0 && (
        <EmptyState
          title={t(strings.pages.posters.title)}
          description={t(strings.pages.posters.empty)}
        />
      )}

      {showcases.length > 0 && (
        <section className="flex flex-col gap-4">
          <h3 className="text-lg font-semibold">{t(strings.pages.posters.showcases)}</h3>
          <div className="flex flex-col gap-6">
            {showcases.map((showcase) => (
              <article key={showcase.id} className="flex flex-col gap-2 rounded-panel border border-app-border p-4">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <div>
                    <div className="font-semibold">{showcase.title}</div>
                    <div className="text-xs text-app-muted-foreground">
                      {showcase.id} · {showcase.version_ids?.length ?? 0} versions
                    </div>
                  </div>
                  <div className="flex gap-3 text-sm">
                    <a href={apiURL(`/api/v1/posters/showcases/${showcase.id}/html`)} target="_blank" rel="noreferrer">
                      Open HTML
                    </a>
                    <a href={apiURL(`/api/v1/posters/showcases/${showcase.id}/sheet`)} target="_blank" rel="noreferrer">
                      Sheet PNG
                    </a>
                  </div>
                </div>
                <img
                  className="block w-full rounded-control border border-app-border bg-app-surface"
                  src={apiURL(`/api/v1/posters/showcases/${showcase.id}/sheet`)}
                  alt={showcase.title}
                  loading="lazy"
                />
              </article>
            ))}
          </div>
        </section>
      )}

      {versions.length > 0 && (
        <section className="flex flex-col gap-4">
          <h3 className="text-lg font-semibold">
            {t(strings.pages.posters.versions)} ({versions.length})
          </h3>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            {versions.map((version) => (
              <article key={version.id} className="flex flex-col gap-2 rounded-panel border border-app-border p-3">
                <img
                  className="block w-full rounded-control border border-app-border bg-app-surface"
                  src={apiURL(`/api/v1/posters/versions/${version.id}/asset`)}
                  alt={version.title}
                  loading="lazy"
                />
                <div className="font-semibold leading-tight">{version.title}</div>
                <div className="text-xs text-app-muted-foreground break-words">
                  {version.id} · {version.style?.archetype ?? "legacy"}
                </div>
                <div className="flex flex-wrap gap-1 text-[10px] uppercase tracking-wide text-app-muted-foreground">
                  <span>{version.status ?? "draft"}</span>
                  {version.style?.palette && <span>· {version.style.palette}</span>}
                  {version.floors?.passed && <span>· floors pass</span>}
                </div>
              </article>
            ))}
          </div>
        </section>
      )}
    </ExperienceSurface>
  );
}

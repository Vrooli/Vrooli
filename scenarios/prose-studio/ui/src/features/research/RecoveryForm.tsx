import { useState } from "react";
import { studioApi, type Run, type BrowserSource } from "../../api/studio";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { ObservationFields } from "./BrowserSources";

export function RecoveryForm({
  run,
  url,
  opened,
}: {
  run: Run;
  url: string;
  opened: (id: string) => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [plan, setPlan] =
    useState<Awaited<ReturnType<typeof studioApi.handoff>>>();
  const [source, setSource] = useState<BrowserSource>({
    url,
    excerpt: "",
    retrievedAt: "",
  });
  const [busy, setBusy] = useState(false);
  const [permit, setPermit] = useState(false);
  const [error, setError] = useState("");
  const pages = run.request.sourceUrls ?? [];
  async function prepare() {
    setBusy(true);
    setError("");
    try {
      const data = await studioApi.handoff(run.id);
      if (
        data.runId !== run.id ||
        !data.acceptsExcerpt ||
        data.remainingPages + data.retainedPages + Number(pages.length > 0) !==
          pages.length
      )
        throw new Error(t(w.recoveryFailed));
      setPlan(data);
      setSource({ ...source, retrievedAt: new Date().toISOString() });
    } catch (e) {
      setError(e instanceof Error ? e.message : t(w.recoveryFailed));
    } finally {
      setBusy(false);
    }
  }
  async function resume() {
    if (!plan || busy || (plan.remainingPages > 0 && !permit)) return;
    setBusy(true);
    setError("");
    try {
      const next = await studioApi.recover(
        run.id,
        source,
        plan.remainingPages > 0 && permit,
      );
      if (!next.id || next.recoveredFrom !== run.id)
        throw new Error(t(w.recoveryFailed));
      opened(next.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : t(w.recoveryFailed));
      setBusy(false);
    }
  }
  return (
    <>
      {error && <p role="alert">{error}</p>}
      {!plan ? (
        <button
          type="button"
          disabled={busy}
          className="text-action"
          onClick={() => void prepare()}
        >
          {t(w.resumeExcerpt)}
        </button>
      ) : (
        <form
          className="browser-sources context-entry"
          onSubmit={(e) => {
            e.preventDefault();
            void resume();
          }}
        >
          <p>{t(w.recoveryScope)}</p>
          <p>
            {t(w.keptPages)} · {plan.retainedPages}
          </p>
          <p>{t(w.browserHint)}</p>
          <fieldset disabled={busy}>
            <ObservationFields
              source={source}
              update={(patch) => setSource({ ...source, ...patch })}
            />
            {plan.remainingPages > 0 && (
              <>

                {pages.slice(-plan.remainingPages).map((page) => (
                  <small key={page} className="break-all">
                    {page}
                  </small>
                ))}
                <label>
                  <input
                    type="checkbox"
                    style={{ width: "auto" }}
                    checked={permit}
                    onChange={(e) => setPermit(e.target.checked)}
                  />{" "}
                  {t(w.permitUnread)}
                </label>
              </>
            )}
            <button
              className="panel-action"
              disabled={
                !source.url.trim() ||
                !source.excerpt.trim() ||
                !source.retrievedAt.trim() ||
                (plan.remainingPages > 0 && !permit)
              }
              type="submit"
            >
              {t(plan.remainingPages ? w.resumeFetch : w.resumeLocal)}
            </button>
          </fieldset>
        </form>
      )}
    </>
  );
}

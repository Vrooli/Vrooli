import type { BrowserSource } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export function BrowserSources({
  sources,
  change,
  add,
  local,
  disabled,
}: {
  sources: BrowserSource[];
  change: (v: BrowserSource[]) => void;
  add: () => void;
  local: boolean;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  return (
    <div className="context-entry browser-sources">
      <details open={sources.length > 0 || undefined} id="browser-sources">
        <summary>
          {t(w.browserSources)}
          {sources.length > 0 && " · " + String(sources.length)}
        </summary>
        <p>{t(w.browserHint)}</p>
        {!local && <p>{t(w.browserPrivacy)}</p>}
        {sources.map((source, i) => {
          function update(patch: Partial<BrowserSource>) {
            change(
              sources.map((s, index) => (index === i ? { ...s, ...patch } : s)),
            );
          }
          return (
            <fieldset disabled={disabled} key={i}>
              <ObservationFields source={source} update={update} />
              <button
                type="button"
                className="text-action"
                onClick={() =>
                  change(sources.filter((_, index) => index !== i))
                }
              >
                {t(w.removeExcerpt)}
              </button>
            </fieldset>
          );
        })}
        <button
          type="button"
          disabled={disabled || sources.length >= 4}
          className="text-action"
          onClick={add}
        >
          {t(w.addExcerpt)}
        </button>
      </details>
    </div>
  );
}

export function ObservationFields({
  source,
  update,
}: {
  source: BrowserSource;
  update: (patch: Partial<BrowserSource>) => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  return (
    <>
      {" "}
      <label>
        {t(w.browserURL)}
        <input
          required
          type="url"
          value={source.url}
          onChange={(e) => update({ url: e.target.value })}
        />
      </label>
      <label>
        {t(w.browserTitle)}
        <input
          value={source.title ?? ""}
          onChange={(e) => update({ title: e.target.value })}
        />
      </label>
      <label>
        {t(w.browserTime)}
        <input
          required
          value={source.retrievedAt}
          onChange={(e) => update({ retrievedAt: e.target.value })}
        />
      </label>
      <label>
        {t(w.browserText)}
        <textarea
          rows={4}
          required
          value={source.excerpt}
          onChange={(e) => update({ excerpt: e.target.value })}
        />
      </label>
    </>
  );
}

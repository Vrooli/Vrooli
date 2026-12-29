import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { path, useRequests, useVersions, stamp, words } from "./data";
import type { Workspace } from "./useDraft";
import { Diff } from "./Diff";
function versionUrl(id: string) {
  return "versions?revision=" + encodeURIComponent(id);
}

export function History({
  w,
  revision,
}: {
  w: Workspace;
  revision: string | null;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const query = useVersions(p.id);
  const requests = useRequests(p.id);
  const versions = query.data?.versions ?? [];
  const v = revision
    ? versions.find((item) => item.id === revision)
    : (versions.find((item) => item.text !== p.text) ?? versions[0]);
  const navigate = useNavigate();
  const [label, setLabel] = useState("");
  const feedback = requests.data?.find((r) => r.resultId === v?.id);
  return (
    <div className="rvGrid">
      <section className="rvRail">
        <div className="rvSaved">
          <span className="tag">{t(strings.studioEditor.workingDraft)}</span>
          <h2>{p.title}</h2>
          <p className="quiet">
            {words(p.text)} {t(strings.studioEditor.words2)} {p.format}
          </p>
          <form
            id="rvSave"
            onSubmit={(e) => {
              e.preventDefault();
              w.save(
                "/versions",
                { label: label.trim() || p.title },
                (next) => {
                  setLabel("");
                  void navigate(path(p.id, versionUrl(next.headId)));
                },
              );
            }}
          >
            <input
              aria-label={t(strings.studioEditor.versionName)}
              maxLength={90}
              placeholder={t(strings.studioEditor.nameThisVersion)}
              value={label}
              onChange={(e) => setLabel(e.target.value)}
            />
            <button disabled={w.busy} className="outline">
              {t(strings.studioEditor.saveVersion)}
            </button>
          </form>
        </div>
        {versions.length > 0 && (
          <>
            <div className="rvTimeline">
              {versions.map((entry, i) => (
                <Link
                  key={entry.id}
                  to={path(p.id, versionUrl(entry.id))}
                  className={entry.id === v?.id ? "rvNow" : ""}
                >
                  <strong>{entry.label || entry.title}</strong>
                  <span>
                    {t(strings.studioEditor.v)}
                    {versions.length - i} · {stamp(entry.createdAt)} ·{" "}
                    {words(entry.text)} {t(strings.studioEditor.words)}
                  </span>
                </Link>
              ))}
            </div>
            <select
              id="rvPick"
              aria-label={t(strings.studioEditor.savedVersion)}
              value={v?.id ?? ""}
              onChange={(e) => {
                void navigate(path(p.id, versionUrl(e.target.value)));
              }}
            >
              {versions.map((item, i) => (
                <option key={item.id} value={item.id}>
                  {t(strings.studioEditor.v)}
                  {versions.length - i} · {item.label || item.title} ·{" "}
                  {stamp(item.createdAt)}
                </option>
              ))}
            </select>
          </>
        )}
        <div className="rvAux">
          <Link to={path(p.id, "inspect")}>
            {t(strings.studioEditor.inspectDraft)}
          </Link>
          <Link to={path(p.id, "takes")}>
            {t(strings.studioEditor.compareTakes)}
          </Link>
        </div>
      </section>
      <section className="rvSheet">
        {query.error ? (
          <p role="alert">{query.error.message}</p>
        ) : v ? (
          <>
            <span className="tag">
              {t(strings.studioEditor.version)}{" "}
              {versions.length - versions.indexOf(v)} / {stamp(v.createdAt)}
            </span>
            <h2>{v.label || v.title}</h2>
            {feedback && <div className="rvNote">{feedback.message}</div>}
            <Diff
              key={v.id}
              w={w}
              input={{ candidate: v.text }}
              history={v.label || v.title}
            />
            <details>
              <summary>{t(strings.studioEditor.versionDetailsRestore)}</summary>
              <p>
                {v.title} · {v.format} · {v.voice} · {v.actor}
              </p>
              <p>{v.brief}</p>
              <p>{v.source}</p>
              <button
                disabled={w.busy}
                className="outline"
                onClick={() =>
                  w.save("/restore", { revisionId: v.id }, () => {
                    void navigate(path(p.id));
                  })
                }
              >
                {t(strings.studioEditor.restoreFullVersion)}
              </button>
              <p className="quiet">
                {t(
                  strings.studioEditor
                    .restoreTheTitleTextBriefSourcesAndVoiceTheCurrent,
                )}
              </p>
            </details>
          </>
        ) : query.isPending ? (
          <p>{t(strings.studioEditor.loadingVersions)}</p>
        ) : revision ? (
          <Link to={path(p.id, "versions")}>
            {t(strings.studioEditor.versionUnavailableShowAllVersions)}
          </Link>
        ) : (
          <>
            <h2>{t(strings.studioEditor.saveAPlaceToReturnTo)}</h2>
            <div dir="auto" className="rvProse">
              {p.text}
            </div>
          </>
        )}
      </section>
    </div>
  );
}

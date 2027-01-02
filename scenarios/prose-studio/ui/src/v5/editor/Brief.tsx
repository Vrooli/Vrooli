import { AnotherWriter } from "./AnotherWriter";
import { PublicSources } from "./PublicSources";
import { OriginalEvidence } from "./Sources";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import { studioApi } from "../../api/studio";
import { path } from "./data";
import { type Workspace } from "./useDraft";
export default function Brief({ w, plan }: { w: Workspace; plan: boolean }) {
  const { t } = useTranslation();

  const { piece: p, edit } = w;
  const voices = useQuery({
    queryKey: ["studio", "voices"],
    queryFn: studioApi.voices,
  });
  const situations = useQuery({
    queryKey: ["studio", "situations"],
    queryFn: studioApi.situations,
  });
  const navigate = useNavigate();
  return (
    <section className="page">
      <Link to={path(p.id)}>← {p.title}</Link>
      <h1>
        {plan
          ? t(strings.studioEditor.planTheEdit)
          : t(strings.studioEditor.theBrief)}
      </h1>
      <div className="two">
        <section>
          <label>
            {t(strings.studioEditor.title)}
            <input
              value={p.title}
              onChange={(e) => edit({ title: e.target.value })}
            />
          </label>
          <label>
            {t(strings.studioEditor.readerAndIntendedEffect)}
            <textarea
              rows={5}
              value={p.brief ?? ""}
              onChange={(e) => edit({ brief: e.target.value })}
            />
          </label>
          <label>
            {t(strings.studioEditor.situation)}
            <select
              value={p.situation ?? ""}
              onChange={(e) => edit({ situation: e.target.value })}
            >
              <option value="">{t(strings.studioEditor.noSituation)}</option>
              {situations.data?.map((s) => (
                <option key={s.id ?? s.title} value={s.id ?? s.title}>
                  {s.title}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t(strings.studioEditor.voice)}
            <select
              value={p.voice ?? ""}
              onChange={(e) => edit({ voice: e.target.value })}
            >
              <option value="">{t(strings.studioEditor.noReference)}</option>
              {voices.data?.map((v) => (
                <option key={v.key} value={v.key}>
                  {v.key}
                </option>
              ))}
            </select>
          </label>
          {(voices.error || situations.error) && (
            <p role="alert">
              {voices.error?.message ?? situations.error?.message}
            </p>
          )}
        </section>
        <section>
          <label>
            {t(strings.studioEditor.privateFactsExcerptsAndSources)}
            <textarea
              rows={8}
              value={p.source ?? ""}
              onChange={(e) => edit({ source: e.target.value })}
            />
          </label>
          <p className="quiet">{t(strings.studioEditor.numberedSources)}</p>
          <PublicSources
            value={p.source ?? ""}
            change={(source) => edit({ source })}
          />
          <OriginalEvidence runId={p.runId} />
          <p className="quiet">
            {t(
              strings.studioEditor
                .changesSaveAsYouTypeReviewYourSourcesBeforeReques,
            )}
          </p>
          <button
            className="primary"
            disabled={w.busy}
            onClick={() =>
              w.save("/versions", { label: "Brief" }, () => {
                void navigate(path(p.id));
              })
            }
          >
            {t(strings.studioEditor.saveBrief)}
          </button>
          <Link to={path(p.id, plan ? "takes" : "plan")}>
            {plan
              ? t(strings.studioEditor.compareTakes)
              : t(strings.studioEditor.planTheEdit)}{" "}
            →
          </Link>
          <Link to={path(p.id, "revise")}>
            {t(strings.studioEditor.giveFeedback)}
          </Link>
        </section>
      </div>
      {!plan && <AnotherWriter w={w} />}
    </section>
  );
}

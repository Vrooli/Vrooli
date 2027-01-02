import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import {
  setLocale,
  getCurrentLocale,
  getLocaleConfig,
  SUPPORTED_LOCALES,
} from "../../i18n";
import { useState } from "react";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { reviewSettings, type ReviewPreferences } from "../../api/review";
import { studioApi } from "../../api/studio";
import { useTheme } from "../../theme/useTheme";
import { useManuscriptSize } from "./useManuscriptSize";
import { useStudioSettings, type Preferences } from "./preferences";
import { Item, Jump } from "./Shared";

export function Writing() {
  const { t } = useTranslation();

  const { choice, setTheme } = useTheme(),
    day = choice === "light";
  const display = useManuscriptSize();
  const [size, setSize] = useState(display.size);
  const client = useQueryClient();
  const queryKey = ["review", "settings"];
  const schedule = useQuery({
    queryKey,
    queryFn: () => reviewSettings(),
    retry: false,
  });
  const [draft, setDraft] = useState<ReviewPreferences>();
  const prefs = draft ?? schedule.data?.settings;
  const save = useMutation({
    mutationFn: async () => {
      display.save(size);
      if (draft) {
        const data = await reviewSettings(draft);
        client.setQueryData(queryKey, data);
        setDraft(undefined);
      }
    },
  });
  return (
    <>
      <Item
        name={t(strings.studioSettings.appearance)}
        hint={
          day
            ? t(strings.studioSettings.daylight)
            : t(strings.studioSettings.nightLight)
        }
      >
        <button
          className="outline"
          onClick={() => setTheme(day ? "dark" : "light")}
        >
          {day
            ? t(strings.studioSettings.nightMode)
            : t(strings.studioSettings.dayMode)}
        </button>
      </Item>
      <div
        className="st-sample"
        style={{
          fontSize: size === "2" ? "26px" : size === "1" ? "23px" : undefined,
        }}
      >
        {t(strings.studioSettings.theLastFerryTookOurFurnitureWeStayed)}{" "}
      </div>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
        onChange={() => save.reset()}
      >
        <label>
          {t(strings.studioSettings.manuscriptSize)}{" "}
          <select value={size} onChange={(e) => setSize(e.target.value)}>
            <option value="0">{t(strings.studioSettings.standard)}</option>
            <option value="1">{t(strings.studioSettings.large)}</option>
            <option value="2">{t(strings.studioSettings.extraLarge)}</option>
          </select>
        </label>
        {prefs && (
          <div className="st-cols">
            <label>
              {t(strings.studioSettings.draftReviewsPerDay)}{" "}
              <select
                value={prefs.enabled ? prefs.sessions : 0}
                onChange={(e) =>
                  setDraft({
                    ...prefs,
                    sessions: Number(e.target.value) || prefs.sessions,
                    enabled: e.target.value !== "0",
                  })
                }
              >
                <option value="0">{t(strings.studioSettings.off)}</option>
                {[1, 2, 3].map((n) => (
                  <option key={n}>{n}</option>
                ))}
              </select>
            </label>
            <label>
              {t(strings.studioSettings.reminders)}{" "}
              <select
                value={Number(prefs.notifications)}
                onChange={(e) =>
                  setDraft({ ...prefs, notifications: e.target.value === "1" })
                }
              >
                <option value="0">{t(strings.studioSettings.off)}</option>
                <option value="1">{t(strings.studioSettings.on)}</option>
              </select>
            </label>
          </div>
        )}
        {schedule.isError && (
          <p role="alert">
            {t(strings.studioSettings.reviewScheduleUnavailable)}{" "}
            <button
              type="button"
              className="link"
              onClick={() => void schedule.refetch()}
            >
              {t(strings.studioSettings.retry)}{" "}
            </button>
          </p>
        )}
        <button className="primary" disabled={save.isPending}>
          {t(strings.studioSettings.savePreferences)}{" "}
        </button>
        {save.isSuccess && (
          <span role="status"> {t(strings.studioSettings.saved)}</span>
        )}
        {save.error && <p role="alert">{save.error.message}</p>}
        <p className="quiet">
          {t(
            strings.studioSettings
              .appearanceAndSizeApplyToThisBrowserReviewScheduli,
          )}{" "}
          {schedule.data && " Scheduler · " + schedule.data.status.state}
        </p>
      </form>
      <h3>{t(strings.studioSettings.writingTools)}</h3>
      <div className="row">
        <Jump to="formats">{t(strings.studioSettings.situations)}</Jump>
        <Jump to="voices">{t(strings.studioSettings.voiceReferences)}</Jump>
        <Jump to="trial">{t(strings.studioSettings.voiceTrials)}</Jump>
      </div>
      <details className="st-more">
        <summary>{t(strings.studioSettings.moreOptions)}</summary>
        <h3>{t(strings.studioSettings.newDrafts)}</h3>
        <Defaults />
        <h3>{t(strings.studioSettings.language)}</h3>
        <label>
          {t(strings.studioSettings.interfaceLanguage)}{" "}
          <select
            value={getCurrentLocale()}
            onChange={(e) => {
              const next = SUPPORTED_LOCALES.find(
                (code) => code === e.target.value,
              );
              if (next) void setLocale(next);
            }}
          >
            {SUPPORTED_LOCALES.map((code) => (
              <option key={code} value={code}>
                {getLocaleConfig(code).nativeLabel}
              </option>
            ))}
          </select>
        </label>
        <h3>{t(strings.studioSettings.classicTools)}</h3>
        <div className="row">
          {Object.entries({
            overview: t(strings.studioSettings.overview),
            classic: t(strings.studioSettings.writingWorkspace),
            jobs: t(strings.studioSettings.jobs),
            variation: t(strings.studioSettings.variations),
            document: t(strings.studioSettings.documents),
            styles: t(strings.studioSettings.styles),
            declarations: t(strings.studioSettings.declarations),
          }).map(([path, name]) => (
            <Link key={path} to={"/" + path} className="link">
              {name} →
            </Link>
          ))}
        </div>
      </details>
    </>
  );
}
export function Training() {
  const { t } = useTranslation();

  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .chooseHowToPrepareYourNextPlanEveryRunStillNeedsY,
        )}{" "}
      </p>
      <Defaults training />
      <h3>{t(strings.studioSettings.trainingSets)}</h3>
      <Item
        name={t(strings.studioSettings.samplesRights)}
        hint={t(
          strings.studioSettings
            .reviewEachSetSPermissionsExclusionsAndSavedRuns,
        )}
      >
        <Link to="/training" className="link">
          {t(strings.studioSettings.openTraining)}{" "}
        </Link>
      </Item>
      <Item
        name={t(strings.studioSettings.modelFiles)}
        hint={t(
          strings.studioSettings.checkInstalledWritingRolesBasesAndDatasets,
        )}
      >
        <Jump to="downloads">{t(strings.studioSettings.downloads)}</Jump>
      </Item>
      <Item
        name={t(strings.studioSettings.localAccess)}
        hint={t(
          strings.studioSettings
            .aConnectionCheckNeverGrantsAccessToABrowserOrASec,
        )}
      >
        <Jump to="integrations">{t(strings.studioSettings.integrations)}</Jump>
      </Item>
    </>
  );
}
function Defaults({ training = false }: { training?: boolean }) {
  const { t } = useTranslation();

  const { settings, query, save } = useStudioSettings();
  const [draft, setDraft] = useState<Preferences>();
  const current = draft ?? settings;
  const change = (partial: Partial<Preferences>) => {
    save.reset();
    setDraft({ ...current, ...partial });
  };
  const voices = useQuery({
    queryKey: ["settings", "voices"],
    queryFn: studioApi.voices,
    enabled: !training,
  });
  const situations = useQuery({
    queryKey: ["settings", "situations"],
    queryFn: studioApi.situations,
    enabled: !training,
  });
  if (query.isPending)
    return <p role="status">{t(strings.studioSettings.readingDefaults)}</p>;
  if (query.error)
    return (
      <p role="alert">
        {query.error.message}{" "}
        <button className="link" onClick={() => void query.refetch()}>
          {t(strings.studioSettings.retry)}{" "}
        </button>
      </p>
    );
  return (
    <form
      className="st-form"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(current, { onSuccess: () => setDraft(undefined) });
      }}
    >
      {training ? (
        <>
          <label>
            {t(strings.studioSettings.computer)}{" "}
            <select
              value={current.trainingTarget}
              onChange={(e) =>
                change({
                  trainingTarget: e.target.value === "ask" ? "ask" : "local",
                })
              }
            >
              <option value="local">
                {t(strings.studioSettings.thisComputer)}
              </option>
              <option value="ask">
                {t(strings.studioSettings.askBeforePlanning)}
              </option>
            </select>
          </label>
          <label>
            {t(strings.studioSettings.afterPreparingADataset)}{" "}
            <select
              value={current.trainingReview}
              onChange={(e) =>
                change({
                  trainingReview:
                    e.target.value === "manual" ? "manual" : "after-build",
                })
              }
            >
              <option value="manual">
                {t(strings.studioSettings.stayWithTheSamples)}
              </option>
              <option value="after-build">
                {t(strings.studioSettings.reviewThePlan)}
              </option>
            </select>
          </label>
        </>
      ) : (
        <>
          <div className="st-cols">
            <label>
              {t(strings.studioSettings.situation)}{" "}
              <select
                value={current.situation}
                onChange={(e) => change({ situation: e.target.value })}
              >
                <option value="">
                  {t(strings.studioSettings.choosePerDraft)}
                </option>
                {situations.data?.map((s) => (
                  <option value={s.id} key={s.id}>
                    {s.title}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t(strings.studioSettings.voice)}{" "}
              <select
                value={current.voice}
                onChange={(e) => change({ voice: e.target.value })}
              >
                <option value="">
                  {t(strings.studioSettings.choosePerDraft)}
                </option>
                {voices.data?.map((v) => (
                  <option key={v.key}>{v.key}</option>
                ))}
              </select>
            </label>
          </div>
          {(voices.error || situations.error) && (
            <p role="alert">
              {t(strings.studioSettings.someWritingToolsAreUnavailable)}
            </p>
          )}
        </>
      )}
      <button className="outline" disabled={save.isPending}>
        {t(strings.studioSettings.saveDefaults)}{" "}
      </button>
      {save.isSuccess && (
        <span role="status"> {t(strings.studioSettings.defaultsSaved)}</span>
      )}
      {save.error && (
        <p role="alert">
          {save.error.message}{" "}
          <button
            type="button"
            className="link"
            onClick={() => {
              save.reset();
              setDraft(undefined);
              void query.refetch();
            }}
          >
            {t(strings.studioSettings.reload)}{" "}
          </button>
        </p>
      )}
    </form>
  );
}

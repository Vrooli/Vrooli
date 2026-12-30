import { Input } from "@vrooli/react-component-library/Input/1";
import type {
  FullSetupOutcome,
  FullSetupPlan,
  FullSetupReadiness,
  FullSetupRemoval,
  GetFullSetupResponse,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { type RefObject, useEffect, useId, useRef, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useRefresh } from "../../hooks/useLibrary";
import { useFullSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { sentence } from "../../lib/words";
import { Act, Go, Press, Segments } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { ReleaseDiscovery } from "../release/ReleaseDiscovery";
import {
  type AskedTransition,
  RecoveryNotice,
  TransitionPlanned,
} from "./FullSetupTransition";
import { recoveryDecision } from "./fullSetupTransitionCopy";
import {
  EXACT_TAG,
  clean,
  hostName,
  missingTools,
  planCosts,
  profileName,
  reasonOf,
  type ReviewInput,
} from "./fullSetupCopy";
import { AccountToolGuidance } from "./AccountToolGuidance";
import {
  BlockerList,
  BoundariesSummary,
  CostCards,
  DependenciesSummary,
  DependencyList,
  PlanDetails,
  UnknownsSummary,
} from "./fullSetupParts";

const stateKey = (state: string): string => (["absent", "partial", "damaged", "installed", "setup-failed", "ready", "conflict", "managed-minimal", "unsupported"].includes(state) ? state : "absent");

interface Asked extends ReviewInput {
  plan: FullSetupPlan;
}

type RetryAction =
  | { kind: "review"; input: ReviewInput }
  | { kind: "verify" }
  | { kind: "upgrade"; input: ReviewInput }
  | { kind: "rollback" };

type ShownOutcome = Pick<FullSetupOutcome, "complete" | "message" | "verification"> & {
  setupRan?: boolean;
  setupExitCode?: number;
  fromTransition?: boolean;
};

/** The optional full local or developer copy: measured, reviewed and confirmed for this account. */
export function FullSetup({ back = "/rules/ways" }: { back?: string }) {
  return (
    <>
      <Back to={back}>{t("title.ways")}</Back>
      <Loaded query={useFullSetup()}>{(status) => <Full status={status} back={back} />}</Loaded>
    </>
  );
}

function Full({ status, back }: { status: GetFullSetupResponse; back: string }) {
  const api = useApi();
  const { mayChange } = useChange();
  const refresh = useRefresh();
  const fieldId = useId();
  const upgradeId = useId();
  const [sourceId, setSourceId] = useState("");
  const [profile, setProfile] = useState("");
  const [customTag, setCustomTag] = useState("");
  const [customOpen, setCustomOpen] = useState(false);
  const [picked, setPicked] = useState<{ version: string; sourceId: string }>();
  const [intent, setIntent] = useState(0);
  const [runSetup, setRunSetup] = useState(true);
  const [noResources, setNoResources] = useState(false);
  const [asked, setAsked] = useState<Asked>();
  const [upgradeTag, setUpgradeTag] = useState("");
  const [askedTransition, setAskedTransition] = useState<AskedTransition>();
  const [outcome, setOutcome] = useState<ShownOutcome>();
  const [outcomeStatus, setOutcomeStatus] = useState<GetFullSetupResponse>();
  const [checked, setChecked] = useState("");
  const [failed, setFailed] = useState("");
  const [retry, setRetry] = useState<RetryAction>();
  const [busy, setBusy] = useState(false);
  const planRef = useRef<HTMLElement>(null);
  const transitionRef = useRef<HTMLElement>(null);
  const outcomeRef = useRef<HTMLElement>(null);
  const releaseFormRef = useRef<HTMLFormElement>(null);

  const readiness = status.readiness;
  const outcomeVerification = outcome?.verification;
  const freshStatusAfterOutcome = Boolean(outcome && outcomeStatus && status !== outcomeStatus);
  const shownReadiness = outcome && !freshStatusAfterOutcome ? outcomeVerification ?? readiness : readiness;
  const state = shownReadiness?.state || "absent";
  const key = stateKey(state);
  const fallbackSource = status.defaultSourceId || status.sources[0]?.id || "";
  const chosenSource = sourceId || fallbackSource;
  const chosenProfile = profile || (status.profiles.includes("production") ? "production" : status.profiles[0] || "");
  const chosenSourceInfo = status.sources.find((one) => one.id === chosenSource);
  const recommended = status.suggestedVersion.trim();
  const customValid = EXACT_TAG.test(customTag.trim());
  const pickedVersion = picked?.sourceId === chosenSource ? picked.version : "";
  const version = customOpen ? (customValid ? customTag.trim() : "") : pickedVersion || recommended;
  useEffect(() => {
    if (pickedVersion) releaseFormRef.current?.scrollIntoView({ block: "nearest" });
  }, [pickedVersion]);
  const releaseSourceName = chosenSourceInfo?.name || chosenSource;
  const shownKey = status.supported ? key : "unsupported";
  const recovery = recoveryDecision(status.recovery, key === "ready" && Boolean(shownReadiness?.ready));
  const canInstall = status.supported && ["absent", "partial", "damaged"].includes(key) && !recovery.interrupted;
  const lookOnly = !mayChange;
  const advancedPath = back === "/welcome/ways" ? "/welcome/ways/advanced" : "/rules/advanced";
  const profileHint = chosenProfile === "development" || chosenProfile === "production" ? t(`fullSetup.profileHint.${chosenProfile}`) : "";
  const installedProfile = clean(shownReadiness?.profile || "");
  const installedVersion = clean(shownReadiness?.version || "");
  const missingDependencies = shownReadiness?.missingDependencies ?? [];
  const blockerList = shownReadiness?.blockers ?? [];
  const setupNotCompleted = blockerList.some((blocker) => blocker.code === "setup-not-completed");
  const filesOnly = key === "installed" && !shownReadiness?.ready &&
    (setupNotCompleted || (blockerList.length === 0 && missingDependencies.length === 0));
  const canComplete = status.supported && !recovery.interrupted && Boolean(installedVersion && installedProfile) &&
    (key === "setup-failed" || filesOnly);
  const installedState = key === "installed" || key === "setup-failed" || key === "ready";
  const showCompletion = canComplete && !asked && !askedTransition && !outcome?.fromTransition;
  const showStateHint = !outcome || filesOnly || key === "setup-failed" || (key === "installed" && missingDependencies.length > 0);
  const setupFailureCode = key === "setup-failed" && !outcome ? setupExitCode(shownReadiness) : undefined;
  const canUpgrade = status.supported && key === "ready" && Boolean(shownReadiness?.ready) && !recovery.interrupted;
  const showTransitions = status.supported && (canUpgrade || recovery.showRecovery || Boolean(outcome && !outcome.complete));
  const upgradeValid = EXACT_TAG.test(upgradeTag.trim());
  const statusSignature = [
    readiness?.state ?? "", readiness?.version ?? "", readiness?.revision ?? "", readiness?.ready ?? false,
    status.recovery?.state ?? "", status.recovery?.pending ?? false, status.recovery?.pendingOperation ?? "",
    status.recovery?.rollbackAvailable ?? false, status.recovery?.problem ?? "",
  ].join("|");
  const readinessBlockers = blockerList.filter((blocker) => {
    if (blocker.code === "check-failed:operation-pending" && blockerList.some((other) => other.code === "setup-failed" || other.code === "setup-not-completed")) return false;
    if (key === "setup-failed" && blocker.code === "setup-failed") return false;
    if (filesOnly && blocker.code === "setup-not-completed") return false;
    return true;
  });

  const clearReview = (): void => {
    setAsked(undefined);
    setFailed("");
    setRetry(undefined);
    setChecked("");
  };

  const inputOf = (): ReviewInput => ({
    sourceId: chosenSource,
    version: version.trim(),
    revision: "",
    publisher: "",
    profile: chosenProfile,
    noResources,
    runSetup,
  });

  const review = async (input: ReviewInput): Promise<void> => {
    if (!input.version || !input.profile || !input.sourceId || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setAsked(undefined);
    setOutcome(undefined);
    setOutcomeStatus(undefined);
    setChecked("");
    try {
      const answer = await api.setup.reviewFullSetup(input);
      if (!answer.plan) throw new Error(t("fullSetup.failed"));
      setAsked({ ...input, plan: answer.plan });
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "review", input });
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (): Promise<void> => {
    if (!asked || busy) return;
    const snapshot = asked;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    try {
      const answer = await api.setup.confirmFullSetup({
        sourceId: snapshot.sourceId,
        version: snapshot.version,
        revision: snapshot.revision,
        publisher: snapshot.publisher,
        profile: snapshot.profile,
        noResources: snapshot.noResources,
        runSetup: snapshot.runSetup,
        reviewSha256: snapshot.plan.reviewSha256,
      });
      setAsked(undefined);
      if (answer.outcome) {
        setOutcome(answer.outcome);
        setOutcomeStatus(status);
        if (!answer.outcome.complete) setRetry({ kind: "review", input: snapshot });
      }
      setCustomTag("");
      setCustomOpen(false);
      setPicked(undefined);
      await refresh();
    } catch (error) {
      setAsked(undefined);
      setFailed(reason(error) || t("fullSetup.changed"));
      setRetry({ kind: "review", input: snapshot });
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const clearTransition = (): void => {
    setAskedTransition(undefined);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    setOutcome(undefined);
    setOutcomeStatus(undefined);
  };

  const changeUpgradeTag = (value: string): void => {
    setUpgradeTag(value);
    clearTransition();
  };

  const upgradeInput = (): ReviewInput => ({
    sourceId: chosenSource,
    version: upgradeTag.trim(),
    revision: "",
    publisher: "",
    profile: installedProfile,
    noResources: false,
    runSetup: true,
  });

  const completionInput = (): ReviewInput => ({
    sourceId: chosenSource,
    version: installedVersion,
    revision: "",
    publisher: "",
    profile: installedProfile,
    noResources,
    runSetup: true,
  });

  const reviewUpgrade = async (input: ReviewInput): Promise<void> => {
    if (!input.version || !input.profile || !input.sourceId || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setAskedTransition(undefined);
    setOutcome(undefined);
    setOutcomeStatus(undefined);
    setChecked("");
    try {
      const answer = await api.setup.reviewFullSetupUpgrade(input);
      if (!answer.plan) throw new Error(t("fullSetup.failed"));
      setAskedTransition({ kind: "upgrade", input, plan: answer.plan });
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "upgrade", input });
    } finally {
      setBusy(false);
    }
  };

  const reviewRollback = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setAskedTransition(undefined);
    setOutcome(undefined);
    setOutcomeStatus(undefined);
    setChecked("");
    try {
      const answer = await api.setup.reviewFullSetupRollback();
      if (!answer.plan) throw new Error(t("fullSetup.failed"));
      setAskedTransition({ kind: "rollback", plan: answer.plan });
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "rollback" });
    } finally {
      setBusy(false);
    }
  };

  const confirmTransition = async (): Promise<void> => {
    if (!askedTransition || busy) return;
    const snapshot = askedTransition;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    try {
      const answer = snapshot.kind === "upgrade"
        ? await api.setup.confirmFullSetupUpgrade({ ...snapshot.input, reviewSha256: snapshot.plan.reviewSha256 })
        : await api.setup.confirmFullSetupRollback(snapshot.plan.reviewSha256);
      setAskedTransition(undefined);
      if (answer.outcome) {
        setOutcome({ ...answer.outcome, fromTransition: true });
        setOutcomeStatus(status);
        if (!answer.outcome.complete) {
          setRetry(snapshot.kind === "upgrade" ? { kind: "upgrade", input: snapshot.input } : { kind: "rollback" });
        }
      }
      if (snapshot.kind === "upgrade") setUpgradeTag("");
      await refresh();
    } catch (error) {
      setAskedTransition(undefined);
      setFailed(reason(error) || t("fullSetup.changed"));
      setRetry(snapshot.kind === "upgrade" ? { kind: "upgrade", input: snapshot.input } : { kind: "rollback" });
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const verify = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    setAsked(undefined);
    setAskedTransition(undefined);
    try {
      const answer = await api.setup.verifyFullSetup();
      if (!answer.readiness) throw new Error(t("fullSetup.failed"));
      setChecked(answer.readiness.message ? sentence(answer.readiness.message) : t("fullSetup.checked"));
      await refresh();
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "verify" });
    } finally {
      setBusy(false);
    }
  };

  const retryNow = (): void => {
    const action = retry;
    if (!action || busy) return;
    setRetry(undefined);
    if (action.kind === "review") { void review(action.input); return; }
    if (action.kind === "upgrade") { void reviewUpgrade(action.input); return; }
    if (action.kind === "rollback") { void reviewRollback(); return; }
    void verify();
  };

  const openCustom = (): void => {
    setCustomTag(pickedVersion || recommended);
    setPicked(undefined);
    setCustomOpen(true);
    clearReview();
    setOutcome(undefined);
  };

  const closeCustom = (): void => {
    setCustomOpen(false);
    setCustomTag("");
    setPicked(undefined);
    setIntent((count) => count + 1);
    clearReview();
  };

  const useChecked = (next: string, sourceId: string): void => {
    if (sourceId !== chosenSource || !EXACT_TAG.test(next)) return;
    setPicked({ version: next, sourceId });
    setCustomOpen(false);
    setCustomTag("");
    clearReview();
    setOutcome(undefined);
  };

  useEffect(() => {
    if (asked) planRef.current?.scrollIntoView({ block: "nearest" });
  }, [asked]);

  useEffect(() => {
    if (askedTransition) transitionRef.current?.scrollIntoView({ block: "nearest" });
  }, [askedTransition]);

  useEffect(() => {
    setAsked(undefined);
    setAskedTransition(undefined);
  }, [statusSignature]);

  useEffect(() => {
    if (outcome) outcomeRef.current?.scrollIntoView({ block: "nearest" });
  }, [outcome]);

  return (
    <div className="full-setup">
      <Title sub={installedState ? undefined : t("fullSetup.hint")}>{t(shownKey === "absent" ? "fullSetup.title" : filesOnly ? "fullSetup.state.installedFiles" : `fullSetup.state.${shownKey}`)}</Title>
      {status.targetOs ? <p className="fine host">{t("fullSetup.host", { host: hostName(status.targetOs, status.targetArch) })}</p> : null}
      {!status.supported ? (
        <Note tone="bad" icon="mind">
          {sentence(t("fullSetup.state.unsupported"))}
          {clean(status.detail) && status.detail !== t("fullSetup.state.unsupported") ? ` ${sentence(status.detail)}` : ""}
        </Note>
      ) : showStateHint ? (
        <p className="fine">{t(filesOnly ? "fullSetup.stateHint.installedFiles" : `fullSetup.stateHint.${key}`)}</p>
      ) : null}
      {!outcome && setupFailureCode !== undefined ? <p className="fine">{t("fullSetup.setupExitCode", { code: setupFailureCode })}</p> : null}
      {checked ? <Note>{checked}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{failed}</Note> : null}

      {outcome ? <Outcome outcome={outcome} readiness={shownReadiness} filesOnly={filesOnly} innerRef={outcomeRef} /> : null}

      {showCompletion ? (
        <section aria-label={t("fullSetup.finishTitle")}>
          <h2>{t("fullSetup.finishTitle")}</h2>
          <Facts
            facts={[
              installedVersion && [t("managed.version"), installedVersion],
              installedProfile && [t("fullSetup.profileLabel"), profileName(installedProfile)],
            ]}
          />
          {status.sources.length > 1 ? (
            <div className="field">
              <p className="field-label">{t("fullSetup.source")}</p>
              <Segments
                label={t("fullSetup.source")}
                value={chosenSource}
                options={status.sources.map((source) => ({ id: source.id, name: source.name || source.id }))}
                onChange={(id) => { setSourceId(id); clearReview(); setOutcome(undefined); }}
              />
            </div>
          ) : null}
          <label className="check-row">
            <input type="checkbox" checked={noResources} onChange={(event) => { setNoResources(event.target.checked); clearReview(); setOutcome(undefined); }} />
            <span>{t("fullSetup.skipExtras")}</span>
          </label>
          <p className="fine">{t("fullSetup.finishNote")}</p>
          <div className="acts">
            <Press type="button" look="main" disabled={lookOnly || busy || !chosenSource || !installedVersion || !installedProfile} onClick={() => { void review(completionInput()); }}>
              {t(key === "setup-failed" ? "fullSetup.reviewSetupAgain" : "fullSetup.reviewFinish")}
            </Press>
          </div>
        </section>
      ) : retry ? (
        <div className="acts full-setup-retry">
          <Press type="button" look="plain" small disabled={busy || !mayChange} onClick={retryNow}>{t("fullSetup.tryAgain")}</Press>
        </div>
      ) : null}

      {shownReadiness && status.supported && ["installed", "setup-failed"].includes(key) && !asked && !askedTransition ? (
        <RemovalEntry removal={shownReadiness.removal} />
      ) : null}

      {shownReadiness && status.supported ? <Readiness readiness={shownReadiness} showFacts={!showCompletion} advancedPath={advancedPath} /> : null}

      {shownReadiness && status.supported && readinessBlockers.length ? (
        <section aria-label={t("fullSetup.blockers")}>
          <h2>{t("fullSetup.blockers")}</h2>
          <ul className="list tight">
            {readinessBlockers.map((blocker) => <li key={`${blocker.code}-${blocker.detail}`}><Note tone="bad" icon="mind">{sentence(blocker.detail)}</Note></li>)}
          </ul>
        </section>
      ) : null}

      {status.supported ? (
        <section aria-label={t("fullSetup.choices")}>
          {canInstall ? (
            <>
              {api.target === LOCAL && status.sources.length > 0 && chosenProfile ? (
                <ReleaseDiscovery
                  sourceId={chosenSource}
                  sourceName={releaseSourceName}
                  profile={chosenProfile}
                  resetKey={`${customOpen ? "custom" : "picked"}:${customTag}:${intent}`}
                  pinVersion={customOpen && customValid ? customTag.trim() : ""}
                  selectedVersion={pickedVersion}
                  disabled={busy}
                  prominent={!version}
                  onUse={useChecked}
                  check={(sourceId, profile, version, signal) => api.setup.checkRelease(sourceId, profile, version, { signal })}
                />
              ) : null}

            {status.profiles.length ? (
              <div className="field">
                <p className="field-label">{t("fullSetup.profileLabel")}</p>
                <Segments
                  label={t("fullSetup.profileLabel")}
                  value={chosenProfile}
                  options={status.profiles.map((id) => ({ id, name: profileName(id) }))}
                  onChange={(id) => { setProfile(id); setPicked(undefined); clearReview(); setOutcome(undefined); }}
                />
                {profileHint ? <p className="fine">{profileHint}</p> : null}
              </div>
            ) : null}

            {status.sources.length ? (
              <div className="field">
                <p className="field-label">{t("fullSetup.source")}</p>
                {status.sources.length > 1 ? (
                  <Segments
                    label={t("fullSetup.source")}
                    value={chosenSource}
                    options={status.sources.map((source) => ({ id: source.id, name: source.name || source.id }))}
                    onChange={(id) => { setSourceId(id); setPicked(undefined); clearReview(); setOutcome(undefined); }}
                  />
                ) : (
                  <p className="managed-source">{chosenSourceInfo?.name || chosenSource}</p>
                )}
                {chosenSourceInfo?.detail ? <p className="fine">{sentence(chosenSourceInfo.detail)}</p> : null}
              </div>
            ) : null}

              <form
                ref={releaseFormRef}
                className="field"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (!version) return;
                  void review(inputOf());
                }}
              >
                <div className="field">
                  {pickedVersion && !customOpen ? (
                    <>
                      <p className="field-label">{t("releaseDiscovery.selectedRelease")}</p>
                      <p className="managed-release-value"><code>{pickedVersion}</code></p>
                      <p className="fine">{t("releaseDiscovery.selectedSource", { source: releaseSourceName })}</p>
                    </>
                  ) : null}
                  {customOpen ? (
                    <>
                      <label htmlFor={fieldId}>{t("fullSetup.releaseTag")}</label>
                      <Input
                        id={fieldId}
                        type="text"
                        autoComplete="off"
                        spellCheck={false}
                        value={customTag}
                        placeholder={t("managed.tagPlaceholder")}
                        onChange={(event) => { setCustomTag(event.target.value); setPicked(undefined); clearReview(); setOutcome(undefined); }}
                      />
                      <p className="fine">{t("managed.tagHint")}</p>
                    </>
                  ) : recommended ? (
                    <>
                      <p className="field-label">{t("fullSetup.recommendedRelease")}</p>
                      <p className="managed-release-value"><code>{recommended}</code></p>
                      <p className="fine">{t("fullSetup.recommendedFrom")}</p>
                      {pickedVersion ? (
                        <div className="acts">
                          <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.useRecommended", { version: recommended })}</Press>
                        </div>
                      ) : null}
                    </>
                  ) : pickedVersion ? null : (
                    <p className="fine">{t("fullSetup.noRecommended")}</p>
                  )}
                </div>
                <details className="more">
                  <summary>{t("fullSetup.moreChoices")}</summary>
                  <label className="check-row">
                    <input type="checkbox" checked={runSetup} onChange={(event) => { setRunSetup(event.target.checked); clearReview(); setOutcome(undefined); }} />
                    <span>{t("fullSetup.runSetup")}</span>
                  </label>
                  <p className="fine">{t("fullSetup.runSetupHint")}</p>
                  <label className="check-row">
                    <input type="checkbox" checked={noResources} onChange={(event) => { setNoResources(event.target.checked); clearReview(); setOutcome(undefined); }} />
                    <span>{t("fullSetup.skipExtras")}</span>
                  </label>
                  <p className="fine">{t("fullSetup.skipExtrasHint")}</p>
                </details>
                <div className="acts">
                  {version ? (
                    <Press type="submit" look="main" disabled={lookOnly || busy || !chosenProfile || !chosenSource}>
                      {t("fullSetup.reviewInstall")}
                    </Press>
                  ) : null}
                  {!customOpen && (recommended || pickedVersion) ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={openCustom}>{t("managed.useCustomTag")}</Press>
                  ) : null}
                  {customOpen && recommended ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.useRecommended", { version: recommended })}</Press>
                  ) : null}
                  {customOpen && !recommended ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.cancel")}</Press>
                  ) : null}
                  {!recommended && !pickedVersion && !customOpen ? (
                    <Press type="button" look="plain" disabled={busy} onClick={openCustom}>{t("managed.enterTag")}</Press>
                  ) : null}
                </div>
              </form>
            </>
          ) : null}

          <div className="acts">
            <Press type="button" look="plain" disabled={busy} onClick={() => { void verify(); }}>{t("fullSetup.checkAgain")}</Press>
          </div>
        </section>
      ) : null}

      {showTransitions && (!askedTransition || askedTransition.kind === "upgrade") ? (
        <section aria-label={t(recovery.titleKey)}>
          <h2>{t(recovery.titleKey)}</h2>
          <RecoveryNotice decision={recovery} />
          {canUpgrade ? (
            <form
              className="field"
              onSubmit={(event) => {
                event.preventDefault();
                if (!upgradeValid) return;
                void reviewUpgrade(upgradeInput());
              }}
            >
              <p className="field-label">{t("fullSetup.upgrade")}</p>
              <p className="fine">{t("fullSetup.upgradeHint")}</p>
              <label htmlFor={upgradeId}>{t("fullSetup.newRelease")}</label>
              <Input
                id={upgradeId}
                type="text"
                autoComplete="off"
                spellCheck={false}
                value={upgradeTag}
                placeholder={t("managed.tagPlaceholder")}
                onChange={(event) => { changeUpgradeTag(event.target.value); }}
              />
              <p className="fine">{t("managed.tagHint")}</p>
              <div className="acts">
                <Press type="submit" look="main" disabled={lookOnly || busy || !upgradeValid || !installedProfile || !chosenSource}>
                  {t("fullSetup.reviewUpgrade")}
                </Press>
              </div>
            </form>
          ) : null}
          {!askedTransition && recovery.rollbackAvailable ? (
            <div className="field">
              <p className="field-label">{t(recovery.pending ? "fullSetup.rollbackRecovery" : "fullSetup.rollback")}</p>
              <p className="fine">{t(recovery.pending ? "fullSetup.rollbackRecoveryHint" : "fullSetup.rollbackHint")}</p>
              <div className="acts">
                <Press type="button" look="plain" disabled={lookOnly || busy} onClick={() => { void reviewRollback(); }}>
                  {t("fullSetup.reviewRollback")}
                </Press>
              </div>
            </div>
          ) : null}
        </section>
      ) : null}

      {askedTransition ? (
        <section ref={transitionRef} aria-label={t("fullSetup.plan")}>
          <h2>{t("fullSetup.plan")}</h2>
          <TransitionPlanned asked={askedTransition} />
          <div className="acts">
            <Act
              look="main"
              disabled={busy || !mayChange || askedTransition.plan.blockers.length > 0 || !askedTransition.plan.supported || askedTransition.plan.state === "blocked" || (askedTransition.kind === "upgrade" && recovery.interrupted)}
              onPress={() => { void confirmTransition(); }}
            >
              {t(askedTransition.kind === "upgrade" ? "fullSetup.confirmUpgrade" : askedTransition.plan.state === "recovering" ? "fullSetup.confirmRollbackRecover" : "fullSetup.confirmRollback")}
            </Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setAskedTransition(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}

      {asked ? (
        <section ref={planRef} aria-label={t("fullSetup.plan")}>
          <h2>{t("fullSetup.plan")}</h2>
          <Planned asked={asked} sourceName={status.sources.find((one) => one.id === asked.sourceId)?.name || asked.sourceId} />
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange || asked.plan.blockers.length > 0 || !asked.plan.supported || asked.plan.state === "blocked" || recovery.interrupted} onPress={() => { void confirm(); }}>
              {t(asked.plan.state === "repairing" ? "fullSetup.confirmRepair" : asked.plan.state === "recovering" ? "fullSetup.confirmRecover" : key === "setup-failed" ? "fullSetup.confirmRecover" : key === "installed" ? "fullSetup.confirmRepair" : "fullSetup.confirmInstall")}
            </Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setAsked(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}

      {shownReadiness && status.supported && key === "ready" && !asked && !askedTransition ? (
        <RemovalEntry removal={shownReadiness.removal} />
      ) : null}
    </div>
  );
}

function Readiness({ readiness, showFacts = true, advancedPath }: { readiness: FullSetupReadiness; showFacts?: boolean; advancedPath: string }) {
  const missing = readiness.missingDependencies;
  return (
    <section aria-label={t("fullSetup.now")}>
      {missing.length ? (
        <>
          <Note tone="bad" icon="mind">{t("fullSetup.missingTools", { tools: missingTools(missing, readiness.dependencies) })}</Note>
          <AccountToolGuidance missing={missing} advancedPath={advancedPath} />
        </>
      ) : null}
      {showFacts && (readiness.version || readiness.profile) ? (
        <Facts
          facts={[
            readiness.version && [t("managed.version"), readiness.version],
            readiness.profile && [t("fullSetup.profileLabel"), profileName(readiness.profile)],
          ]}
        />
      ) : null}
      {readiness.binaryPath || readiness.sourceRoot ? (
        <details className="more">
          <summary>{t("fullSetup.installPaths")}</summary>
          <Facts
            facts={[
              readiness.binaryPath && [t("managed.where"), readiness.binaryPath],
              readiness.sourceRoot && [t("fullSetup.sourceWhere"), readiness.sourceRoot],
            ]}
          />
        </details>
      ) : null}
      {readiness.dependencies.length ? (
        <details className="more" open={!readiness.ready}>
          <summary>{t("fullSetup.needs")}</summary>
          <DependencyList dependencies={readiness.dependencies} showVersionNote={false} />
        </details>
      ) : null}
      {readiness.checks.length ? (
        <details className="more" open={!readiness.ready}>
          <summary>{t("fullSetup.checks")}</summary>
          <ul className="list tight">
            {readiness.checks.map((check) => (
              <li key={check.id}>
                <Words name={check.label.trim() || check.id} note={check.detail.trim() || t("fullSetup.checkDetailUnknown")} />
                <span className="side">{t(check.ok ? "fullSetup.works" : "fullSetup.notRight")}</span>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  );
}

function RemovalEntry({ removal }: { removal?: FullSetupRemoval }) {
  const missing = removal?.missingOwnership.filter((item) => clean(item) !== "") ?? [];
  return (
    <div className="acts">
      <p className="fine">{t("fullSetup.removalNote")}</p>
      {removal && !removal.compatible && clean(removal.detail) ? <p className="fine">{sentence(removal.detail)}</p> : null}
      {missing.length ? <p className="fine">{t("fullSetup.missingOwnerList", { items: missing.join(", ") })}</p> : null}
      <Go to="/rules/leaving" className="textbutton">{t("fullSetup.removalEntry")}</Go>
    </div>
  );
}

function setupExitCode(readiness?: FullSetupReadiness): number | undefined {
  if (!readiness || readiness.state !== "setup-failed") return undefined;
  for (const text of [...readiness.blockers.map((blocker) => blocker.detail), readiness.message]) {
    const match = /exited with code (\d+)/.exec(text);
    if (match?.[1] !== undefined) return Number(match[1]);
  }
  return undefined;
}

function Outcome({ outcome, readiness, filesOnly, innerRef }: {
  outcome: ShownOutcome;
  readiness?: FullSetupReadiness;
  filesOnly: boolean;
  innerRef: RefObject<HTMLElement>;
}) {
  const headingRef = useRef<HTMLHeadingElement>(null);
  const good = Boolean(outcome.complete && readiness?.ready);
  const stopped = !outcome.complete && readiness?.state === "setup-failed";
  const code = outcome.setupRan ? outcome.setupExitCode : undefined;
  const missing = readiness?.missingDependencies ?? [];
  const message = stopped
    ? t(code !== undefined ? "fullSetup.setupExitCode" : "fullSetup.setupDidNotFinish", { code })
    : outcome.complete && !good && filesOnly
      ? t("fullSetup.filesOnlyOutcome")
      : outcome.complete && !good && missing.length
        ? t("fullSetup.missingToolsOutcome")
        : clean(outcome.message)
          ? sentence(outcome.message)
          : t(good ? "fullSetup.done" : "fullSetup.notReady");
  const codeShown = !stopped && !outcome.complete && code !== undefined && !message.includes(String(code));
  useEffect(() => {
    headingRef.current?.focus({ preventScroll: true });
  }, [outcome]);
  return (
    <section ref={innerRef} aria-label={t("fullSetup.result")}>
      <h2 ref={headingRef} tabIndex={-1}>{t("fullSetup.result")}</h2>
      <Note tone={outcome.complete ? undefined : "bad"} icon={good ? "tick" : "mind"}>{message}</Note>
      {good ? (
        <div className="acts">
          <Go to="/apps" className="mainlink">{t("fullSetup.exploreApps")}</Go>
        </div>
      ) : null}
      {!outcome.complete && !stopped ? <p className="fine">{t(outcome.fromTransition ? "fullSetup.partialChange" : "fullSetup.partialResult")}</p> : null}
      {codeShown ? <p className="fine">{t("fullSetup.setupStopped", { code })}</p> : null}
    </section>
  );
}
function Planned({ asked, sourceName }: { asked: Asked; sourceName: string }) {
  const { plan } = asked;
  const release = plan.release;
  const footprint = plan.footprint;
  const acquisition = plan.acquisition;
  const hasSizes = Boolean(acquisition && (acquisition.downloadBytes || acquisition.localBytes || acquisition.reuseBytes || acquisition.totalBytes)) ||
    Boolean(footprint && (footprint.sourceArchiveBytes || footprint.sourceExpandedBytes || footprint.installedBytes || footprint.reserveBytes || footprint.volumes.length));
  const costs = planCosts(acquisition, footprint);
  const unknowns = footprint?.unknowns ?? [];
  const dependencies = plan.dependencies;
  const boundaries = plan.approvalBoundaries;
  const removal = plan.removal;
  return (
    <>
      <BlockerList blockers={plan.blockers} friendly />
      <Facts
        facts={[
          release?.version && [t("managed.version"), release.version],
          sourceName && [t("fullSetup.source"), sourceName],
          plan.profile && [t("fullSetup.profileLabel"), profileName(plan.profile)],
          plan.state === "repairing" && [t("fullSetup.repairPlan"), t("managed.yes")],
          plan.state === "recovering" && [t("fullSetup.recoverPlan"), t("managed.yes")],
        ]}
      />
      <CostCards costs={costs} />
      {!hasSizes && !unknowns.length ? <p className="fine">{t("fullSetup.unknownSizes")}</p> : null}
      <PlanDetails release={release} acquisition={acquisition} footprint={footprint} reviewSha256={plan.reviewSha256} />
      <DependenciesSummary dependencies={dependencies} runSetup={Boolean(plan.selection?.runSetup)} />
      <UnknownsSummary unknowns={unknowns} />
      <BoundariesSummary boundaries={boundaries} />
      {removal ? (
        <details className="more">
          <summary>{t("fullSetup.later")}</summary>
          <p className="fine">{reasonOf([removal.detail])}</p>
          {clean(removal.owner) ? <p className="fine">{t("fullSetup.removalOwner")}</p> : null}
          {removal.separateApproval ? <p className="fine">{t("fullSetup.removalSeparate")}</p> : null}
          {removal.keepsAppData ? <p className="fine">{t("fullSetup.removalKeeps")}</p> : null}
          {!removal.compatible && removal.missingOwnership.length ? <p className="fine">{t("fullSetup.missingOwnerList", { items: removal.missingOwnership.join(", ") })}</p> : null}
        </details>
      ) : null}
      <p className="fine">{t(plan.state === "repairing" ? "fullSetup.noteRepair" : plan.state === "recovering" ? "fullSetup.noteRecover" : "fullSetup.noteInstall")}</p>
    </>
  );
}

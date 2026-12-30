import { Input } from "@vrooli/react-component-library/Input/1";
import {
  type ConfirmManagedRemovalResponse,
  type GetManagedRuntimeResponse,
  type ManagedAction,
  type ManagedPlan,
  type ManagedRemovalPlan,
  type ManagedRollbackPlan,
  type ManagedRuntimeState,
  ManagedRuntimeState as State,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { useEffect, useId, useRef, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useRefresh } from "../../hooks/useLibrary";
import { useManaged } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { sentence, size } from "../../lib/words";
import { DesktopAvailability } from "../computers/DesktopAvailability";
import { ManagedPlanFacts } from "../managed/Plan";
import { ReleaseDiscovery } from "../release/ReleaseDiscovery";
import { Act, Press, Segments } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";

type Mode = "install" | "update" | "repair";

interface Asked {
  mode: Mode;
  version: string;
  repair: boolean;
  sourceId: string;
  plan: ManagedPlan;
}

const EXACT_TAG = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?$/;

type RetryAction =
  | { kind: "review"; mode: Mode; version: string; repair: boolean }
  | { kind: "rollback" }
  | { kind: "removal" };

const short = (digest: string): string => (digest.length > 12 ? `${digest.slice(0, 12)}…` : digest);

const stateWord = (state: ManagedRuntimeState): string => t(`managed.stateName.${stateKey(state)}`);

const stateKey = (state: ManagedRuntimeState): string => {
  switch (state) {
    case State.NONE: return "none";
    case State.INSTALLED: return "installed";
    case State.DAMAGED: return "damaged";
    case State.EXTERNAL: return "external";
    case State.UNSUPPORTED: return "unsupported";
    default: return "none";
  }
};

/** The optional Windows connection: measured, reviewed and confirmed for this account. */
export function Platform({ back = "/rules" }: { back?: string } = {}) {
  return (
    <>
      <Back to={back}>{t(back === "/rules" ? "title.rules" : "title.ways")}</Back>
      <Loaded query={useManaged()}>{(status) => <Managed status={status} />}</Loaded>
      <DesktopAvailability />
    </>
  );
}

function Managed({ status }: { status: GetManagedRuntimeResponse }) {
  const api = useApi();
  const { mayChange } = useChange();
  const refresh = useRefresh();
  const fieldId = useId();
  const [customTag, setCustomTag] = useState("");
  const [customOpen, setCustomOpen] = useState(false);
  const [retry, setRetry] = useState<RetryAction>();
  const [sourceId, setSourceId] = useState("");
  const [picked, setPicked] = useState<{ version: string; sourceId: string }>();
  const [intent, setIntent] = useState(0);
  const [asked, setAsked] = useState<Asked>();
  const [rollback, setRollback] = useState<ManagedRollbackPlan>();
  const [failed, setFailed] = useState("");
  const [done, setDone] = useState("");
  const [removal, setRemoval] = useState<ManagedRemovalPlan>();
  const [approvedRemoval, setApprovedRemoval] = useState(false);
  const [removalResult, setRemovalResult] = useState<ConfirmManagedRemovalResponse>();
  const [busy, setBusy] = useState(false);
  const releaseFormRef = useRef<HTMLFormElement>(null);
  const chosenSource = sourceId || status.defaultSourceId;
  const chosenSourceInfo = status.sources.find((one) => one.id === chosenSource);
  const sourceShortName = (id: string, fallback: string): string => {
    if (id === "signed") return t("managed.sourceSigned");
    if (id === "media") return t("managed.sourceMedia");
    return fallback;
  };
  const sourceDetail = (id: string, fallback: string): string => {
    if (id === "signed") return t("managed.sourceDetailSigned");
    if (id === "media") return t("managed.sourceDetailMedia");
    return fallback;
  };

  const actionOf = (id: string): ManagedAction | undefined => status.actions.find((one) => one.id === id);

  const review = async (mode: Mode, tag: string, repair: boolean): Promise<void> => {
    const wanted = tag.trim();
    if (!wanted || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setDone("");
    setRollback(undefined);
    try {
      const answer = await api.setup.reviewManaged(wanted, repair, chosenSource);
      if (!answer.plan) throw new Error(t("managed.failed"));
      setAsked({ mode, version: wanted, repair, sourceId: chosenSource, plan: answer.plan });
    } catch (error) {
      setAsked(undefined);
      setFailed(reason(error) || t("managed.failed"));
      setRetry({ kind: "review", mode, version: wanted, repair });
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (): Promise<void> => {
    if (!asked || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    try {
      await api.setup.confirmManaged(asked.version, asked.repair, asked.sourceId, asked.plan.reviewSha256);
      setDone(t("managed.done"));
      setAsked(undefined);
      setCustomTag("");
      setCustomOpen(false);
      setPicked(undefined);
      await refresh();
    } catch (error) {
      setAsked(undefined);
      setRetry(undefined);
      setFailed(reason(error) || t("managed.changed"));
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const reviewRollback = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setDone("");
    setAsked(undefined);
    try {
      const answer = await api.setup.reviewManagedRollback();
      if (!answer.plan) throw new Error(t("managed.failed"));
      setRollback(answer.plan);
    } catch (error) {
      setRollback(undefined);
      setFailed(reason(error) || t("managed.noPrevious"));
      setRetry({ kind: "rollback" });
    } finally {
      setBusy(false);
    }
  };

  const confirmRollback = async (): Promise<void> => {
    if (!rollback || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    try {
      await api.setup.confirmManagedRollback(rollback.currentManifestSha256, rollback.previousManifestSha256, rollback.reviewSha256);
      setDone(t("managed.doneRollback"));
      setRollback(undefined);
      await refresh();
    } catch (error) {
      setRollback(undefined);
      setRetry(undefined);
      setFailed(reason(error) || t("managed.changed"));
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const reviewRemoval = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setDone("");
    setRemovalResult(undefined);
    setApprovedRemoval(false);
    try {
      const answer = await api.setup.reviewManagedRemoval();
      if (!answer.plan) throw new Error(t("managed.failed"));
      setRemoval(answer.plan);
    } catch (error) {
      setRemoval(undefined);
      setFailed(reason(error) || t("managed.failed"));
      setRetry({ kind: "removal" });
    } finally {
      setBusy(false);
    }
  };

  const confirmRemoval = async (): Promise<void> => {
    if (!removal || busy || !approvedRemoval) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    try {
      const answer = await api.setup.confirmManagedRemoval(removal.reviewSha256, true);
      setRemovalResult(answer);
      setApprovedRemoval(false);
      if (answer.complete) {
        setDone(answer.message || t("managed.doneRemoval"));
        setRemoval(undefined);
        await refresh();
      }
    } catch (error) {
      setRetry(undefined);
      setFailed(reason(error) || t("managed.changed"));
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const availableInstall = actionOf("install")?.available;
  const availableUpdate = actionOf("update")?.available;
  const availableRepair = actionOf("repair")?.available;
  const availableRollback = actionOf("rollback")?.available;
  const availableRemove = actionOf("remove")?.available;
  const recommended = status.suggestedVersion.trim();
  const offered = availableInstall
    ? recommended
    : availableUpdate && recommended !== "" && status.current?.version !== recommended ? recommended : "";
  const customValid = EXACT_TAG.test(customTag.trim());
  const pickedVersion = picked?.sourceId === chosenSource ? picked.version : "";
  const resolvedTag = customOpen ? (customValid ? customTag.trim() : "") : pickedVersion || offered;
  useEffect(() => {
    if (pickedVersion) releaseFormRef.current?.scrollIntoView({ block: "nearest" });
  }, [pickedVersion]);
  const releaseSourceName = sourceShortName(chosenSource, chosenSourceInfo?.name || chosenSource);
  const actionMode: Mode = availableInstall ? "install" : "update";
  const upToDate = availableUpdate && recommended !== "" && status.current?.version === recommended;
  const onlySource = status.sources.length === 1 ? status.sources[0] : undefined;
  const stateHint = status.state === State.NONE || status.state === State.INSTALLED || status.state === State.UNSUPPORTED
    ? t(`managed.stateHint.${stateKey(status.state)}`)
    : status.detail || t(`managed.stateHint.${stateKey(status.state)}`);
  const retryFailed = (): void => {
    const action = retry;
    if (!action || busy) return;
    setRetry(undefined);
    if (action.kind === "review") { void review(action.mode, action.version, action.repair); return; }
    if (action.kind === "rollback") { void reviewRollback(); return; }
    void reviewRemoval();
  };
  const openCustom = (): void => {
    setCustomTag(pickedVersion || offered);
    setPicked(undefined);
    setCustomOpen(true);
    setFailed("");
    setRetry(undefined);
    setAsked(undefined);
  };
  const closeCustom = (): void => {
    setCustomOpen(false);
    setCustomTag("");
    setPicked(undefined);
    setIntent((count) => count + 1);
    setFailed("");
    setRetry(undefined);
    setAsked(undefined);
  };
  const useChecked = (version: string, sourceId: string): void => {
    if (sourceId !== chosenSource || !EXACT_TAG.test(version)) return;
    setPicked({ version, sourceId });
    setCustomOpen(false);
    setCustomTag("");
    setFailed("");
    setRetry(undefined);
    setAsked(undefined);
  };

  return (
    <div className="managed">
      <Title>{status.state === State.NONE ? t("managed.title") : stateWord(status.state)}</Title>
      <p className="fine">{stateHint}</p>
      {!status.supported && status.targetOs ? <p className="fine">{t("managed.target", { os: status.targetOs, arch: status.targetArch })}</p> : null}
      {done ? <Note>{done}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
      {retry ? (
        <div className="acts managed-retry">
          <Press type="button" look="plain" small disabled={busy || !mayChange} onClick={retryFailed}>{t("managed.tryAgain")}</Press>
        </div>
      ) : null}

      {status.current ? (
        <Facts
          facts={[
            [t("managed.version"), status.current.version],
            status.current.revision && [t("managed.build"), short(status.current.revision)],
            status.current.manifestSha256 && [t("managed.identity"), short(status.current.manifestSha256)],
            status.current.binaryPath && [t("managed.where"), status.current.binaryPath],
            status.previous && [t("managed.previous"), `${status.previous.version} (${short(status.previous.manifestSha256)})`],
          ]}
        />
      ) : null}

      {availableInstall || availableUpdate ? (
        status.supported && api.target === LOCAL && status.sources.length > 0 ? (
          <ReleaseDiscovery
            sourceId={chosenSource}
            sourceName={releaseSourceName}
            profile="minimal"
            resetKey={`${customOpen ? "custom" : "picked"}:${customTag}:${intent}`}
            pinVersion={customOpen && customValid ? customTag.trim() : ""}
            selectedVersion={pickedVersion}
            disabled={busy}
            prominent={!resolvedTag}
            onUse={useChecked}
            check={(sourceId, profile, version, signal) => api.setup.checkRelease(sourceId, profile, version, { signal })}
          />
        ) : null
      ) : null}

      {status.sources.length ? (
        <div className="field">
          <p className="field-label">{t("managed.source")}</p>
          {status.sources.length > 1 ? (
            <Segments
              label={t("managed.source")}
              value={chosenSource}
              options={status.sources.map((source) => ({ id: source.id, name: sourceShortName(source.id, source.name) }))}
              onChange={(id) => { setSourceId(id); setPicked(undefined); setAsked(undefined); setRollback(undefined); setFailed(""); setRetry(undefined); }}
            />
          ) : (
            <p className="managed-source">{onlySource ? sourceShortName(onlySource.id, onlySource.name) : chosenSource}</p>
          )}
          <p className="fine">{chosenSourceInfo?.detail || sourceDetail(chosenSource, "")}</p>
        </div>
      ) : null}

      {availableInstall || availableUpdate ? (
        <>
          <form
            ref={releaseFormRef}
            className="field"
            onSubmit={(event) => {
              event.preventDefault();
              if (!resolvedTag) return;
              void review(actionMode, resolvedTag, false);
            }}
          >
            {pickedVersion && !customOpen ? (
              <>
                <p className="field-label">{t("releaseDiscovery.selectedRelease")}</p>
                <p className="managed-release-value"><code>{pickedVersion}</code></p>
                <p className="fine">{t("releaseDiscovery.selectedSource", { source: releaseSourceName })}</p>
              </>
            ) : null}
            {customOpen ? (
              <>
                <label htmlFor={fieldId}>{t("managed.releaseTag")}</label>
                <Input
                  id={fieldId}
                  type="text"
                  autoComplete="off"
                  spellCheck={false}
                  value={customTag}
                  placeholder={t("managed.tagPlaceholder")}
                  onChange={(event) => { setCustomTag(event.target.value); setPicked(undefined); setAsked(undefined); setFailed(""); setRetry(undefined); }}
                />
                <p className="fine">{t("managed.tagHint")}</p>
              </>
            ) : offered ? (
              <>
                <p className="field-label">{t(availableInstall ? "managed.recommendedRelease" : "managed.recommendedUpdate")}</p>
                <p className="managed-release-value"><code>{offered}</code></p>
                <p className="fine">{t("managed.recommendedFromRelease")}</p>
                {pickedVersion ? (
                  <div className="acts">
                    <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.useRecommended", { version: offered })}</Press>
                  </div>
                ) : null}
              </>
            ) : pickedVersion ? null : (
              <p className="fine">{upToDate ? t("managed.upToDate") : t("managed.noRecommended")}</p>
            )}
            <div className="acts">
              {resolvedTag !== "" ? (
                <Press type="submit" look="main" disabled={!mayChange || busy}>
                  {t(availableInstall ? "managed.reviewInstall" : "managed.reviewUpdate")}
                </Press>
              ) : null}
              {!customOpen && (offered || pickedVersion) ? (
                <Press type="button" look="quiet" small disabled={busy} onClick={openCustom}>{t("managed.useCustomTag")}</Press>
              ) : null}
              {customOpen && offered ? (
                <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.useRecommended", { version: offered })}</Press>
              ) : null}
              {customOpen && !offered ? (
                <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.cancel")}</Press>
              ) : null}
              {!offered && !pickedVersion && !customOpen ? (
                <Press type="button" look="plain" disabled={busy} onClick={openCustom}>{t(upToDate ? "managed.useCustomTag" : "managed.enterTag")}</Press>
              ) : null}
            </div>
          </form>
        </>
      ) : null}

      {availableRepair && status.current ? (
        <div className="acts">
          <Act look={availableUpdate ? "plain" : "main"} disabled={busy} onPress={() => { void review("repair", status.current?.version || "", true); }}>
            {t("managed.reviewRepair")}
          </Act>
        </div>
      ) : null}

      {availableRollback ? (
        <div className="acts">
          <Act look="plain" disabled={busy} onPress={() => { void reviewRollback(); }}>
            {t("managed.reviewRollback")}
          </Act>
        </div>
      ) : null}

      {availableRemove && !removal && !removalResult ? (
        <div className="acts">
          <Act look="plain" disabled={busy} onPress={() => { void reviewRemoval(); }}>{t("managed.reviewRemoval")}</Act>
        </div>
      ) : null}

      {status.actions.length ? (
        <details className="more" open={!availableInstall && !availableUpdate && !availableRepair && !availableRollback}>
          <summary>{t("managed.choices")}</summary>
          <ul className="list tight">
            {status.actions.map((action) => (
              <li key={action.id}>
                <Words name={t(`managed.action.${action.id}`)} note={action.available ? t(`managed.available.${action.id}`) : action.reason} />
              </li>
            ))}
          </ul>
        </details>
      ) : null}

      {asked ? (
        <section aria-label={t("managed.plan")}>
          <h2>{t("managed.plan")}</h2>
          <ManagedPlanFacts
            plan={asked.plan}
            mode={asked.mode}
            sourceName={sourceShortName(asked.sourceId, status.sources.find((one) => one.id === asked.sourceId)?.name || asked.sourceId)}
            sourceDetail={status.sources.find((one) => one.id === asked.sourceId)?.detail || sourceDetail(asked.sourceId, "")}
          />
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange} onPress={() => { void confirm(); }}>
              {t(`managed.confirm.${asked.mode}`)}
            </Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setAsked(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}

      {removal ? (
        <section aria-label={t("managed.removalTitle")}>
          <h2>{t("managed.removalTitle")}</h2>
          <p className="fine">{t("managed.removalHint")}</p>
          <Facts
            facts={[
              [t("managed.version"), removal.version],
              removal.manifestSha256 && [t("managed.identity"), short(removal.manifestSha256)],
              removal.installDir && [t("managed.where"), removal.installDir],
              removal.previousDir && [t("managed.previous"), removal.previousDir],
              removal.receiptPath && [t("managed.receipt"), removal.receiptPath],
              removal.removedBytes > 0n && [t("managed.removalReclaims"), size(removal.removedBytes)],
              removal.retainedBytes > 0n && [t("managed.retained"), size(removal.retainedBytes)],
              [t("managed.reviewDigest"), <code key="digest">{removal.reviewSha256}</code>],
            ]}
          />
          {removal.goes.length ? (
            <>
              <h3>{t("managed.removalGoes")}</h3>
              <ul className="list tight">{removal.goes.map((item) => <li key={item.detail}><Words name={item.label} note={sentence(item.detail)} /></li>)}</ul>
            </>
          ) : null}
          {removal.retained.length ? (
            <>
              <h3>{t("managed.removalRetained")}</h3>
              <ul className="list tight">{removal.retained.map((item) => <li key={item.detail}><Words name={item.label} note={sentence(item.detail)} /></li>)}</ul>
            </>
          ) : null}
          <label>
            <input type="checkbox" checked={approvedRemoval} onChange={(event) => { setApprovedRemoval(event.target.checked); }} />
            {t("managed.approveRemoval")}
          </label>
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange || !approvedRemoval} onPress={() => { void confirmRemoval(); }}>{t("managed.confirmRemoval")}</Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setRemoval(undefined); setRemovalResult(undefined); setApprovedRemoval(false); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}

      {removalResult ? (
        <section aria-label={t("managed.removalResult")}>
          <h2>{t("managed.removalResult")}</h2>
          <Note tone={removalResult.complete ? undefined : "bad"} icon={removalResult.complete ? "tick" : "mind"}>{removalResult.message}</Note>
          {removalResult.removed.length ? <ul className="list tight">{removalResult.removed.map((item) => <li key={item.detail}><Words name={item.label} note={sentence(item.detail)} /></li>)}</ul> : null}
          {removalResult.remaining.length ? <ul className="list tight">{removalResult.remaining.map((item) => <li key={item.detail}><Words name={item.label} note={sentence(item.detail)} /></li>)}</ul> : null}
          {removalResult.retained.length ? <ul className="list tight">{removalResult.retained.map((item) => <li key={item.detail}><Words name={item.label} note={sentence(item.detail)} /></li>)}</ul> : null}
          {removalResult.retryable ? (
            <div className="acts">
              <label>
                <input type="checkbox" checked={approvedRemoval} onChange={(event) => { setApprovedRemoval(event.target.checked); }} />
                {t("managed.approveRemovalRetry")}
              </label>
              <Act look="main" disabled={busy || !mayChange || !approvedRemoval} onPress={() => { void confirmRemoval(); }}>{t("managed.retryRemoval")}</Act>
            </div>
          ) : null}
        </section>
      ) : null}

      {rollback ? (
        <section aria-label={t("managed.rollbackTitle")}>
          <h2>{t("managed.rollbackTitle")}</h2>
          <p className="fine">{t("managed.rollbackHint")}</p>
          <Facts
            facts={[
              [t("managed.fromVersion"), `${rollback.currentVersion} (${short(rollback.currentManifestSha256)})`],
              [t("managed.toVersion"), `${rollback.previousVersion} (${short(rollback.previousManifestSha256)})`],
              [t("managed.reviewDigest"), <code key="digest">{rollback.reviewSha256}</code>],
            ]}
          />
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange} onPress={() => { void confirmRollback(); }}>{t("managed.confirmRollback")}</Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setRollback(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}

      {!availableInstall && !availableUpdate && !availableRepair && !availableRollback && status.state === State.NONE ? (
        <p className="fine">{t("managed.noSource")}</p>
      ) : null}
    </div>
  );
}

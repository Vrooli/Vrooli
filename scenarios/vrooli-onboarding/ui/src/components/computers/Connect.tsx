import {
  type GetManagedRuntimeResponse,
  type ManagedAction,
  type ManagedPlan,
  ManagedRuntimeState as State,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import type { JoinInvitation } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useManaged } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { sentence } from "../../lib/words";
import { ManagedPlanFacts, type ManagedPlanMode } from "../managed/Plan";
import { Act, Press, Segments } from "../pieces/controls";
import { Loaded, Note } from "../pieces/words";
import { WindowsPaths } from "./WindowsPaths";

interface Asked {
  mode: ManagedPlanMode;
  version: string;
  repair: boolean;
  sourceId: string;
  plan: ManagedPlan;
}

interface Retry {
  mode: ManagedPlanMode;
  version: string;
  repair: boolean;
  sourceId: string;
}

export interface ConnectProps {
  invitation: JoinInvitation;
  /** Rechecks the same invitation on this computer. It never starts a join. */
  onRecheck: () => Promise<boolean>;
}

/** Guided choice for the optional Bridge prerequisite: one reviewed managed bundle. */
export function Connect({ invitation, onRecheck }: ConnectProps) {
  const managed = useManaged();
  return (
    <Loaded query={managed} inside>
      {(status) => (
        <Guided
          status={status}
          invitation={invitation}
          onRecheck={onRecheck}
          refresh={async () => { await managed.refetch(); }}
        />
      )}
    </Loaded>
  );
}

function Guided({ status, invitation, onRecheck, refresh }: {
  status: GetManagedRuntimeResponse;
  invitation: JoinInvitation;
  onRecheck: () => Promise<boolean>;
  refresh: () => Promise<void>;
}) {
  const { setup } = useApi();
  const { mayChange } = useChange();
  const [sourceId, setSourceId] = useState("");
  const [asked, setAsked] = useState<Asked>();
  const [retry, setRetry] = useState<Retry>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const [done, setDone] = useState("");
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
  const currentVersion = status.current?.version ?? "";
  const matchesInvitation = currentVersion === invitation.releaseVersion;
  const canInstall = status.supported && status.state === State.NONE && actionOf("install")?.available === true;
  const canUpdate = status.supported && status.state === State.INSTALLED && currentVersion !== "" && !matchesInvitation && actionOf("update")?.available === true;
  const canRepair = status.supported && status.state === State.DAMAGED && matchesInvitation && actionOf("repair")?.available === true;
  const matchingInstalled = status.supported && status.state === State.INSTALLED && matchesInvitation;
  const mode: ManagedPlanMode | undefined = canInstall ? "install" : canUpdate ? "update" : canRepair ? "repair" : undefined;
  const unavailable = !status.supported ? (status.detail || t("managed.stateHint.unsupported"))
    : status.state === State.EXTERNAL ? (status.detail || t("managed.stateHint.external"))
      : status.state === State.UNSUPPORTED ? (status.detail || t("managed.stateHint.unsupported"))
        : status.sources.length === 0 ? t("managed.noSource")
          : !matchingInstalled && !mode
            ? (status.state === State.DAMAGED && currentVersion !== ""
              ? t("connect.repairFirst", { current: currentVersion, wanted: invitation.releaseVersion })
              : actionOf(status.state === State.NONE ? "install" : status.state === State.DAMAGED ? "repair" : "update")?.reason || status.detail || t("managed.noSource"))
            : "";

  const review = async (next: Retry): Promise<void> => {
    if (busy || !mayChange) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setDone("");
    try {
      const answer = await setup.reviewManaged(next.version, next.repair, next.sourceId);
      if (!answer.plan) throw new Error(t("managed.failed"));
      setAsked({ ...next, plan: answer.plan });
    } catch (error) {
      setAsked(undefined);
      setFailed(reason(error) || t("managed.failed"));
      setRetry(next);
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (): Promise<void> => {
    if (!asked || busy || !mayChange) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setDone("");
    try {
      await setup.confirmManaged(asked.version, asked.repair, asked.sourceId, asked.plan.reviewSha256);
      setAsked(undefined);
      setDone(t("connect.done"));
      await refresh();
      if (await onRecheck()) setDone(t("connect.doneChecked"));
    } catch (error) {
      setAsked(undefined);
      setFailed(reason(error) || t("managed.changed"));
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const recheck = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setDone("");
    try {
      if (await onRecheck()) setDone(t("connect.checked"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="connect" aria-label={t("connect.title")}>
      <h2>{t("connect.title")}</h2>
      <p className="fine">{t("connect.hint")}</p>
      {invitation.target === "windows" ? <WindowsPaths onThisComputer /> : null}
      {done ? <Note>{done}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
      {retry ? (
        <div className="acts">
          <Press type="button" look="plain" small disabled={busy || !mayChange} onClick={() => { void review(retry); }}>{t("managed.tryAgain")}</Press>
        </div>
      ) : null}
      {unavailable ? <Note icon="mind">{unavailable}</Note> : null}
      {matchingInstalled && !asked ? (
        <>
          <Note icon="lock">{t("connect.matching")}</Note>
          <div className="acts">
            <Press look="main" disabled={busy || !mayChange} onClick={() => { void recheck(); }}>{t("connect.check")}</Press>
          </div>
        </>
      ) : null}
      {mode && !matchingInstalled && !asked ? (
        <>
          {status.sources.length > 1 ? (
            <>
              <p className="field-label">{t("managed.source")}</p>
              <Segments
                label={t("managed.source")}
                value={chosenSource}
                options={status.sources.map((source) => ({ id: source.id, name: sourceShortName(source.id, source.name) }))}
                onChange={(id) => { setSourceId(id); setAsked(undefined); setRetry(undefined); setFailed(""); setDone(""); }}
              />
            </>
          ) : null}
          <p className="fine">{chosenSourceInfo?.detail || sourceDetail(chosenSource, "")}</p>
          <div className="acts">
            <Press look="main" disabled={busy || !mayChange} onClick={() => { void review({ mode, version: invitation.releaseVersion, repair: mode === "repair", sourceId: chosenSource }); }}>
              {t(`connect.review.${mode}`)}
            </Press>
          </div>
        </>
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
          <Note icon="lock">{t("connect.boundary")}</Note>
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange} onPress={() => { void confirm(); }}>{t(`connect.confirm.${asked.mode}`)}</Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setAsked(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}
    </section>
  );
}

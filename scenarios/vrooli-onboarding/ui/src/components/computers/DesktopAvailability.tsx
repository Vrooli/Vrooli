import { Code, ConnectError } from "@connectrpc/connect";
import {
  type CompanionBlocker,
  type CompanionChoicePlan,
  type CompanionChoiceStatus,
  CompanionChoiceState as ChoiceState,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useCompanionChoice } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { Act, Go, Press } from "../pieces/controls";
import { Facts, Note, Words } from "../pieces/words";

const shortDigest = (digest: string): string => (digest.length > 12 ? `${digest.slice(0, 12)}...` : digest);

const blockerText = (blocker: CompanionBlocker): string => {
  if (blocker.detail.trim() !== "") return blocker.detail;
  switch (blocker.code) {
    case "unsupported_platform": return t("availability.blocker.unsupportedPlatform");
    case "managed_connection_look_only": return t("availability.blocker.managedLookOnly");
    case "companion_not_verified": return t("availability.blocker.companionNotVerified");
    case "companion_not_installed": return t("availability.blocker.companionNotInstalled");
    case "companion_changed": return t("availability.blocker.companionChanged");
    case "agent_service_missing": return t("availability.blocker.serviceMissing");
    case "agent_service_not_user_scoped": return t("availability.blocker.serviceNotUser");
    case "agent_service_needs_attention": return t("availability.blocker.serviceAttention");
    case "policy_unreadable": return t("availability.blocker.policyUnreadable");
    default: return t("availability.blocker.generic");
  }
};

const stateWord = (status: CompanionChoiceStatus): string => {
  switch (status.state) {
    case ChoiceState.OFF: return t("availability.state.off");
    case ChoiceState.AVAILABLE: return t("availability.state.available");
    case ChoiceState.BLOCKED: return t(status.selected ? "availability.state.blockedOn" : "availability.state.blocked");
    case ChoiceState.UNSUPPORTED: return t("availability.state.unsupported");
    default: return t("availability.state.unknown");
  }
};

const stateHint = (status: CompanionChoiceStatus): string => {
  switch (status.state) {
    case ChoiceState.OFF: return t("availability.hint.off");
    case ChoiceState.AVAILABLE: return t("availability.hint.available");
    case ChoiceState.BLOCKED: return t("availability.hint.blocked");
    case ChoiceState.UNSUPPORTED: return t("availability.hint.unsupported");
    default: return t("availability.hint.unknown");
  }
};

const actionWord = (action: string): string => {
  switch (action) {
    case "enable": return t("availability.action.enable");
    case "disable": return t("availability.action.disable");
    case "no_change": return t("availability.action.noChange");
    case "blocked": return t("availability.action.blocked");
    default: return t("availability.action.unknown");
  }
};

const refusal = (error: unknown, work: "review" | "confirm"): string => {
  const code = ConnectError.from(error).code;
  if (code === Code.PermissionDenied || code === Code.Unauthenticated) return t("availability.onlyOwner");
  if (code === Code.FailedPrecondition || code === Code.Aborted || code === Code.NotFound) return t("availability.changed");
  return t(work === "review" ? "availability.reviewRefused" : "availability.confirmRefused");
};

function Blockers({ blockers }: { blockers: CompanionBlocker[] }) {
  if (!blockers.length) return null;
  return (
    <ul className="list tight availability-blockers">
      {blockers.map((blocker, at) => (
        <li key={`${blocker.code}-${at}`}>
          <Words name={blockerText(blocker)} note={blocker.setupPath} />
        </li>
      ))}
    </ul>
  );
}

/** Optional desktop availability, separate from joining and look-only invitations. */
export function DesktopAvailability() {
  const { target } = useApi();
  return (
    <section className="availability" aria-label={t("availability.title")}>
      <h2>{t("availability.title")}</h2>
      <p className="fine">{t("availability.explains")}</p>
      <p className="fine">{t("availability.depends")}</p>
      {target !== LOCAL ? <Note icon="mind">{t("availability.localOnly")}</Note> : <LocalChoice />}
    </section>
  );
}

function LocalChoice() {
  const { setup } = useApi();
  const { mayChange } = useChange();
  const query = useCompanionChoice();
  const [plan, setPlan] = useState<{ plan: CompanionChoicePlan; available: boolean }>();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [success, setSuccess] = useState("");

  const recheck = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    setSuccess("");
    try {
      await query.refetch();
    } finally {
      setBusy(false);
    }
  };

  const review = async (available: boolean): Promise<void> => {
    if (busy || !mayChange) return;
    setBusy(true);
    setFailure("");
    setSuccess("");
    setPlan(undefined);
    try {
      const answer = await setup.reviewCompanionChoice(available);
      if (!answer.plan) {
        setFailure(t("availability.reviewRefused"));
        await query.refetch();
        return;
      }
      if (answer.plan.grantsAccess) {
        setFailure(t("availability.grantsRefused"));
        await query.refetch();
        return;
      }
      setPlan({ plan: answer.plan, available });
    } catch (error) {
      setPlan(undefined);
      setFailure(refusal(error, "review"));
      await query.refetch();
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (): Promise<void> => {
    if (!plan || busy || !mayChange) return;
    const asked = plan;
    if (asked.plan.action !== "enable" && asked.plan.action !== "disable") return;
    setBusy(true);
    setFailure("");
    setSuccess("");
    try {
      const answer = await setup.confirmCompanionChoice(asked.available, asked.plan.reviewSha256);
      setPlan(undefined);
      const next = answer.status;
      if (!next) {
        setFailure(t("availability.confirmRefused"));
        await query.refetch();
        return;
      }
      if (asked.available) {
        if (next.selected && next.state === ChoiceState.AVAILABLE) setSuccess(t("availability.turnedOn"));
        else if (next.selected) setFailure(t("availability.turnedOnPending"));
        else setFailure(t("availability.notTurnedOn"));
      } else if (!next.selected) {
        setSuccess(t("availability.turnedOff"));
      } else {
        setFailure(t("availability.notTurnedOff"));
      }
      await query.refetch();
    } catch (error) {
      setPlan(undefined);
      setFailure(refusal(error, "confirm"));
      await query.refetch();
    } finally {
      setBusy(false);
    }
  };

  if (query.isLoading || (!query.data && !query.error)) return <p className="sub" role="status">{t("availability.loading")}</p>;
  if (query.error) {
    return (
      <>
        <Note tone="bad" icon="mind">{t("availability.unchecked")}</Note>
        <div className="acts"><Press type="button" look="plain" small disabled={busy} onClick={() => { void recheck(); }}>{t("act.tryAgain")}</Press></div>
      </>
    );
  }
  const status = query.data.status;
  if (!status) {
    return (
      <>
        <Note icon="mind">{t("availability.missing")}</Note>
        <div className="acts"><Press type="button" look="plain" small disabled={busy} onClick={() => { void recheck(); }}>{t("act.tryAgain")}</Press></div>
      </>
    );
  }
  const showTurnOn = status.canEnable && !status.selected;
  const showTurnOff = status.selected && status.canDisable;
  const showCompanionMissing = !status.companionVerified && status.blockers.length === 0 && status.supported;
  return (
    <>
      {status.supported && (
        <p className="fine">{t("availability.needsFull")} <Go to="/rules/full" target={LOCAL} className="textbutton">{t("windowsPaths.full")}</Go></p>
      )}
      {success ? <Note>{success}</Note> : null}
      {failure ? <Note tone="bad" icon="mind">{failure}</Note> : null}
      <Facts
        facts={[
          [t("availability.choice"), stateWord(status)],
          status.companionVerified && status.companionVersion && [
            t("availability.companion"),
            `${status.companionVersion}${status.companionSha256 ? ` (${shortDigest(status.companionSha256)})` : ""}`,
          ],
          status.releaseVersion && [t("availability.release"), status.releaseVersion],
          status.agentServiceInstalled && [
            t("availability.service"),
            `${status.agentServiceName || t("availability.serviceName")}: ${t(status.agentServiceRunning ? "availability.serviceRunning" : "availability.serviceStopped")}`,
          ],
          status.managedConnection && [t("availability.connection"), t("availability.managedLookOnly")],
        ]}
      />
      <p className="fine">{stateHint(status)}</p>
      <Blockers blockers={status.blockers} />
      {showCompanionMissing ? <Note icon="mind">{t("availability.needsCompanion")}</Note> : null}
      {!plan && (showTurnOn || showTurnOff) ? (
        <div className="acts">
          {showTurnOn ? (
            <Press look="main" disabled={busy || !mayChange} onClick={() => { void review(true); }}>{t("availability.reviewOn")}</Press>
          ) : null}
          {showTurnOff ? (
            <Press look="plain" disabled={busy || !mayChange} onClick={() => { void review(false); }}>{t("availability.reviewOff")}</Press>
          ) : null}
        </div>
      ) : null}
      {plan ? (
        <section aria-label={t("availability.plan")}>
          <h3>{t("availability.plan")}</h3>
          <Facts
            facts={[
              [t("availability.actionLabel"), actionWord(plan.plan.action)],
              plan.plan.summary && [t("availability.whatChanges"), plan.plan.summary],
              plan.plan.companionVerified && plan.plan.companionVersion && [
                t("availability.companion"),
                `${plan.plan.companionVersion}${plan.plan.companionSha256 ? ` (${shortDigest(plan.plan.companionSha256)})` : ""}`,
              ],
              [t("availability.restartService"), t(plan.plan.restartsAgentService ? "availability.restarts" : "availability.noRestart")],
              plan.plan.requiresLocalOwnerPrompt && [t("availability.localApproval"), t("availability.localApprovalNeeded")],
              [t("availability.grantsAccess"), t("availability.noAccess")],
              plan.plan.reviewSha256 && [t("availability.decision"), <code key="digest">{plan.plan.reviewSha256}</code>],
            ]}
          />
          <Blockers blockers={plan.plan.blockers} />
          {plan.plan.action === "enable" || plan.plan.action === "disable" ? (
            <>
              <Note icon="lock">{t("availability.boundary")}</Note>
              {plan.plan.action === "disable" ? <Note icon="mind">{t("availability.disableBoundary")}</Note> : null}
              <div className="acts">
                <Act look="main" disabled={busy || !mayChange} onPress={() => { void confirm(); }}>{t(`availability.confirm.${plan.plan.action}`)}</Act>
                <Press type="button" look="quiet" small disabled={busy} onClick={() => { setPlan(undefined); setFailure(""); }}>{t("act.leaveIt")}</Press>
              </div>
            </>
          ) : (
            <div className="acts">
              <Press type="button" look="plain" disabled={busy} onClick={() => { setPlan(undefined); void recheck(); }}>{t("availability.checkAgain")}</Press>
            </div>
          )}
        </section>
      ) : null}
    </>
  );
}

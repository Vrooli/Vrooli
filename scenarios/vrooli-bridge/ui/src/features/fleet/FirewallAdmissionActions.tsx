import { useEffect, useRef, useState } from "react";
import type { TFunction } from "i18next";

import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { BridgeFirewallAction, BridgeFirewallActionResult, BridgeFirewallCandidateOrigin, BridgeReadiness } from "../../api/readiness";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { ApiError } from "../../api/client";
import { useBridgeFirewallActionMutation } from "./queries";

type Confirmation = {
  candidate: string;
  origin: string;
  title: string;
  description: string;
  confirmLabel: string;
  destructive?: boolean;
  run: () => void;
};

type ObservedFirewall = {
  available: boolean;
  active: boolean;
  rule_found: boolean;
  managed?: boolean;
};

// Keep the input in sync with the machine join policy. Only a dotted
// private IPv4 address can identify the source of a LAN firewall rule.
function isPrivateLanAddress(value: string): boolean {
  const parts = value.split(".");
  if (parts.length !== 4 || !parts.every((part) => /^(0|[1-9]\d{0,2})$/.test(part) && Number(part) <= 255)) return false;
  const [first, second = -1] = parts.map(Number);
  return first === 10 || (first === 172 && second >= 16 && second <= 31) || (first === 192 && second === 168);
}

/**
 * Owner-gated firewall controls shared by the fleet readiness card and the
 * machine-side join flow. The server pins the rule to one candidate IP and
 * Bridge port 18767; this surface only collects explicit confirmation and
 * reports observed state that is source-bound to the exact address being
 * reviewed, either by readiness.firewall.candidate_ip or by the subject of a
 * verified/action response.
 */
export function FirewallAdmissionActions({
  candidateIP,
  firewall,
  resetKey = "",
  candidateOrigin,
}: {
  candidateIP: string;
  firewall?: BridgeReadiness["firewall"];
  resetKey?: string;
  candidateOrigin?: BridgeFirewallCandidateOrigin;
}) {
  const { t } = useTranslation();
  const action = useBridgeFirewallActionMutation();
  const reset = typeof action.reset === "function" ? action.reset : undefined;
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const candidate = candidateIP.trim();
  const origin = candidateOrigin ?? "";

  const fingerprint = [
    resetKey,
    origin,
    candidate,
    firewall?.available === true ? "1" : "0",
    firewall?.inspectable === true ? "1" : "0",
    firewall?.active === true ? "1" : "0",
    firewall?.rule_found === true ? "1" : "0",
    firewall?.managed === false ? "0" : firewall?.managed === true ? "1" : "",
    firewall?.broker_available === true ? "1" : "0",
    firewall?.broker_status ?? "",
    firewall?.candidate_ip ?? "",
  ].join("|");
  const lastFingerprint = useRef(fingerprint);
  useEffect(() => {
    if (action.isPending || lastFingerprint.current === fingerprint) return;
    lastFingerprint.current = fingerprint;
    reset?.();
    setConfirmation(null);
  }, [action.isPending, fingerprint, reset]);

  if (!firewall) return null;

  const variablesMatch = Boolean(
    action.variables
      && action.variables.candidateIP === candidate
      && (action.variables.candidateOrigin ?? "") === origin,
  );
  const actionForCandidate = variablesMatch ? action.data : undefined;
  const actionStatus = actionForCandidate?.status;
  const actionSubjectIP = actionForCandidate?.subject?.candidate_ip?.trim() ?? "";
  const actionScoped = Boolean(actionForCandidate) && actionSubjectIP === candidate && candidate !== "";
  const unavailableResult = actionStatus === "unavailable" || actionForCandidate?.code === "ufw_unavailable";
  const mutationEvidence = actionScoped && actionForCandidate?.evidence
    && actionStatus !== "preview"
    && actionStatus !== "failed"
    && !unavailableResult
    ? actionForCandidate.evidence
    : undefined;
  const hasReadinessEvidence = firewall.available
    || firewall.inspectable
    || firewall.active
    || firewall.privileged
    || Boolean(firewall.broker_status);
  const readinessCandidate = firewall.candidate_ip?.trim() ?? "";
  const readinessScoped = Boolean(candidate) && readinessCandidate === candidate;
  const observed: ObservedFirewall | undefined = mutationEvidence
    ? {
        available: mutationEvidence.available,
        active: mutationEvidence.active,
        rule_found: mutationEvidence.rule_found,
        managed: mutationEvidence.managed,
      }
    : readinessScoped && hasReadinessEvidence
      ? {
          available: firewall.available,
          active: firewall.active,
          rule_found: firewall.rule_found,
          managed: firewall.managed,
        }
      : undefined;

  const resultMessage = actionScoped ? actionResultMessage(actionForCandidate, candidate, t) : null;
  const result = resultMessage
    ? <p role="status" className="mt-1 text-xs text-app-muted-foreground">{resultMessage}</p>
    : null;
  const conditionMessage = (message: string) => (
    <p data-testid={selectors.fleet.firewall.message} role="status" className="mt-1 text-xs text-app-muted-foreground">
      {message}
    </p>
  );
  const mutateAction = (nextAction: BridgeFirewallAction, confirm = false) => {
    action.mutate({
      action: nextAction,
      candidateIP: candidate,
      confirm,
      ...(candidateOrigin ? { candidateOrigin } : {}),
    });
  };
  const checkAgain = (
    <Button
      size="sm"
      type="button"
      variant="secondary"
      disabled={action.isPending}
      onClick={() => mutateAction("verify")}
    >
      {t(strings.fleet.bridgeReadinessVerify)}
    </Button>
  );

  if (unavailableResult) {
    return conditionMessage(t(strings.fleet.bridgeReadinessNoFirewall));
  }
  if (candidateOrigin === "machine" && candidate && !isPrivateLanAddress(candidate)) {
    return conditionMessage(t(strings.fleet.join.machinePublicAddressUnsupported, { source: candidate }));
  }
  // A failed check supersedes older observations for this address. A lost
  // reply to an owner action also needs a fresh check before a second attempt.
  if (variablesMatch && (action.error || actionStatus === "failed")) {
    const status = action.error instanceof ApiError ? action.error.status : undefined;
    const operation = action.variables?.action;
    const message = status === 401 ? strings.errors.unauthenticated
      : status === 403 ? strings.errors.permission_denied
      : operation === "allow" || operation === "revoke" ? strings.fleet.bridgeReadinessActionFailed
      : strings.fleet.bridgeReadinessCheckFailed;
    return (
      <div data-testid={selectors.fleet.firewall.actions}>
        <p className="text-xs text-app-danger" role="alert">{t(message)}</p>
        <div className="mt-2">{checkAgain}</div>
      </div>
    );
  }
  if (!observed) {
    if (firewall.broker_status === "unavailable" && !firewall.available) {
      return conditionMessage(t(strings.fleet.bridgeReadinessNoFirewall));
    }
    if (!firewall.broker_available) return conditionMessage(t(strings.fleet.bridgeReadinessBrokerUnavailable));
    if (firewall.available && firewall.inspectable && !firewall.active) {
      return conditionMessage(t(strings.fleet.bridgeReadinessInactive));
    }
    if (!candidate) return conditionMessage(t(strings.fleet.firewall.enterIP));
    return (
      <div data-testid={selectors.fleet.firewall.actions}>
        <p data-testid={selectors.fleet.firewall.observed} role="status" className="text-xs text-app-foreground">
          {t(strings.fleet.bridgeReadinessNotChecked, { source: candidate })}
        </p>
        <div className="mt-2 flex flex-wrap gap-2">{checkAgain}</div>
        {result}
      </div>
    );
  }
  if (!observed.available) {
    if (firewall.broker_status === "unavailable" || actionStatus === "unavailable") {
      return conditionMessage(t(strings.fleet.bridgeReadinessNoFirewall));
    }
    if (!firewall.broker_available) return conditionMessage(t(strings.fleet.bridgeReadinessBrokerUnavailable));
    return (
      <div>
        {conditionMessage(t(strings.fleet.bridgeReadinessUninspectable))}
        <div className="mt-2 flex flex-wrap gap-2">{checkAgain}</div>
      </div>
    );
  }
  if (!mutationEvidence && !firewall.inspectable) {
    return (
      <div>
        {conditionMessage(t(strings.fleet.bridgeReadinessUninspectable))}
        {firewall.broker_available && candidate ? <div className="mt-2 flex flex-wrap gap-2">{checkAgain}</div> : null}
      </div>
    );
  }
  if (!observed.active) {
    return conditionMessage(t(strings.fleet.bridgeReadinessInactive));
  }
  if (!firewall.broker_available) return conditionMessage(t(strings.fleet.bridgeReadinessBrokerUnavailable));
  if (!candidate) return conditionMessage(t(strings.fleet.firewall.enterIP));

  const allowed = observed.rule_found;
  const unmanaged = allowed && observed.managed === false;
  const actionLabel = allowed ? strings.fleet.bridgeReadinessRevoke : strings.fleet.bridgeReadinessAllow;
  const unmanagedMessage = t(strings.fleet.bridgeReadinessRevokeUnmanaged);
  return (
    <div data-testid={selectors.fleet.firewall.actions}>
      <p data-testid={selectors.fleet.firewall.observed} role="status" className="text-xs font-medium text-app-foreground">
        {allowed
          ? t(strings.fleet.bridgeReadinessObservedAllowed, { source: candidate })
          : t(strings.fleet.bridgeReadinessObservedBlocked, { source: candidate })}
      </p>
      {allowed ? (
        <p className="mt-1 text-[0.65rem] text-app-muted-foreground">
          {t(strings.fleet.bridgeReadinessAllowedNote, { source: candidate })}
        </p>
      ) : null}
      {unmanaged && resultMessage !== unmanagedMessage ? (
        <p className="mt-1 text-[0.65rem] text-app-muted-foreground">{unmanagedMessage}</p>
      ) : null}
      <div className="mt-2 flex flex-wrap gap-2">
        <Button
          size="sm"
          type="button"
          variant="secondary"
          disabled={action.isPending}
          onClick={() => mutateAction("preview")}
        >
          {t(strings.fleet.bridgeReadinessPreview)}
        </Button>
        {checkAgain}
        {!unmanaged ? (
          <Button
            size="sm"
            type="button"
            variant={allowed ? "secondary" : undefined}
            disabled={action.isPending}
            onClick={() =>
              setConfirmation(
                allowed
                  ? {
                      candidate,
                      origin,
                      title: t(strings.fleet.bridgeReadinessRevokeTitle),
                      description: t(strings.fleet.bridgeReadinessRevokeConfirm, { source: candidate }),
                      confirmLabel: t(strings.fleet.bridgeReadinessRevoke),
                      destructive: true,
                      run: () => mutateAction("revoke", true),
                    }
                  : {
                      candidate,
                      origin,
                      title: t(strings.fleet.bridgeReadinessAllowTitle, { source: candidate }),
                      description: t(strings.fleet.bridgeReadinessAllowConfirm, { source: candidate }),
                      confirmLabel: t(strings.fleet.bridgeReadinessAllow),
                      run: () => mutateAction("allow", true),
                    },
              )
            }
          >
            {t(actionLabel)}
          </Button>
        ) : null}
      </div>
      {result}
      <AlertDialog
        open={confirmation !== null}
        title={confirmation?.title ?? "Confirm action"}
        description={confirmation?.description ?? ""}
        destructive={confirmation?.destructive}
        onCancel={() => setConfirmation(null)}
        onConfirm={() => {
          if (confirmation && confirmation.candidate === candidate && confirmation.origin === origin) {
            confirmation.run();
          }
          setConfirmation(null);
        }}
        confirmLabel={confirmation?.confirmLabel}
      />
    </div>
  );
}

function actionResultMessage(
  result: BridgeFirewallActionResult | undefined,
  candidate: string,
  t: TFunction,
): string | null {
  if (!result) return null;
  switch (result.status) {
    case "preview":
      return t(strings.fleet.bridgeReadinessActionPreview, { source: candidate });
    case "changed":
      return t(strings.fleet.bridgeReadinessActionChanged);
    case "already_present":
      return t(strings.fleet.bridgeReadinessActionAlreadyPresent);
    case "verified":
      if (result.action === "bridge.ufw.revoke" && result.evidence?.managed === false && result.evidence.rule_found) {
        return t(strings.fleet.bridgeReadinessRevokeUnmanaged);
      }
      return t(strings.fleet.bridgeReadinessActionVerified);
    case "failed":
      return t(strings.fleet.bridgeReadinessActionFailed);
    case "unavailable":
      return t(strings.fleet.bridgeReadinessActionUnavailable);
    default:
      return t(strings.fleet.bridgeReadinessActionResult, { status: result.status });
  }
}

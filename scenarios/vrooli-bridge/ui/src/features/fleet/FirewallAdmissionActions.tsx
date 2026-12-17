import { useState } from "react";

import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { BridgeReadiness } from "../../api/readiness";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { useBridgeFirewallActionMutation } from "./queries";

type Confirmation = {
  title: string;
  description: string;
  confirmLabel: string;
  destructive?: boolean;
  run: () => void;
};

/**
 * Owner-gated firewall controls shared by the fleet readiness card and the
 * machine-side join flow. The server pins the rule to one candidate IP and
 * Bridge port 18767; this surface only collects explicit confirmation.
 */
export function FirewallAdmissionActions({
  candidateIP,
  firewall,
}: {
  candidateIP: string;
  firewall?: BridgeReadiness["firewall"];
}) {
  const { t } = useTranslation();
  const action = useBridgeFirewallActionMutation();
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const candidate = candidateIP.trim();

  if (!firewall) return null;
  if (!firewall.broker_available) {
    return <p className="mt-1 text-app-muted-foreground">{t(strings.fleet.bridgeReadinessBrokerUnavailable)}</p>;
  }
  if (!candidate) {
    return <p className="mt-1 text-app-muted-foreground">{t(strings.fleet.firewall.enterIP)}</p>;
  }

  return (
    <div data-testid={selectors.fleet.firewall.actions}>
      <div className="mt-2 flex flex-wrap gap-2">
        <Button
          size="sm"
          type="button"
          variant="secondary"
          disabled={action.isPending}
          onClick={() => action.mutate({ action: "preview", candidateIP: candidate, confirm: false })}
        >
          {t(strings.fleet.bridgeReadinessPreview)}
        </Button>
        <Button
          size="sm"
          type="button"
          disabled={action.isPending}
          onClick={() => action.mutate({ action: "verify", candidateIP: candidate, confirm: false })}
        >
          {t(strings.fleet.bridgeReadinessVerify)}
        </Button>
        <Button
          size="sm"
          type="button"
          disabled={action.isPending}
          onClick={() =>
            setConfirmation({
              title: t(strings.fleet.bridgeReadinessAllow),
              description: t(strings.fleet.bridgeReadinessAllowConfirm, { source: candidate }),
              confirmLabel: t(strings.fleet.bridgeReadinessAllow),
              run: () => action.mutate({ action: "allow", candidateIP: candidate, confirm: true }),
            })
          }
        >
          {t(strings.fleet.bridgeReadinessAllow)}
        </Button>
        {firewall.rule_found ? (
          <Button
            size="sm"
            type="button"
            variant="secondary"
            disabled={action.isPending}
            onClick={() =>
              setConfirmation({
                title: t(strings.fleet.bridgeReadinessRevoke),
                description: t(strings.fleet.bridgeReadinessRevokeConfirm, { source: candidate }),
                confirmLabel: t(strings.fleet.bridgeReadinessRevoke),
                destructive: true,
                run: () => action.mutate({ action: "revoke", candidateIP: candidate, confirm: true }),
              })
            }
          >
            {t(strings.fleet.bridgeReadinessRevoke)}
          </Button>
        ) : null}
      </div>
      {action.data ? (
        <p className="mt-1 text-app-muted-foreground">{t(strings.fleet.bridgeReadinessActionResult, { status: action.data.status })}</p>
      ) : null}
      {action.error ? <p role="alert" className="mt-1 text-app-danger">{errorMessage(action.error, t)}</p> : null}
      <AlertDialog
        open={confirmation !== null}
        title={confirmation?.title ?? "Confirm action"}
        description={confirmation?.description ?? ""}
        destructive={confirmation?.destructive}
        onCancel={() => setConfirmation(null)}
        onConfirm={() => {
          confirmation?.run();
          setConfirmation(null);
        }}
        confirmLabel={confirmation?.confirmLabel}
      />
    </div>
  );
}

import type { CredentialResourceStatus } from "../../lib/api";
import { percentage } from "../../lib/formatters";
import type { Intent } from "../../lib/constants";
import { SeverityBadge } from "./SeverityBadge";
import { Button } from '@vrooli/react-component-library/Button/2';

export const SecretsRow = ({
  status,
  onOpenResource
}: {
  status: CredentialResourceStatus;
  onOpenResource?: (resourceName: string, secretKey?: string) => void;
}) => {
  const configuredPercent = percentage(status.secrets_found, status.secrets_total);
  const missingCount = status.secrets_missing ?? 0;
  const tone: Intent =
    status.health_status === "healthy"
      ? "good"
      : status.health_status === "critical"
      ? "danger"
      : status.health_status === "degraded"
      ? "warn"
      : "info";
  const progressColor =
    tone === "good"
      ? "bg-app-success"
      : tone === "warn"
      ? "bg-app-warning"
      : tone === "danger"
      ? "bg-app-danger"
      : "bg-app-info";

  return (
    <div className="flex items-center justify-between rounded-xl border border-app-foreground/5 bg-app-foreground/5 px-4 py-3">
      <div>
        <p className="text-sm font-semibold text-app-foreground">{status.resource_name}</p>
        <p className="text-xs text-app-foreground/70">{status.secrets_found}/{status.secrets_total} configured</p>
        {missingCount > 0 ? (
          <p className="text-[11px] text-app-warning">Missing {missingCount} secret{missingCount !== 1 ? "s" : ""}</p>
        ) : null}
      </div>
      <div className="flex w-1/2 flex-col items-end gap-2">
        <div className="h-2 w-full rounded-full bg-app-foreground/10">
          <div className={`h-2 rounded-full ${progressColor}`} style={{ width: `${configuredPercent}%` }} />
        </div>
        <div className="flex items-center gap-2 text-sm">
          <span>{configuredPercent}% ready</span>
          <SeverityBadge severity={status.health_status} />
        </div>
        {onOpenResource && missingCount > 0 ? (
          <Button
            size="sm"
            variant="secondary"
            className="text-[11px]"
            onClick={() => onOpenResource(status.resource_name)}
           data-style-background="transparent">
            Open Workbench
          </Button>
        ) : null}
      </div>
    </div>
  );
};

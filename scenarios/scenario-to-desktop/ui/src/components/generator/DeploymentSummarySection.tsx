import { Button } from "@vrooli/react-component-library/Button/2";
import {
  findDeploymentOption,
  findServerTypeOption,
  type DeploymentMode,
  type ServerType,
} from "../../domain/deployment";

interface DeploymentSummarySectionProps {
  deploymentMode: DeploymentMode;
  serverType: ServerType;
  onOpenDeploymentModal: () => void;
}

export function DeploymentSummarySection({
  deploymentMode,
  serverType,
  onOpenDeploymentModal,
}: DeploymentSummarySectionProps) {
  const deployment = findDeploymentOption(deploymentMode);
  const server = findServerTypeOption(serverType);

  return (
    <div className="rounded-lg border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/60 p-4">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <div>
            <p className="text-xs uppercase tracking-wide text-app-muted-foreground">
              Deployment intent
            </p>
            <p className="text-sm font-semibold text-[color:var(--color-neutral-slate-100)]">
              {deployment.label}
            </p>
            <p className="text-xs text-app-muted-foreground">{deployment.description}</p>
          </div>
          <div>
            <p className="text-xs uppercase tracking-wide text-app-muted-foreground">
              Data source
            </p>
            <p className="text-sm font-semibold text-[color:var(--color-neutral-slate-100)]">
              {server.label}
            </p>
            <p className="text-xs text-app-muted-foreground">{server.description}</p>
          </div>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onOpenDeploymentModal}
         shape="square">
          Choose deployment
        </Button>
      </div>
    </div>
  );
}

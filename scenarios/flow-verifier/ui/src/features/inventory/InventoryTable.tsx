import { Link } from "react-router-dom";

import type { FlowSummary, RunRow } from "../../api/inventory";
import { ArtifactStatusPill } from "../artifacts/ArtifactStatusPill";
import { useTranslation } from "../../i18n";
import { ROUTES } from "../../routes.generated";

import { Button } from "@vrooli/react-component-library/Button/2";
import { DataTable } from "@vrooli/react-component-library/DataTable/1";
interface Props {
  flows: FlowSummary[];
  latestByFlow: Map<string, RunRow>;
  onVerifyOne: (flow: FlowSummary) => void;
  verifyingFlowId?: string;
  anyPending: boolean;
}

function statusTone(status?: string): string {
  if (status === "passed") return "bg-app-success/15 text-app-success";
  if (status === "failed") return "bg-app-danger/15 text-app-danger";
  if (status === "error") return "bg-app-warning/15 text-app-warning";
  return "bg-app-surface-muted text-app-muted-foreground";
}

export function InventoryTable({
  flows,
  latestByFlow,
  onVerifyOne,
  verifyingFlowId,
  anyPending,
}: Props) {
  const { t } = useTranslation();
  const columns = [
    {
      id: "flow",
      header: t("inventory.colFlow", { defaultValue: "Flow" }),
      accessor: (flow: FlowSummary) => (
        <div data-testid={`inventory-row-${flow.flowId}`}>
          <Link
            data-testid={`inventory-link-${flow.flowId}`}
            to={flow.scenarioId
              ? `${ROUTES.flowDetail(encodeURIComponent(flow.flowId))}?scenario=${encodeURIComponent(flow.scenarioId)}`
              : ROUTES.flowDetail(encodeURIComponent(flow.flowId))}
            className="text-app-primary hover:underline"
          >{flow.flowId}</Link>
        </div>
      ),
      sortValue: (flow: FlowSummary) => flow.flowId,
    },
    {
      id: "scenario",
      header: t("inventory.colScenario", { defaultValue: "Scenario" }),
      accessor: (flow: FlowSummary) => flow.scenarioId ? (
        <Link to={ROUTES.scenarioDetail(encodeURIComponent(flow.scenarioId))} className="text-xs text-app-muted-foreground hover:underline">
          {flow.scenarioId}
        </Link>
      ) : "—",
    },
    { id: "language", header: t("inventory.colLang", { defaultValue: "Lang" }), accessor: (flow: FlowSummary) => flow.language },
    {
      id: "status",
      header: t("inventory.colStatus", { defaultValue: "Last status" }),
      accessor: (flow: FlowSummary) => {
        const last = latestByFlow.get(flow.flowId);
        const status = last?.status ?? "none";
        const needsGenerate = last?.status === "failed" && ["missing_artifacts", "stale_artifacts"].includes(last.failureReason ?? "");
        return needsGenerate ? <ArtifactStatusPill status="needs_generate" testId={`inventory-status-${flow.flowId}`} /> : (
          <span data-testid={`inventory-status-${flow.flowId}`} className={`inline-flex items-center rounded-pill px-2.5 py-0.5 text-xs font-medium ${statusTone(last?.status)}`}>
            {status === "none" ? "—" : status}
          </span>
        );
      },
    },
    {
      id: "finishedAt",
      header: t("inventory.colWhen", { defaultValue: "When" }),
      accessor: (flow: FlowSummary) => {
        const last = latestByFlow.get(flow.flowId);
        return last ? new Date(last.finishedAt).toLocaleString() : "";
      },
    },
    {
      id: "actions",
      header: t("inventory.colActions", { defaultValue: "Actions" }),
      accessor: (flow: FlowSummary) => (
        <Button
          type="button"
          data-testid={`inventory-verify-${flow.flowId}`}
          onClick={() => onVerifyOne(flow)}
          disabled={anyPending}
          variant="secondary"
          size="sm"
          shape="square"
        >
          {verifyingFlowId === flow.flowId
            ? t("inventory.verifyingOne", { defaultValue: "Verifying…" })
            : t("inventory.verifyOne", { defaultValue: "Verify" })}
        </Button>
      ),
    },
  ];

  return (
    <div className="overflow-x-auto rounded-panel border border-app-border bg-app-surface">
      <DataTable
        rows={flows}
        columns={columns}
        getRowKey={(flow) => flow.flowId}
        caption={t("inventory.tableCaption", { defaultValue: "Verified flows" })}
        tableTestId="inventory-table"
        hideQueryControls
        hideDensityControl
      />
    </div>
  );
}

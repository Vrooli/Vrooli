import { Link } from "react-router-dom";
import { AlertTriangle } from "lucide-react";
import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";

import type { ScenarioSummary } from "../../api/scenarios";
import { useTranslation } from "../../i18n";
import { ROUTES } from "../../routes.generated";

interface Props {
  scenarios: ScenarioSummary[];
  selectedIds: Set<string>;
  onToggleOne: (id: string) => void;
  onToggleAll: (selectAll: boolean) => void;
}

export function ScenarioTable({ scenarios, selectedIds, onToggleOne, onToggleAll }: Props) {
  const { t } = useTranslation();
  const columns: DataTableColumn<ScenarioSummary>[] = [
    {
      id: "scenario",
      header: t("scenarios.col.name", { defaultValue: "Scenario" }),
      accessor: (scenario) => (
        <div>
          <Link
            to={ROUTES.scenarioDetail(encodeURIComponent(scenario.id))}
            data-testid={`scenario-link-${scenario.id}`}
            className="font-medium text-app-primary hover:underline"
          >
            {scenario.displayName}
          </Link>
          <div className="font-mono text-xs text-app-muted-foreground">{scenario.id}</div>
        </div>
      ),
    },
    {
      id: "flows",
      header: t("scenarios.col.flows", { defaultValue: "Flows" }),
      accessor: (scenario) => scenario.discoveryError ? (
        <span data-testid={`scenario-row-error-${scenario.id}`} role="status" className="inline-flex items-center gap-1 text-app-danger">
          <AlertTriangle className="h-3 w-3" />{scenario.discoveryError}
        </span>
      ) : <span data-testid={`scenario-row-flowcount-${scenario.id}`}>{scenario.flowCount}</span>,
    },
    {
      id: "description",
      header: t("scenarios.col.description", { defaultValue: "Description" }),
      accessor: (scenario) => scenario.description ?? "—",
      mobileHidden: true,
    },
    {
      id: "path",
      header: t("scenarios.col.path", { defaultValue: "Path" }),
      accessor: (scenario) => <span className="font-mono text-xs">{scenario.path}</span>,
      mobileHidden: true,
    },
  ];

  return (
    <DataTable
      rows={scenarios}
      columns={columns}
      getRowKey={(scenario) => scenario.id}
      caption={t("scenarios.tableCaption", { defaultValue: "Scenarios" })}
      tableTestId="scenario-table"
      enableSelection
      selectionLabel="scenarios"
      selectedRowKeys={[...selectedIds]}
      onSelectedRowKeysChange={(keys) => {
        const next = new Set(keys);
        const changed = scenarios.filter((scenario) => selectedIds.has(scenario.id) !== next.has(scenario.id));
        if (changed.length > 1) onToggleAll(next.size > 0);
        else if (changed[0]) onToggleOne(changed[0].id);
      }}
      emptyMessage={t("scenarios.noMatches", { defaultValue: "No scenarios found." })}
      hideQueryControls
      hideDensityControl
    />
  );
}

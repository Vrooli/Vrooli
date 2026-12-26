import { Button } from "@vrooli/react-component-library/Button/2";
import { DataTable } from "@vrooli/react-component-library/DataTable/1";

import { StatusPill } from "../cards/StatusPill";
import { selectors } from "../../consts/selectors";
import { formatRelative } from "../../lib/formatters";
import type { ScenarioDirectoryEntry } from "../../hooks/useScenarios";

interface ScenarioTableProps {
  scenarios: ScenarioDirectoryEntry[];
  onScenarioClick: (scenarioName: string) => void;
  onRunClick: (scenario: ScenarioDirectoryEntry) => void;
  isLoading?: boolean;
}

export function ScenarioTable({ scenarios, onScenarioClick, onRunClick, isLoading }: ScenarioTableProps) {
  return (
    <DataTable
      rows={scenarios}
      columns={[
        {
          id: "scenario",
          header: "Scenario",
          accessor: (scenario) => (
            <div data-testid={`test-genie-scenario-row-${scenario.scenarioName}`}>
              <Button variant="ghost" shape="square" size="sm" onClick={() => onScenarioClick(scenario.scenarioName)}>
                {scenario.scenarioName}
              </Button>
              {scenario.scenarioDescription && <p className="text-xs text-slate-400 line-clamp-1">{scenario.scenarioDescription}</p>}
            </div>
          ),
          sortValue: (scenario) => scenario.scenarioName,
          searchValue: (scenario) => scenario.scenarioName,
        },
        {
          id: "status",
          header: "Status",
          accessor: (scenario) => <StatusPill status={scenario.scenarioStatus ?? "unknown"} />,
          sortValue: (scenario) => scenario.scenarioStatus ?? "",
        },
        {
          id: "lastRun",
          header: "Last Run",
          accessor: (scenario) => scenario.lastExecutionAt
            ? `${scenario.lastExecutionSuccess ? "Passed" : "Failed"} ${formatRelative(scenario.lastExecutionAt)}`
            : "No runs",
          sortValue: (scenario) => scenario.lastExecutionAt ?? "",
        },
        {
          id: "lastFailure",
          header: "Last Failure",
          accessor: (scenario) => scenario.lastFailureAt ? formatRelative(scenario.lastFailureAt) : "—",
          sortValue: (scenario) => scenario.lastFailureAt ?? "",
        },
      ]}
      getRowKey={(scenario) => scenario.scenarioName}
      caption="Tracked scenarios"
      tableTestId={selectors.runs.scenarioTable}
      searchLabel="Search scenarios"
      searchPlaceholder="Search scenarios..."
      emptyMessage={isLoading ? "Loading scenarios…" : "No scenarios have been tracked yet."}
      emptyDetail={isLoading ? "" : "Run tests to populate this table."}
      defaultDensity="compact"
      hideDensityControl
      rowActions={[{ id: "run", label: "Run", onSelect: onRunClick }]}
    />
  );
}

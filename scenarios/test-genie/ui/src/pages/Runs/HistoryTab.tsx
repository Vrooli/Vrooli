import { HistoryTable } from "../../components/tables/HistoryTable";
import { useExecutions } from "../../hooks/useExecutions";
import { useUIStore } from "../../stores/uiStore";
import type { SuiteExecutionResult } from "../../lib/api";

export function HistoryTab() {
  const { executions, isLoading } = useExecutions(20);
  const {
    navigateToScenarioDetail,
    applyFocusScenario,
    setExecutionForm
  } = useUIStore();

  const handleRerunClick = (execution: SuiteExecutionResult) => {
    applyFocusScenario(execution.scenarioName);
    setExecutionForm({
      scenarioName: execution.scenarioName,
      preset: execution.preset ?? "quick",
      failFast: true
    });
    navigateToScenarioDetail(execution.scenarioName);
  };

  const handleScenarioClick = (scenarioName: string) => {
    navigateToScenarioDetail(scenarioName);
  };

  return (
    <div className="rounded-2xl border border-white/10 bg-white/[0.02] p-4 sm:p-6">
      <HistoryTable
        executions={executions}
        onRerunClick={handleRerunClick}
        onScenarioClick={handleScenarioClick}
        isLoading={isLoading}
      />
    </div>
  );
}

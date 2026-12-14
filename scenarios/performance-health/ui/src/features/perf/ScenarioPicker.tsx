import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useScenario } from "./scenarioContextValue";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

/**
 * Scenario selector shared by every per-scenario workflow. Reads its options
 * from the fleet scan (via ScenarioContext) so the list is always real,
 * discoverable scenarios — never a hardcoded enum.
 */
export function ScenarioPicker() {
  const { t } = useTranslation();
  const { scenario, setScenario, scenarios, isLoadingScenarios } = useScenario();

  return (
    <label className="flex items-center gap-2 text-sm">
      <span className="font-medium text-app-muted-foreground">
        {t(strings.perf.picker.label)}
      </span>
      <RclSelect options={[...scenarios.map((s) => ({ value: String(s), label: String(s) }))]}
        data-testid={selectors.perf.scenarioSelect}
        value={scenario}
        disabled={isLoadingScenarios && scenarios.length === 0}
        onValueChange={(selectedValue) => setScenario(selectedValue)}
        aria-label={t(strings.perf.picker.label)}
        className="min-w-[12rem] rounded-control border border-app-border bg-app-surface px-2 py-1 text-app-foreground"
      ></RclSelect>
    </label>
  );
}

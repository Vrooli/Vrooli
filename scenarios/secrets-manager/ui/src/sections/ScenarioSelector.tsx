import { Search, Sparkles } from "lucide-react";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Skeleton } from "../components/ui/LoadingStates";
import { Button } from '@vrooli/react-component-library/Button/2';
import type { ScenarioSummary } from "../lib/api";

interface ScenarioSelectorProps {
  scenarios: ScenarioSummary[];
  filtered: ScenarioSummary[];
  search: string;
  isLoading: boolean;
  selectedScenario: string;
  onSearchChange: (value: string) => void;
  onSelect: (scenario: string) => void;
}

export const ScenarioSelector = ({
  scenarios,
  filtered,
  search,
  isLoading,
  selectedScenario,
  onSearchChange,
  onSelect
}: ScenarioSelectorProps) => {
  return (
    <section className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-4">
      <div className="flex items-center justify-between gap-3">
        <div>
          <p className="text-[11px] uppercase tracking-[0.2em] text-app-success/80">Scenario</p>
          <p className="text-lg font-semibold text-app-foreground">Choose a scenario to prepare</p>
          <p className="text-sm text-app-foreground/60">Fast list from lifecycle, deeper readiness loads after selection.</p>
        </div>
        <Sparkles className="h-5 w-5 text-app-success" />
      </div>

      <div className="mt-3 flex flex-col gap-3 md:flex-row md:items-center">
        <div className="relative flex-1">
          <RclInput
            type="text"
            value={search}
            onChange={(event) => onSearchChange(event.target.value)}
            placeholder="Search scenarios (desktop, cloud, pick a name...)"
            className="w-full rounded-2xl border border-app-foreground/10 bg-app-background/30 px-3 py-2 pr-10 text-sm text-app-foreground placeholder:text-app-foreground/40"
          />
          <Search className="pointer-events-none absolute right-3 top-2.5 h-4 w-4 text-app-foreground/40" />
        </div>
        <div className="text-xs text-app-foreground/50">
          {isLoading ? "Loading scenarios..." : `${scenarios.length} available`}
        </div>
      </div>

      <div className="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {isLoading ? (
          Array.from({ length: 6 }).map((_, idx) => <Skeleton key={idx} className="h-16 w-full" />)
        ) : filtered.length === 0 ? (
          <div className="col-span-full rounded-2xl border border-app-foreground/10 bg-app-background/30 p-3 text-sm text-app-foreground/60">
            No scenarios match “{search}”.
          </div>
        ) : (
          filtered.slice(0, 12).map((scenario) => {
            const isSelected = scenario.name === selectedScenario;
            return (
              <RclButton
                key={scenario.name}
                onClick={() => onSelect(scenario.name)}
                className={`w-full rounded-2xl border px-3 py-3 text-left transition ${
                  isSelected
                    ? "border-app-success bg-app-success/10 shadow-[0_10px_40px_-15px_rgba(16,185,129,0.4)]"
                    : "border-app-foreground/10 bg-app-background/30 hover:border-app-foreground/30"
                }`}
              >
                <div className="flex items-center justify-between text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">
                  <span>{scenario.version || "v1"}</span>
                  {isSelected ? (
                    <span className="rounded-full border border-app-success/40 bg-app-success/10 px-2 py-[2px] text-[10px] font-semibold text-app-success">
                      Selected
                    </span>
                  ) : null}
                </div>
                <p className="mt-1 text-sm font-semibold text-app-foreground truncate">{scenario.name}</p>
                <p className="text-xs text-app-foreground/60 line-clamp-2">
                  {scenario.description || "No description provided."}
                </p>
              </RclButton>
            );
          })
        )}
      </div>

      <div className="mt-3 flex flex-wrap gap-2 text-[11px] text-app-foreground/50">
        {selectedScenario ? (
          <Button variant="secondary" size="sm" className="text-[11px] uppercase tracking-[0.2em]" style={({ background: "transparent" })}>
            Working on: {selectedScenario}
          </Button>
        ) : null}
      </div>
    </section>
  );
};

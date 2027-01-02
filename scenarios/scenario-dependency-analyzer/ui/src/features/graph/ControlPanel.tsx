import { RefreshCw, Scan, Share2, Workflow } from "lucide-react";
import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Label } from "../../components/ui/label";
import type { EdgeStatusFilter, GraphType, LayoutMode } from "../../types";

interface ControlPanelProps {
  graphType: GraphType;
  layout: LayoutMode;
  filter: string;
  driftFilter: EdgeStatusFilter;
  onGraphTypeChange: (value: GraphType) => void;
  onLayoutChange: (value: LayoutMode) => void;
  onFilterChange: (value: string) => void;
  onDriftFilterChange: (value: EdgeStatusFilter) => void;
  onRefresh: () => void;
  onAnalyzeAll: () => Promise<boolean> | void;
  onExport: () => void;
  loading: boolean;
}

const graphTypeLabels: Record<GraphType, string> = {
  combined: "Combined Intelligence Graph",
  resource: "Resource Relationships",
  scenario: "Scenario Interactions"
};

const layoutLabels: Record<LayoutMode, string> = {
  force: "Adaptive Force Layout",
  radial: "Radial Orbit Layout",
  grid: "Structured Grid Layout"
};

const driftLabels: Record<EdgeStatusFilter, string> = {
  all: "Show all dependencies",
  missing: "Only missing/undeclared",
  "declared-only": "Declared but unused"
};

export function ControlPanel({
  graphType,
  layout,
  filter,
  driftFilter,
  onGraphTypeChange,
  onLayoutChange,
  onFilterChange,
  onDriftFilterChange,
  onRefresh,
  onAnalyzeAll,
  onExport,
  loading
}: ControlPanelProps) {
  const [showAdvanced, setShowAdvanced] = useState(false);
  return (
    <Card className="glass border border-border/40">
      <CardHeader className="space-y-2">
        <CardTitle className="flex items-center gap-2 text-base font-semibold">
          <Workflow className="h-4 w-4 text-primary" /> Scenario Controls
        </CardTitle>
        <CardDescription>
          Start with Analyze All, then adjust the view. All controls are safe—no changes are applied unless you click Scan & Apply elsewhere.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-5">
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <Label htmlFor="graph-type">Graph Focus</Label>
            <span className="text-[11px] text-muted-foreground">Pick what to visualize</span>
          </div>
          <Select
            id="graph-type"
            aria-label="Select graph focus"
            value={graphType}
            options={Object.entries(graphTypeLabels).map(([value, label]) => ({ value, label }))}
            onValueChange={(value) => onGraphTypeChange(value as GraphType)}
          />
        </div>

        <div className="space-y-2">
          <Label htmlFor="search-nodes">Focus Search</Label>
          <Input
            id="search-nodes"
            placeholder="Filter by scenario or resource"
            value={filter}
            onChange={(event) => onFilterChange(event.target.value)}
            autoComplete="off"
          />
          <p className="text-[11px] text-muted-foreground">
            Type a name (e.g., <code>postgres</code>) to spotlight a single chain.
          </p>
        </div>

        <button
          className="text-left text-xs font-semibold text-primary hover:underline"
          type="button"
          onClick={() => setShowAdvanced((prev) => !prev)}
        >
          {showAdvanced ? "Hide advanced filters" : "Show advanced filters (layout, drift)"}
        </button>

        {showAdvanced ? (
          <div className="space-y-4 rounded-lg border border-border/50 bg-background/40 p-3">
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <Label htmlFor="layout-mode">Layout Strategy</Label>
                <span className="text-[11px] text-muted-foreground">Force = auto organize</span>
              </div>
              <Select
                id="layout-mode"
                aria-label="Select layout strategy"
                value={layout}
                options={Object.entries(layoutLabels).map(([value, label]) => ({ value, label }))}
                onValueChange={(value) => onLayoutChange(value as LayoutMode)}
              />
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <Label htmlFor="drift-filter">Dependency Drift</Label>
                <span className="text-[11px] text-muted-foreground">Show missing vs declared-only</span>
              </div>
              <Select
                id="drift-filter"
                aria-label="Highlight drift status"
                value={driftFilter}
                options={Object.entries(driftLabels).map(([value, label]) => ({ value, label }))}
                onValueChange={(value) => onDriftFilterChange(value as EdgeStatusFilter)}
              />
              <p className="text-[11px] text-muted-foreground">
                Missing = detected in code but absent from service.json. Declared-only = listed but not observed.
              </p>
            </div>
          </div>
        ) : null}

        <div className="grid grid-cols-1 gap-3 pt-1">
          <Button variant="outline" onClick={onRefresh} disabled={loading} className="gap-2" shape="square" size="md"
            ><RefreshCw className="h-4 w-4" aria-hidden="true" />
            Refresh Graph
          </Button>
          <Button
            onClick={() => void onAnalyzeAll()}
            disabled={loading}
            className="gap-2"
           shape="square" size="md">
            <Scan className="h-4 w-4" aria-hidden="true" /> Analyze All Scenarios
          </Button>
          <Button
            variant="secondary"
            className="gap-2"
            onClick={onExport}
            type="button"
           shape="square" size="md">
            <Share2 className="h-4 w-4" aria-hidden="true" /> Export Graph JSON
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Monitor,
  Package,
  Search,
  Download,
  Loader2,
  XCircle,
} from "lucide-react";
import { ScenarioCard } from "./ScenarioCard";
import { fetchScenarioDesktopStatus } from "../../lib/api";
import type {
  ScenariosResponse,
  FilterStatus,
  ScenarioDesktopStatus,
} from "./types";

interface ScenarioInventoryProps {
  onScenarioLaunch?: (scenario: ScenarioDesktopStatus) => void;
}

export function ScenarioInventory({
  onScenarioLaunch,
}: ScenarioInventoryProps) {
  const [searchTerm, setSearchTerm] = useState("");
  const [filterStatus, setFilterStatus] = useState<FilterStatus>("all");

  const { data, isLoading, error } = useQuery<ScenariosResponse>({
    queryKey: ["scenarios-desktop-status"],
    queryFn: fetchScenarioDesktopStatus,
    refetchInterval: 30000, // Refresh every 30 seconds
  });

  if (isLoading) {
    return (
      <div className="flex items-center justify-center p-12">
        <Loader2 className="h-8 w-8 animate-spin text-app-primary" />
        <span className="ml-3 text-app-muted-foreground">Loading scenarios...</span>
      </div>
    );
  }

  if (error) {
    return (
      <Card className="border-[color:var(--color-danger-red-900)] bg-[color:var(--color-danger-red-950)]/20">
        <CardContent className="p-6">
          <div className="flex items-center gap-3 text-app-danger">
            <XCircle className="h-6 w-6" />
            <div>
              <div className="font-semibold">Failed to load scenarios</div>
              <div className="text-sm text-[color:var(--color-danger-red-300)]">{error.message}</div>
            </div>
          </div>
        </CardContent>
      </Card>
    );
  }

  // Filter scenarios based on search and status
  const filteredScenarios =
    data?.scenarios.filter((scenario) => {
      const matchesSearch =
        scenario.name.toLowerCase().includes(searchTerm.toLowerCase()) ||
        scenario.display_name?.toLowerCase().includes(searchTerm.toLowerCase());
      const matchesFilter =
        filterStatus === "all" ||
        (filterStatus === "desktop" && scenario.has_desktop) ||
        (filterStatus === "web" && !scenario.has_desktop);
      return matchesSearch && matchesFilter;
    }) || [];

  return (
    <div className="space-y-6">
      {/* Statistics Cards */}
      <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
        <Card className="border-app-border bg-app-surface-muted/50">
          <CardContent className="p-4">
            <div className="flex items-center gap-3">
              <Package className="h-8 w-8 text-app-primary" />
              <div>
                <div className="text-2xl font-bold">
                  {data?.stats.total || 0}
                </div>
                <div className="text-sm text-app-muted-foreground">Total Scenarios</div>
              </div>
            </div>
          </CardContent>
        </Card>

        <Card className="border-[color:var(--color-success-green-700)] bg-[color:var(--color-success-green-950)]/20">
          <CardContent className="p-4">
            <div className="flex items-center gap-3">
              <Monitor className="h-8 w-8 text-[color:var(--color-success-green-400)]" />
              <div>
                <div className="text-2xl font-bold">
                  {data?.stats.with_desktop || 0}
                </div>
                <div className="text-sm text-app-muted-foreground">With Desktop</div>
              </div>
            </div>
          </CardContent>
        </Card>

        <Card className="border-[color:var(--color-primary-blue-700)] bg-[color:var(--color-primary-blue-950)]/20">
          <CardContent className="p-4">
            <div className="flex items-center gap-3">
              <Download className="h-8 w-8 text-app-primary" />
              <div>
                <div className="text-2xl font-bold">
                  {data?.stats.built || 0}
                </div>
                <div className="text-sm text-app-muted-foreground">Built Packages</div>
              </div>
            </div>
          </CardContent>
        </Card>

        <Card className="border-app-border bg-app-surface-muted/50">
          <CardContent className="p-4">
            <div className="flex items-center gap-3">
              <Package className="h-8 w-8 text-app-muted-foreground" />
              <div>
                <div className="text-2xl font-bold">
                  {data?.stats.web_only || 0}
                </div>
                <div className="text-sm text-app-muted-foreground">Web Only</div>
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Search and Filter */}
      <Card className="border-app-border bg-app-surface-muted/50">
        <CardContent className="p-4">
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
            <div className="relative flex-1">
              <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-app-muted-foreground" />
              <Input
                type="text"
                aria-label="Search scenarios"
                placeholder="Search scenarios..."
                value={searchTerm}
                onChange={(e) => {
                  setSearchTerm(e.target.value);
                }}
                className="pl-10"
              />
            </div>
            <div className="flex gap-2">
              <Button
                variant={filterStatus === "all" ? "default" : "outline"}
                onClick={() => {
                  setFilterStatus("all");
                }}
                size="sm"
               shape="square">
                All
              </Button>
              <Button
                variant={filterStatus === "desktop" ? "default" : "outline"}
                onClick={() => {
                  setFilterStatus("desktop");
                }}
                size="sm"
               shape="square">
                Desktop
              </Button>
              <Button
                variant={filterStatus === "web" ? "default" : "outline"}
                onClick={() => {
                  setFilterStatus("web");
                }}
                size="sm"
               shape="square">
                Web Only
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Scenarios List */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-lg font-semibold">
            Scenarios ({filteredScenarios.length})
          </h3>
          <p className="text-sm text-app-muted-foreground">
            Click a scenario to open the desktop builder with it pre-selected.
          </p>
        </div>

        {filteredScenarios.length === 0 ? (
          <Card className="border-app-border bg-app-surface-muted/50">
            <CardContent className="p-8 text-center">
              <Package className="mx-auto h-12 w-12 text-[color:var(--color-neutral-slate-600)]" />
              <p className="mt-3 text-app-muted-foreground">
                No scenarios found matching your filters
              </p>
            </CardContent>
          </Card>
        ) : (
          filteredScenarios.map((scenario) => (
            <ScenarioCard
              key={scenario.name}
              scenario={scenario}
              onSelect={(chosen) => onScenarioLaunch?.(chosen)}
            />
          ))
        )}
      </div>
    </div>
  );
}

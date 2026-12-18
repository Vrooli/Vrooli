import { useMemo, useState } from "react";
import { Table as RclTable } from "@vrooli/react-component-library/Table/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Search, ListChecks, ChevronDown, ChevronRight } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';
import { HelpDialog } from "../components/ui/HelpDialog";
import type { CampaignSummary } from "../lib/api";

interface CampaignsPanelProps {
  campaigns: CampaignSummary[];
  isLoading: boolean;
  search: string;
  onSearchChange: (value: string) => void;
  selectedScenario?: string;
  onSelectScenario: (name: string) => void;
  defaultBlockedTiers: number;
  isCollapsed?: boolean;
  onToggleCollapse?: () => void;
}

export const CampaignsPanel = ({
  campaigns,
  isLoading,
  search,
  onSearchChange,
  selectedScenario,
  onSelectScenario,
  defaultBlockedTiers,
  isCollapsed = false,
  onToggleCollapse
}: CampaignsPanelProps) => {
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");

  const filtered = useMemo(() => {
    const term = search.toLowerCase();
    return [...campaigns]
      .filter((campaign) => campaign.scenario.toLowerCase().includes(term))
      .sort((a, b) => (sortDir === "asc" ? a.scenario.localeCompare(b.scenario) : b.scenario.localeCompare(a.scenario)));
  }, [campaigns, search, sortDir]);

  const aggregate = useMemo(
    () =>
      filtered.reduce(
        (acc, campaign) => {
          const summary = campaign.summary;
          acc.count += 1;
          acc.covered += summary?.strategized_secrets ?? 0;
          acc.total += summary?.total_secrets ?? 0;
          const blockers = summary ? summary.requires_action : (campaign.blockers > 0 ? campaign.blockers : defaultBlockedTiers);
          acc.blockers += blockers;
          return acc;
        },
        { count: 0, covered: 0, total: 0, blockers: 0 }
      ),
    [filtered, defaultBlockedTiers]
  );

  return (
    <section id="anchor-campaigns" className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 overflow-hidden">
      {/* Collapsible header */}
      <div
        className={`flex items-center gap-3 px-6 py-4 ${onToggleCollapse ? "cursor-pointer hover:bg-app-foreground/5" : ""} ${isCollapsed ? "" : "border-b border-app-foreground/10"}`}
        onClick={onToggleCollapse}
      >
        {onToggleCollapse && (
          <div className="flex items-center justify-center">
            {isCollapsed ? (
              <ChevronRight className="h-5 w-5 text-app-foreground/40" />
            ) : (
              <ChevronDown className="h-5 w-5 text-app-foreground/40" />
            )}
          </div>
        )}
        <div className="rounded-full border border-app-success/40 bg-app-success/10 p-2">
          <ListChecks className="h-5 w-5 text-app-success" />
        </div>
        <div className="flex-1">
          <div className="flex items-center gap-2">
            <p className="text-xs uppercase tracking-[0.3em] text-app-success">Campaigns</p>
            <HelpDialog title="What are Campaigns?">
              <p>
                A <strong className="text-app-foreground">campaign</strong> represents a deployment-readiness workflow for a specific scenario.
                Each campaign tracks progress toward making a scenario ready for deployment across different tiers.
              </p>
              <ul className="mt-3 space-y-2">
                <li>
                  <strong className="text-app-foreground">Status:</strong> Shows how many deployment tiers are currently blocked
                  (e.g., "2 tiers blocked" means 2 tiers lack required secret strategies)
                </li>
                <li>
                  <strong className="text-app-foreground">Coverage:</strong> Ratio of secrets with defined strategies vs total required secrets
                </li>
                <li>
                  <strong className="text-app-foreground">Requires action:</strong> Number of secrets that still need attention before deployment
                </li>
                <li>
                  <strong className="text-app-foreground">Next action:</strong> Suggested next step to unblock the scenario
                </li>
              </ul>
              <p className="mt-3">
                Select a campaign to view its readiness details and generate deployment manifests.
              </p>
            </HelpDialog>
          </div>
          <p className="text-lg font-semibold text-app-foreground">Deployment readiness campaigns</p>
          {isCollapsed && selectedScenario && (
            <p className="text-sm text-app-success/80">Selected: {selectedScenario}</p>
          )}
          {!isCollapsed && (
            <p className="text-sm text-app-foreground/60">Search, sort, and resume work per scenario.</p>
          )}
        </div>
        {/* Summary badges visible when collapsed */}
        {isCollapsed && (
          <div className="flex gap-2">
            <div className="rounded-xl border border-app-foreground/10 bg-app-background/30 px-2 py-1 text-xs text-app-foreground/70">
              {aggregate.count} campaigns
            </div>
            {aggregate.blockers > 0 && (
              <div className="rounded-xl border border-app-warning/30 bg-app-warning/10 px-2 py-1 text-xs text-app-warning">
                {aggregate.blockers} blockers
              </div>
            )}
          </div>
        )}
      </div>

      {/* Collapsible content */}
      {!isCollapsed && (
        <div className="p-6 pt-4">
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
            <div className="flex items-center gap-3">
              <div className="relative w-56">
                <RclInput
                  type="text"
                  value={search}
                  onChange={(event) => onSearchChange(event.target.value)}
                  placeholder="Search scenarios"
                  className="w-full rounded-2xl border border-app-foreground/10 bg-app-background/30 px-3 py-2 pr-10 text-sm text-app-foreground placeholder:text-app-foreground/40"
                />
                <Search className="pointer-events-none absolute right-3 top-2.5 h-4 w-4 text-app-foreground/40" />
              </div>
              <Button variant="secondary" size="sm" onClick={() => setSortDir((dir) => (dir === "asc" ? "desc" : "asc"))} style={({ background: "transparent" })}>
                Sort: {sortDir === "asc" ? "A→Z" : "Z→A"}
              </Button>
            </div>
          </div>

          <div className="mt-3 flex flex-wrap gap-3 text-sm text-app-foreground/70">
            <div className="rounded-xl border border-app-foreground/10 bg-app-background/30 px-3 py-2">
              Campaigns: <span className="font-semibold text-app-foreground">{aggregate.count}</span>
            </div>
            <div className="rounded-xl border border-app-success/30 bg-app-success/10 px-3 py-2">
              Coverage:{" "}
              <span className="font-semibold text-app-foreground">
                {aggregate.total > 0 ? `${aggregate.covered}/${aggregate.total}` : "—"}
              </span>
            </div>
            <div className="rounded-xl border border-app-warning/30 bg-app-warning/10 px-3 py-2">
              Blockers: <span className="font-semibold text-app-warning">{aggregate.blockers}</span>
            </div>
          </div>

          <div className="mt-4 max-h-[400px] overflow-y-auto rounded-2xl border border-app-foreground/10">
            <RclTable className="min-w-full divide-y divide-app-foreground/10 text-sm">
              <thead className="bg-app-background/30 text-app-foreground/60">
                <tr>
                  <th className="px-3 py-2 text-left">Scenario</th>
                  <th className="px-3 py-2 text-left">Status</th>
                  <th className="px-3 py-2 text-left">Coverage</th>
                  <th className="px-3 py-2 text-left">Requires action</th>
                  <th className="px-3 py-2 text-left">Next action</th>
                  <th className="px-3 py-2 text-left">Select</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-app-foreground/10">
                {isLoading ? (
                  <tr>
                    <td colSpan={6} className="px-3 py-4 text-center text-sm text-app-foreground/60">
                      Loading campaigns...
                    </td>
                  </tr>
                ) : filtered.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="px-3 py-4 text-center text-sm text-app-foreground/60">
                      No campaigns match "{search}".
                    </td>
                  </tr>
                ) : (
                  filtered.map((campaign) => {
                    const isActive = campaign.scenario === selectedScenario;
                    const blockers = campaign.summary
                      ? campaign.summary.requires_action
                      : (campaign.blockers > 0 ? campaign.blockers : defaultBlockedTiers);
                    const coverage =
                      campaign.summary && campaign.summary.total_secrets > 0
                        ? `${campaign.summary.strategized_secrets}/${campaign.summary.total_secrets}`
                        : "—";
                    const requires = campaign.summary ? campaign.summary.requires_action : blockers;
                    return (
                      <tr key={campaign.id} className="bg-app-background/20">
                        <td className="px-3 py-2 font-semibold text-app-foreground">{campaign.scenario}</td>
                        <td className="px-3 py-2">
                          <span
                            className={`rounded-full border px-2 py-0.5 text-[11px] uppercase tracking-[0.2em] ${
                              blockers > 0 ? "border-app-warning/50 text-app-warning" : "border-app-success/50 text-app-success"
                            }`}
                          >
                            {blockers > 0 ? `${blockers} tier${blockers === 1 ? "" : "s"} blocked` : "Ready"}
                          </span>
                        </td>
                        <td className="px-3 py-2 text-sm text-app-foreground/80">{coverage}</td>
                        <td className="px-3 py-2 text-sm text-app-warning">{requires ?? "—"}</td>
                        <td className="px-3 py-2 text-xs text-app-foreground/70">
                          {campaign.next_action || (blockers > 0 ? "Define strategies for blocked tiers" : "Generate manifest")}
                        </td>
                        <td className="px-3 py-2">
                          <Button
                            size="sm"
                            variant={isActive ? "secondary" : "secondary"}
                            onClick={() => onSelectScenario(campaign.scenario)}
                           style={(isActive ? undefined : { background: "transparent"})}>
                            {isActive ? "Selected" : "Open"}
                          </Button>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </RclTable>
          </div>
        </div>
      )}
    </section>
  );
};

import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import {
  RefreshCw,
  Loader2,
  AlertCircle,
  Activity,
  Network,
  HardDrive,
  Shield,
  Settings,
} from "lucide-react";
import { useLiveState, getTimeSince } from "../../../hooks/useLiveState";
import { useDeploymentUrl } from "../../../hooks/useDeploymentUrl";
import { ProcessCards } from "./ProcessCards";
import { PortTable } from "./PortTable";
import { SystemResources } from "./SystemResources";
import { CaddyStatus } from "./CaddyStatus";
import { VPSManagement } from "./VPSManagement";
import { cn } from "../../../lib/utils";
import type { LiveStateSubtab } from "../../../types/url";

interface LiveStateTabProps {
  deploymentId: string;
  deploymentName?: string;
}

export function LiveStateTab({ deploymentId, deploymentName }: LiveStateTabProps) {
  const { data: liveState, isLoading, error, refetch, isFetching } = useLiveState(deploymentId);
  const { state: urlState, setSubtab } = useDeploymentUrl();
  const activeSection = urlState.subtab;

  const handleRefresh = () => {
    refetch();
  };

  if (isLoading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-8 w-8 animate-spin text-[color:var(--color-primary-blue-400)]" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="p-4 rounded-lg border border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/10 text-[color:var(--color-danger-red-400)]">
        <div className="flex items-center gap-2">
          <AlertCircle className="h-5 w-5" />
          <span>Failed to load live state: {error.message}</span>
        </div>
      </div>
    );
  }

  if (!liveState?.ok) {
    return (
      <div className="p-4 rounded-lg border border-[color:var(--color-warning-amber-500)]/30 bg-[color:var(--color-warning-amber-500)]/10 text-[color:var(--color-warning-amber-400)]">
        <div className="flex items-center gap-2">
          <AlertCircle className="h-5 w-5" />
          <span>{liveState?.error || "Unable to fetch live state from VPS"}</span>
        </div>
      </div>
    );
  }

  const sections: { id: LiveStateSubtab; label: string; icon: typeof Activity }[] = [
    { id: "processes", label: "Processes", icon: Activity },
    { id: "ports", label: "Network", icon: Network },
    { id: "system", label: "System", icon: HardDrive },
    { id: "caddy", label: "Edge/TLS", icon: Shield },
    { id: "management", label: "VPS Management", icon: Settings },
  ];

  return (
    <div className="space-y-4">
      {/* Header with refresh and sync info */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2 text-sm text-[color:var(--color-neutral-slate-400)]">
          <span>Last synced: {getTimeSince(liveState.timestamp)}</span>
          <span className="text-[color:var(--color-neutral-slate-600)]">|</span>
          <span>Took {liveState.sync_duration_ms}ms</span>
        </div>
        <RclButton
          onClick={handleRefresh}
          disabled={isFetching}
          className={cn(
            "flex items-center gap-2 px-3 py-1.5 rounded-lg border border-[color:var(--color-contrast-light)]/10",
            "hover:bg-[color:var(--color-contrast-light)]/5 transition-colors text-sm font-medium",
            isFetching && "opacity-50 cursor-not-allowed"
          )}
        >
          {isFetching ? (
            <Loader2 className="h-4 w-4 animate-spin" />
          ) : (
            <RefreshCw className="h-4 w-4" />
          )}
          Refresh
        </RclButton>
      </div>

      {/* Section tabs */}
      <div className="flex gap-1 border-b border-[color:var(--color-contrast-light)]/10 pb-px">
        {sections.map(({ id, label, icon: Icon }) => (
          <RclButton
            key={id}
            onClick={() => setSubtab(id)}
            className={cn(
              "flex items-center gap-2 px-4 py-2 text-sm font-medium transition-colors rounded-t-lg",
              activeSection === id
                ? "bg-[color:var(--color-neutral-slate-800)] text-[color:var(--color-contrast-light)] border-b-2 border-[color:var(--color-primary-blue-500)]"
                : "text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-slate-800)]/50"
            )}
          >
            <Icon className="h-4 w-4" />
            {label}
          </RclButton>
        ))}
      </div>

      {/* Section content */}
      <div className="mt-4">
        {activeSection === "processes" && liveState.processes && (
          <ProcessCards
            deploymentId={deploymentId}
            processes={liveState.processes}
            expected={liveState.expected}
          />
        )}
        {activeSection === "ports" && liveState.ports && (
          <PortTable ports={liveState.ports} />
        )}
        {activeSection === "system" && liveState.system && (
          <SystemResources system={liveState.system} />
        )}
        {activeSection === "caddy" && liveState.caddy && (
          <CaddyStatus caddy={liveState.caddy} deploymentId={deploymentId} />
        )}
        {activeSection === "management" && (
          <VPSManagement
            deploymentId={deploymentId}
            deploymentName={deploymentName || deploymentId}
          />
        )}
      </div>
    </div>
  );
}

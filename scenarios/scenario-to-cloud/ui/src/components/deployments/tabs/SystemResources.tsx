import {
  Cpu,
  HardDrive,
  Database,
  Clock,
  Key,
  CheckCircle2,
  XCircle,
  AlertTriangle,
} from "lucide-react";
import type { SystemState } from "../../../lib/api";
import { formatUptime, formatMB } from "../../../hooks/useLiveState";
import { cn } from "../../../lib/utils";

interface SystemResourcesProps {
  system: SystemState;
}

export function SystemResources({ system }: SystemResourcesProps) {
  const keyAuthState = system.ssh.verification_state;
  const authMode = system.ssh.auth_mode;
  const isKeyAuthUnknown = keyAuthState === "unknown";
  const isKeyAuthorized = keyAuthState === "authorized";

  return (
    <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
      {/* CPU */}
      <ResourceCard
        icon={Cpu}
        title="CPU"
        subtitle={system.cpu.model || `${system.cpu.cores} cores`}
      >
        <div className="space-y-3">
          <ProgressBar
            label="Usage"
            value={system.cpu.usage_percent}
            max={100}
            color="blue"
          />
          {system.cpu.load_average && system.cpu.load_average.length > 0 && (
            <div className="flex items-center justify-between text-xs">
              <span className="text-[color:var(--color-neutral-slate-500)]">Load Average:</span>
              <span className="text-[color:var(--color-neutral-slate-300)] font-mono">
                {system.cpu.load_average.map((l) => l.toFixed(2)).join(" / ")}
              </span>
            </div>
          )}
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Cores:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">{system.cpu.cores}</span>
          </div>
        </div>
      </ResourceCard>

      {/* Memory */}
      <ResourceCard
        icon={Database}
        title="Memory"
        subtitle={formatMB(system.memory.total_mb)}
      >
        <div className="space-y-3">
          <ProgressBar
            label="Usage"
            value={system.memory.usage_percent}
            max={100}
            color={system.memory.usage_percent > 80 ? "red" : "emerald"}
          />
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Used:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">
              {formatMB(system.memory.used_mb)} / {formatMB(system.memory.total_mb)}
            </span>
          </div>
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Free:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">{formatMB(system.memory.free_mb)}</span>
          </div>
        </div>
      </ResourceCard>

      {/* Disk */}
      <ResourceCard
        icon={HardDrive}
        title="Disk"
        subtitle={`${system.disk.total_gb} GB total`}
      >
        <div className="space-y-3">
          <ProgressBar
            label="Usage"
            value={system.disk.usage_percent}
            max={100}
            color={system.disk.usage_percent > 80 ? "red" : "purple"}
          />
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Used:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">
              {system.disk.used_gb} GB / {system.disk.total_gb} GB
            </span>
          </div>
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Free:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">{system.disk.free_gb} GB</span>
          </div>
        </div>
      </ResourceCard>

      {/* Swap & Uptime */}
      <ResourceCard icon={Clock} title="System" subtitle="Swap & Uptime">
        <div className="space-y-3">
          {system.swap.total_mb > 0 ? (
            <>
              <ProgressBar
                label="Swap Usage"
                value={system.swap.usage_percent}
                max={100}
                color={system.swap.usage_percent > 50 ? "amber" : "slate"}
              />
              <div className="flex items-center justify-between text-xs">
                <span className="text-[color:var(--color-neutral-slate-500)]">Swap:</span>
                <span className="text-[color:var(--color-neutral-slate-300)]">
                  {system.swap.used_mb} MB / {system.swap.total_mb} MB
                </span>
              </div>
            </>
          ) : (
            <div className="flex items-center justify-between text-xs">
              <span className="text-[color:var(--color-neutral-slate-500)]">Swap:</span>
              <span className="text-[color:var(--color-neutral-slate-400)]">Not configured</span>
            </div>
          )}
          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Uptime:</span>
            <span className="text-[color:var(--color-neutral-slate-300)]">{formatUptime(system.uptime_seconds)}</span>
          </div>
        </div>
      </ResourceCard>

      {/* SSH Connectivity */}
      <ResourceCard
        icon={Key}
        title="SSH"
        subtitle={system.ssh.connected ? `${system.ssh.latency_ms}ms latency` : "Disconnected"}
      >
        <div className="space-y-3">
          {/* Connection Status */}
          <div className="flex items-center justify-between">
            <span className="text-xs text-[color:var(--color-neutral-slate-500)]">Connection:</span>
            {system.ssh.connected ? (
              <span className="inline-flex items-center gap-1 text-xs text-[color:var(--color-success-emerald-400)]">
                <CheckCircle2 className="h-3 w-3" />
                Connected
              </span>
            ) : (
              <span className="inline-flex items-center gap-1 text-xs text-[color:var(--color-danger-red-400)]">
                <XCircle className="h-3 w-3" />
                Disconnected
              </span>
            )}
          </div>

          {/* Key Authorization Status */}
          <div className="flex items-center justify-between">
            <span className="text-xs text-[color:var(--color-neutral-slate-500)]">Key authorization:</span>
            {isKeyAuthorized ? (
              <span className="inline-flex items-center gap-1 text-xs text-[color:var(--color-success-emerald-400)]">
                <CheckCircle2 className="h-3 w-3" />
                Authorized
              </span>
            ) : isKeyAuthUnknown ? (
              <span className="inline-flex items-center gap-1 text-xs text-[color:var(--color-neutral-slate-300)]">
                <AlertTriangle className="h-3 w-3" />
                Unknown
              </span>
            ) : (
              <span className="inline-flex items-center gap-1 text-xs text-[color:var(--color-warning-amber-400)]">
                <AlertTriangle className="h-3 w-3" />
                Unauthorized
              </span>
            )}
          </div>

          <div className="flex items-center justify-between text-xs">
            <span className="text-[color:var(--color-neutral-slate-500)]">Auth mode:</span>
            <span className="text-[color:var(--color-neutral-slate-300)] font-mono">{authMode}</span>
          </div>

          {/* Key Path */}
          {system.ssh.key_path && (
            <div className="flex items-center justify-between text-xs">
              <span className="text-[color:var(--color-neutral-slate-500)]">Key:</span>
              <span className="text-[color:var(--color-neutral-slate-300)] font-mono text-[10px] truncate max-w-[180px]" title={system.ssh.key_path}>
                {system.ssh.key_path.split("/").pop()}
              </span>
            </div>
          )}

          {/* Error */}
          {system.ssh.error && (
            <div className="text-xs text-[color:var(--color-danger-red-400)] mt-2">
              {system.ssh.error}
            </div>
          )}

          {/* Key auth guidance */}
          {system.ssh.connected && keyAuthState === "unauthorized" && (
            <div className="mt-2 p-2 rounded bg-[color:var(--color-warning-amber-500)]/10 border border-[color:var(--color-warning-amber-500)]/20">
              <p className="text-xs text-[color:var(--color-warning-amber-400)]">
                The configured SSH key is not in the VPS authorized_keys.
                SSH may fail if the current session uses SSH agent.
              </p>
            </div>
          )}
          {system.ssh.connected && keyAuthState === "unknown" && (
            <div className="mt-2 p-2 rounded bg-[color:var(--color-neutral-slate-500)]/10 border border-[color:var(--color-neutral-slate-500)]/20">
              <p className="text-xs text-[color:var(--color-neutral-slate-300)]">
                Authorization is unknown because SSH auth is not pinned to an explicit deployment key.
              </p>
            </div>
          )}
        </div>
      </ResourceCard>
    </div>
  );
}

interface ResourceCardProps {
  icon: React.ComponentType<{ className?: string }>;
  title: string;
  subtitle: string;
  children: React.ReactNode;
}

function ResourceCard({ icon: Icon, title, subtitle, children }: ResourceCardProps) {
  return (
    <div className="border border-[color:var(--color-contrast-light)]/10 rounded-lg bg-[color:var(--color-neutral-slate-900)]/50 p-4">
      <div className="flex items-center gap-3 mb-4">
        <div className="p-2 rounded-lg bg-[color:var(--color-neutral-slate-800)]">
          <Icon className="h-5 w-5 text-[color:var(--color-neutral-slate-400)]" />
        </div>
        <div>
          <h4 className="font-medium text-[color:var(--color-contrast-light)]">{title}</h4>
          <p className="text-xs text-[color:var(--color-neutral-slate-500)]">{subtitle}</p>
        </div>
      </div>
      {children}
    </div>
  );
}

interface ProgressBarProps {
  label: string;
  value: number;
  max: number;
  color: "blue" | "emerald" | "purple" | "red" | "amber" | "slate";
}

function ProgressBar({ label, value, max, color }: ProgressBarProps) {
  const percentage = Math.min((value / max) * 100, 100);

  const colorClasses = {
    blue: "bg-[color:var(--color-primary-blue-500)]",
    emerald: "bg-[color:var(--color-success-emerald-500)]",
    purple: "bg-[color:var(--color-accent-purple-500)]",
    red: "bg-[color:var(--color-danger-red-500)]",
    amber: "bg-[color:var(--color-warning-amber-500)]",
    slate: "bg-[color:var(--color-neutral-slate-500)]",
  };

  return (
    <div>
      <div className="flex items-center justify-between text-xs mb-1">
        <span className="text-[color:var(--color-neutral-slate-500)]">{label}</span>
        <span className="text-[color:var(--color-neutral-slate-300)]">{value.toFixed(1)}%</span>
      </div>
      <div className="h-2 bg-[color:var(--color-neutral-slate-800)] rounded-full overflow-hidden">
        <div
          className={cn("h-full rounded-full transition-all", colorClasses[color])}
          style={{
            width: `${percentage}%`,
          }}
        />
      </div>
    </div>
  );
}

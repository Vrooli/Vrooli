import { CheckCircle2, AlertTriangle } from "lucide-react";
import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
import type { PortBinding } from "../../../lib/api";
import { cn } from "../../../lib/utils";

interface PortTableProps {
  ports: PortBinding[];
}

const columns: DataTableColumn<PortBinding>[] = [
  {
    id: "port",
    header: "Port",
    accessor: (port) => <span className="font-mono text-[color:var(--color-contrast-light)]">{port.port}</span>,
    sortValue: (port) => port.port,
  },
  {
    id: "type",
    header: "Type",
    accessor: (port) => {
      const config = getTypeConfig(port.type);
      return <span className={cn("inline-flex items-center gap-1 px-2 py-0.5 rounded text-xs font-medium", config.bgClass, config.textClass)}>{config.label}</span>;
    },
    sortValue: (port) => getTypeConfig(port.type).label,
  },
  {
    id: "process",
    header: "Process",
    accessor: (port) => <><span className="text-[color:var(--color-neutral-slate-300)]">{port.process || "-"}</span>{port.pid && <span className="text-[color:var(--color-neutral-slate-500)] ml-2 text-xs">(PID: {port.pid})</span>}</>,
    sortValue: (port) => port.process || "",
  },
  {
    id: "status",
    header: "Status",
    accessor: (port) => port.matches_manifest === true ? (
      <span className="inline-flex items-center gap-1 text-[color:var(--color-success-emerald-400)] text-xs"><CheckCircle2 className="h-3 w-3" />Expected</span>
    ) : port.matches_manifest === false ? (
      <span className="inline-flex items-center gap-1 text-[color:var(--color-warning-amber-400)] text-xs"><AlertTriangle className="h-3 w-3" />Unexpected</span>
    ) : <span className="text-[color:var(--color-neutral-slate-500)] text-xs">-</span>,
    sortValue: (port) => port.matches_manifest === true ? "Expected" : port.matches_manifest === false ? "Unexpected" : "-",
  },
];

export function PortTable({ ports }: PortTableProps) {
  const typeCounts = ports.reduce(
    (acc, port) => {
      acc[port.type] = (acc[port.type] || 0) + 1;
      return acc;
    },
    {} as Record<string, number>
  );

  return (
    <div className="space-y-4">
      {/* Summary badges */}
      <div className="flex flex-wrap gap-2">
        {Object.entries(typeCounts).map(([type, count]) => (
          <TypeBadge key={type} type={type as PortBinding["type"]} count={count} />
        ))}
      </div>

      <DataTable
        rows={ports}
        columns={columns}
        getRowKey={(port) => String(port.port)}
        caption="Listening ports"
        emptyMessage="No listening ports detected"
        hideQueryControls
        hideDensityControl
      />
    </div>
  );
}

interface TypeBadgeProps {
  type: PortBinding["type"];
  count: number;
}

function TypeBadge({ type, count }: TypeBadgeProps) {
  const config = getTypeConfig(type);
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-medium",
        config.bgClass,
        config.textClass
      )}
    >
      {config.label}: {count}
    </span>
  );
}

function getTypeConfig(type: PortBinding["type"]) {
  switch (type) {
    case "system":
      return {
        label: "System",
        bgClass: "bg-[color:var(--color-neutral-slate-500)]/20",
        textClass: "text-[color:var(--color-neutral-slate-400)]",
      };
    case "edge":
      return {
        label: "Edge",
        bgClass: "bg-[color:var(--color-primary-blue-500)]/20",
        textClass: "text-[color:var(--color-primary-blue-400)]",
      };
    case "scenario":
      return {
        label: "Scenario",
        bgClass: "bg-[color:var(--color-success-emerald-500)]/20",
        textClass: "text-[color:var(--color-success-emerald-400)]",
      };
    case "resource":
      return {
        label: "Resource",
        bgClass: "bg-[color:var(--color-accent-purple-500)]/20",
        textClass: "text-[color:var(--color-accent-purple-400)]",
      };
    case "unexpected":
      return {
        label: "Unexpected",
        bgClass: "bg-[color:var(--color-warning-amber-500)]/20",
        textClass: "text-[color:var(--color-warning-amber-400)]",
      };
    default:
      return {
        label: type,
        bgClass: "bg-[color:var(--color-neutral-slate-500)]/20",
        textClass: "text-[color:var(--color-neutral-slate-400)]",
      };
  }
}

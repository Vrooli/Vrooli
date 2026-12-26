import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import {
  FileJson,
  Settings,
  Shield,
  FileCode,
  Key,
} from "lucide-react";
import { cn } from "../../../lib/utils";

interface QuickAccessProps {
  deploymentId: string;
  onSelect: (path: string) => void;
  selectedPath: string | null;
}

// Common files to quick-access
const QUICK_ACCESS_FILES = [
  {
    id: "manifest",
    label: "manifest.json",
    path: ".vrooli/cloud/manifest.json",
    icon: FileJson,
    description: "Deployment manifest",
  },
  {
    id: "autoheal-scope",
    label: "autoheal-scope.json",
    path: ".vrooli/cloud/autoheal-scope.json",
    icon: Shield,
    description: "Autoheal configuration",
  },
  {
    id: "caddyfile",
    label: "Caddyfile",
    path: "/etc/caddy/Caddyfile",
    icon: Settings,
    description: "Caddy reverse proxy config",
  },
  {
    id: "service-json",
    label: "service.json",
    path: ".vrooli/service.json",
    icon: FileCode,
    description: "Vrooli service configuration",
  },
  {
    id: "env",
    label: ".env",
    path: ".env",
    icon: Key,
    description: "Environment variables",
  },
];

export function QuickAccess({ deploymentId, onSelect, selectedPath }: QuickAccessProps) {
  return (
    <div className="border border-[color:var(--color-contrast-light)]/10 rounded-lg bg-[color:var(--color-neutral-slate-900)]/50 p-4">
      <h3 className="text-sm font-medium text-[color:var(--color-neutral-slate-400)] mb-3">Quick Access</h3>
      <div className="flex flex-wrap gap-2">
        {QUICK_ACCESS_FILES.map((file) => {
          const Icon = file.icon;
          const isSelected = selectedPath === file.path;

          return (
            <RclButton
              key={file.id}
              onClick={() => onSelect(file.path)}
              title={file.description}
              className={cn(
                "flex items-center gap-2 px-3 py-1.5 rounded-lg text-sm",
                "border transition-colors",
                isSelected
                  ? "bg-[color:var(--color-primary-blue-500)]/20 border-[color:var(--color-primary-blue-500)]/30 text-[color:var(--color-primary-blue-400)]"
                  : "border-[color:var(--color-contrast-light)]/10 text-[color:var(--color-neutral-slate-300)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-contrast-light)]/5"
              )}
            >
              <Icon className="h-4 w-4" />
              {file.label}
            </RclButton>
          );
        })}
      </div>
    </div>
  );
}

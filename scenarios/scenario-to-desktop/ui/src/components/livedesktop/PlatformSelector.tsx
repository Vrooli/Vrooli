import { Monitor, Laptop, Terminal } from "lucide-react";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { cn } from "../../lib/utils";
import type { LucideIcon } from "lucide-react";
import { Platform } from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

interface PlatformOption {
  id: Platform;
  label: string;
  icon: LucideIcon;
  enabled: boolean;
}

const PLATFORMS: PlatformOption[] = [
  { id: Platform.LINUX, label: "Linux", icon: Terminal, enabled: true },
  { id: Platform.WIN, label: "Windows", icon: Monitor, enabled: false },
  { id: Platform.MAC, label: "macOS", icon: Laptop, enabled: false },
];

interface PlatformSelectorProps {
  value: Platform;
  onChange: (platform: Platform) => void;
}

export function PlatformSelector({ value, onChange }: PlatformSelectorProps) {
  return (
    <div className="grid grid-cols-3 gap-2">
      {PLATFORMS.map((platform) => {
        const Icon = platform.icon;
        const isSelected = value === platform.id;
        const isDisabled = !platform.enabled;

        return (
          <button
            key={platform.id}
            type="button"
            disabled={isDisabled}
            onClick={() => {
              onChange(platform.id);
            }}
            className={cn(
              "relative flex flex-col items-center gap-1.5 rounded-lg border p-3 transition-colors",
              isSelected &&
                "border-[color:var(--color-primary-blue-500)] bg-[color:var(--color-primary-blue-950)]/30 ring-1 ring-[color:var(--color-primary-blue-500)]/30",
              !isSelected &&
                !isDisabled &&
                "border-app-border bg-app-surface/50 hover:border-[color:var(--color-neutral-slate-600)] cursor-pointer",
              isDisabled &&
                "border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/50 opacity-50 cursor-not-allowed",
            )}
          >
            <Icon
              className={cn(
                "h-5 w-5",
                isSelected ? "text-app-primary" : "text-app-muted-foreground",
              )}
            />
            <span
              className={cn(
                "text-xs font-medium",
                isSelected ? "text-[color:var(--color-primary-blue-300)]" : "text-[color:var(--color-neutral-slate-300)]",
              )}
            >
              {platform.label}
            </span>
            {isDisabled && (
              <Badge
                tone="neutral"
                className="absolute -top-1.5 -right-1.5 text-[9px] px-1 py-0 border-[color:var(--color-neutral-slate-600)] text-app-muted-foreground bg-app-surface"
              >
                Soon
              </Badge>
            )}
          </button>
        );
      })}
    </div>
  );
}

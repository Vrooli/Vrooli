import { useCallback } from "react";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import {
  Monitor,
  Package,
  CheckCircle,
  XCircle,
  Clock,
  Download,
} from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { ScenarioDesktopStatus, DesktopBuildArtifact } from "./types";
import { getDownloadUrl } from "../../lib/api";
import { triggerDownload } from "../../lib/browser";
import { formatBytes, getPlatformIcon } from "../../domain/download";

interface ScenarioCardProps {
  scenario: ScenarioDesktopStatus;
  onSelect: (scenario: ScenarioDesktopStatus) => void;
  isSelected?: boolean;
}

export function ScenarioCard({
  scenario,
  onSelect,
  isSelected,
}: ScenarioCardProps) {
  const artifacts = scenario.build_artifacts || [];
  const uniquePlatforms = Array.from(
    new Set(
      artifacts
        .map((artifact: DesktopBuildArtifact) => artifact.platform)
        .filter(Boolean),
    ),
  ) as string[];

  const handleOpenDetails = () => {
    onSelect(scenario);
  };

  const downloadPlatform = useCallback(
    (platform?: string | null) => {
      if (!platform) return;
      if (!uniquePlatforms.includes(platform)) return;
      const url = getDownloadUrl(scenario.name, platform);
      triggerDownload({ url });
    },
    [scenario.name, uniquePlatforms],
  );

  return (
    <Card
      className={`border transition-all hover:border-[color:var(--color-primary-blue-600)] focus-within:border-[color:var(--color-primary-blue-600)] ${
        isSelected
          ? "border-[color:var(--color-primary-blue-600)] bg-[color:var(--color-primary-blue-950)]/10"
          : scenario.has_desktop
            ? "border-[color:var(--color-success-green-700)] bg-[color:var(--color-success-green-950)]/10"
            : "border-app-border bg-app-surface-muted/50"
      }`}
    >
      <CardContent className="p-4">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 gap-3">
            <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-app-surface-muted">
              {scenario.has_desktop ? (
                <Monitor className="h-5 w-5 text-[color:var(--color-success-green-400)]" />
              ) : (
                <Package className="h-5 w-5 text-app-muted-foreground" />
              )}
            </div>
            <div className="min-w-0 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <h4 className="break-words text-lg font-semibold text-[color:var(--color-neutral-slate-100)]">
                  {scenario.name}
                </h4>
                {!scenario.has_desktop && (
                  <Badge
                    tone="neutral"
                    className="text-xs bg-[color:var(--color-neutral-slate-700)] text-[color:var(--color-neutral-slate-300)]"
                  >
                    <XCircle className="mr-1 h-3 w-3" />
                    Not Generated
                  </Badge>
                )}
                {scenario.has_desktop && !scenario.built && (
                  <Badge
                    tone="warning"
                    className="text-xs bg-[color:var(--color-warning-yellow-900)]/30 text-[color:var(--color-warning-yellow-400)] border-[color:var(--color-warning-yellow-700)]"
                  >
                    <Clock className="mr-1 h-3 w-3" />
                    Wrapper Ready
                  </Badge>
                )}
                {scenario.has_desktop && scenario.built && (
                  <Badge tone="success" className="text-xs">
                    <CheckCircle className="mr-1 h-3 w-3" />
                    Built
                  </Badge>
                )}
              </div>
              {scenario.display_name && (
                <p className="text-sm text-app-muted-foreground">
                  {scenario.display_name}
                </p>
              )}
              <div className="text-xs text-app-muted-foreground">
                {scenario.desktop_path
                  ? scenario.desktop_path
                  : "Desktop wrapper not generated yet"}
              </div>
            </div>
          </div>
          <div className="flex shrink-0 flex-col gap-2 text-xs text-app-muted-foreground sm:items-end sm:text-right">
            {scenario.version && <span>Version {scenario.version}</span>}
            {scenario.package_size && scenario.package_size > 0 && (
              <span>{formatBytes(scenario.package_size)}</span>
            )}
            {scenario.last_modified && (
              <span>Updated {scenario.last_modified}</span>
            )}
          </div>
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleOpenDetails}
           shape="square">
            Open desktop builder
          </Button>
          {uniquePlatforms.length > 0 && (
            <>
              <span className="text-xs uppercase tracking-wide text-app-muted-foreground">
                Downloads
              </span>
              {uniquePlatforms.map((platform) => (
                <Button
                  key={platform}
                  variant="outline"
                  size="sm"
                  className="gap-1"
                  onClick={(event) => {
                    event.stopPropagation();
                    downloadPlatform(platform);
                  }}
                 shape="square">
                  <span>{getPlatformIcon(platform)}</span>
                  <Download className="h-3 w-3" />
                </Button>
              ))}
              <span className="text-[11px] text-[color:var(--color-neutral-slate-500)]">
                Click to download instantly or open for guided steps.
              </span>
            </>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

/**
 * Displays bundle generation results.
 * Shows bundle directory, manifest path, total size, and artifact counts.
 */

import { CheckCircle, AlertTriangle } from "lucide-react";
import type { BundleStageDetails } from "@vrooli/proto-types/scenario-to-desktop/v1/pipeline/types_pb";

interface BundleResultsCardProps {
  result: BundleStageDetails;
}

export function BundleResultsCard({ result }: BundleResultsCardProps) {
  const runtimeBinaries = result.runtimeBinaries;
  const copiedArtifacts = result.copiedArtifacts;

  return (
    <div className="space-y-3">
      <div className="rounded-md border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/70 p-3 space-y-2">
        {result.bundleDir && (
          <div className="flex items-center gap-2 text-[11px]">
            <CheckCircle className="h-4 w-4 text-[color:var(--color-success-emerald-400)] flex-shrink-0" />
            <span className="text-[color:var(--color-neutral-slate-300)]">Bundle directory:</span>
            <span
              className="text-app-muted-foreground truncate max-w-[300px]"
              title={result.bundleDir}
            >
              {result.bundleDir}
            </span>
          </div>
        )}
        {result.manifestPath && (
          <div className="flex items-center gap-2 text-[11px]">
            <CheckCircle className="h-4 w-4 text-[color:var(--color-success-emerald-400)] flex-shrink-0" />
            <span className="text-[color:var(--color-neutral-slate-300)]">Manifest:</span>
            <span
              className="text-app-muted-foreground truncate max-w-[300px]"
              title={result.manifestPath}
            >
              {result.manifestPath}
            </span>
          </div>
        )}
        {result.totalSizeHuman && (
          <div className="flex items-center gap-2 text-[11px]">
            <span className="text-[color:var(--color-neutral-slate-300)]">Total size:</span>
            <span className="text-app-muted-foreground">{result.totalSizeHuman}</span>
          </div>
        )}
        {copiedArtifacts.length > 0 && (
          <div className="flex items-center gap-2 text-[11px]">
            <span className="text-[color:var(--color-neutral-slate-300)]">Artifacts:</span>
            <span className="text-app-muted-foreground">
              {copiedArtifacts.length} files
            </span>
          </div>
        )}
      </div>

      {result.sizeWarning && (
        <div className="flex items-start gap-2 text-[11px] text-[color:var(--color-warning-amber-300)] p-2 rounded-md border border-[color:var(--color-warning-amber-800)]/40 bg-[color:var(--color-warning-amber-950)]/20">
          <AlertTriangle className="h-4 w-4 flex-shrink-0 mt-0.5" />
          <span>{result.sizeWarning.message}</span>
        </div>
      )}

      {Object.keys(runtimeBinaries).length > 0 && (
        <div className="space-y-1.5">
          <p className="text-[11px] uppercase tracking-wide text-[color:var(--color-neutral-slate-500)]">
            Platform builds
          </p>
          <div className="rounded-md border border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/70 p-2 space-y-1">
            {Object.entries(runtimeBinaries).map(([platform, binaryPath]) => (
              <div
                key={platform}
                className="flex items-center gap-2 text-[11px]"
              >
                <CheckCircle className="h-3 w-3 text-[color:var(--color-success-emerald-400)] flex-shrink-0" />
                <span className="font-medium text-[color:var(--color-neutral-slate-300)] capitalize">
                  {platform.replace("-", " ")}
                </span>
                <span
                  className="text-[color:var(--color-neutral-slate-500)] truncate ml-auto max-w-[200px]"
                  title={binaryPath}
                >
                  {binaryPath.split("/").pop()}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

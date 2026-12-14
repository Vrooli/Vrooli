import { useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { ChevronDown, ChevronRight } from "lucide-react";
import { StatusGrid } from "./StatusGrid";
import { Skeleton } from "../components/ui/LoadingStates";
import type { HealthResponse, CredentialCoverageStatus, ComplianceResponse, VulnerabilityResponse } from "../lib/api";

interface SnapshotPanelProps {
  heroStats?: {
    overall_score: number;
    readiness_label: string;
    risk_score: number;
    confidence: number;
    credential_configured: number;
    credential_total: number;
    missing_secrets: number;
  };
  updatedAt?: string;
  healthData?: HealthResponse;
  credentialData?: CredentialCoverageStatus;
  complianceData?: ComplianceResponse;
  vulnerabilityData?: VulnerabilityResponse;
  isLoading: boolean;
}

export const SnapshotPanel = ({
  heroStats,
  updatedAt,
  healthData,
  credentialData,
  complianceData,
  vulnerabilityData,
  isLoading
}: SnapshotPanelProps) => {
  const [expanded, setExpanded] = useState(false);
  const keyStats = [
    { label: "Overall", value: heroStats?.overall_score ? `${heroStats.overall_score}%` : "—" },
    { label: "Missing secrets", value: heroStats ? `${heroStats.missing_secrets}` : "—" },
    { label: "Risk", value: heroStats ? `${heroStats.risk_score}` : "—" }
  ];

  return (
    <section className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-4">
      <RclButton
        type="button"
        className="flex w-full items-center justify-between gap-3"
        onClick={() => setExpanded((value) => !value)}
      >
        <div className="flex items-center gap-3">
          {expanded ? (
            <ChevronDown className="h-5 w-5 text-app-success"  />
          ) : (
            <ChevronRight className="h-5 w-5 text-app-success" />
          )}
          <div>
            <p className="text-xs uppercase tracking-[0.3em] text-app-success">System Snapshot</p>
            <p className="text-sm text-app-foreground/70">Key stats collapsed by default to reduce clutter.</p>
          </div>
        </div>
        <div className="rounded-full border border-app-foreground/10 px-3 py-1 text-[11px] text-app-foreground/60">
          Updated {updatedAt ? new Date(updatedAt).toLocaleTimeString() : "—"}
        </div>
      </RclButton>

      {expanded ? (
        <div className="mt-3 grid gap-3 sm:grid-cols-3">
          {keyStats.map((stat) => (
            <div key={stat.label} className="rounded-2xl border border-app-foreground/10 bg-app-background/30 px-3 py-2 text-left">
              <p className="text-[11px] uppercase tracking-[0.2em] text-app-foreground/60">{stat.label}</p>
              {isLoading ? (
                <Skeleton className="mt-1 h-6 w-16" variant="text" />
              ) : (
                <p className="mt-1 text-lg font-semibold text-app-foreground">{stat.value}</p>
              )}
            </div>
          ))}
        </div>
      ) : (
        <div className="mt-3 flex flex-wrap items-center gap-3 rounded-2xl border border-app-foreground/10 bg-app-background/30 px-3 py-2 text-sm text-app-foreground/80">
          {isLoading ? (
            <Skeleton className="h-6 w-32" variant="text" />
          ) : (
            <>
              <span>Overall {keyStats[0]?.value}</span>
              <span className="text-app-foreground/60">•</span>
              <span>Missing {keyStats[1]?.value}</span>
              <span className="text-app-foreground/60">•</span>
              <span>Risk {keyStats[2]?.value}</span>
            </>
          )}
        </div>
      )}

      {expanded ? (
        <div className="mt-4">
          <StatusGrid
            healthData={healthData}
            credentialData={credentialData}
            complianceData={complianceData}
            vulnerabilityData={vulnerabilityData}
            isHealthLoading={isLoading}
            isCredentialLoading={isLoading}
            isComplianceLoading={isLoading}
            isVulnerabilityLoading={isLoading}
          />
        </div>
      ) : null}
    </section>
  );
};

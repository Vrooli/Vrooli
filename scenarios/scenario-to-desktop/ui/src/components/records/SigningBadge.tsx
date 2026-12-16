import { useQuery } from "@tanstack/react-query";
import { RefreshCw, AlertCircle, CheckCircle2 } from "lucide-react";
import { signingConnectClient } from "../../lib/api/connect";
import {
  presentSigningReadiness,
  type SigningReadinessResponse,
} from "../../domain/signing";
import { Badge } from "@vrooli/react-component-library/Badge/1";

export function SigningBadge({ scenarioName }: { scenarioName: string }) {
  const { data, isFetching } = useQuery<SigningReadinessResponse>({
    queryKey: ["signing-readiness-record", scenarioName],
    queryFn: async () =>
      presentSigningReadiness(
        await signingConnectClient.getSigningReadiness({ scenarioName }),
      ),
    enabled: Boolean(scenarioName),
    staleTime: 30000,
  });

  if (isFetching) {
    return (
      <Badge
        tone="neutral"
        className="gap-1 border-app-border text-[color:var(--color-neutral-slate-200)]"
      >
        <RefreshCw className="h-3.5 w-3.5 animate-spin" />
        Checking signing…
      </Badge>
    );
  }

  if (!data || !data.ready) {
    return (
      <Badge
        tone="neutral"
        className="gap-1 border-[color:var(--color-warning-amber-800)] text-[color:var(--color-warning-amber-200)]"
      >
        <AlertCircle className="h-3.5 w-3.5" />
        Signing not ready
      </Badge>
    );
  }

  return (
    <Badge tone="neutral" className="gap-1 border-[color:var(--color-success-green-800)] text-[color:var(--color-success-green-200)]">
      <CheckCircle2 className="h-3.5 w-3.5" />
      Signing ready
    </Badge>
  );
}

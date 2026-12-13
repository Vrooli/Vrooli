// REQ-UI-008: Circuit breaker dashboard
// DOC: docs/reference/api-endpoints.md#circuit-breaker-override
// DOC: docs/guides/managing-policies.md
import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { Zap, RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { fetchPolicies, overrideCircuitBreaker, type PolicyRule } from "../lib/api";
import { HEALTH_POLL_INTERVAL_MS, INPUT_CLASS } from "../lib/constants";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Table } from "@vrooli/react-component-library/Table/1";

export function CircuitBreakerPage() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [overrideTarget, setOverrideTarget] = useState<number | null>(null);
  const [overrideState, setOverrideState] = useState("closed");
  const [overrideTtl, setOverrideTtl] = useState(60);

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["policies"],
    queryFn: fetchPolicies,
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
    select: (rules: PolicyRule[]) => rules.filter((r) => r.rule_type === "circuit_breaker"),
  });

  const overrideMutation = useMutation({
    mutationFn: ({ id, state, ttl }: { id: number; state: string; ttl: number }) =>
      overrideCircuitBreaker(id, state, ttl),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["policies"] });
      setOverrideTarget(null);
    },
  });

  const handleOverride = () => {
    if (overrideTarget === null) return;
    overrideMutation.mutate({ id: overrideTarget, state: overrideState, ttl: overrideTtl });
  };

  return (
    <div className="space-y-4" data-testid="circuit-breakers-page">
      <PageHeader
        leading={<Zap className="h-5 w-5 text-[var(--color-primary)]" />} level={2}
        title="Circuit Breakers"
        actions={
          <Button size="sm" variant="outline" onClick={() => refetch()} shape="pill">
            <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
            Refresh
          </Button>
        }
      />

      {isLoading && <EventLoadingIndicator label="Loading circuit breakers..." />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}
      {overrideMutation.error && <ErrorAlert error={overrideMutation.error} compact />}

      {overrideTarget !== null && (
        <Panel data-testid="cb-override-form">
          <h3 className="mb-3 text-sm font-medium text-[var(--color-muted-foreground)]">
            Override Breaker #{overrideTarget}
          </h3>
          <div className="flex flex-wrap items-end gap-3">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">State</label>
              <RclSelect options={[{ value: "open", label: "Open" }, { value: "closed", label: "Closed" }, { value: "half_open", label: "Half Open" }]}
                value={overrideState}
                onValueChange={(selectedValue) => setOverrideState(selectedValue)}
                className={INPUT_CLASS}
              ></RclSelect>
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">TTL (seconds)</label>
              <RclInput
                type="number"
                value={overrideTtl}
                onChange={(e) => setOverrideTtl(Number(e.target.value))}
                className={`w-28 ${INPUT_CLASS}`}
              />
            </div>
            <Button size="sm" onClick={handleOverride} disabled={overrideMutation.isPending} variant="primary" shape="pill">
              {overrideMutation.isPending ? "Applying..." : "Apply Override"}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setOverrideTarget(null)} shape="pill">
              Cancel
            </Button>
          </div>
        </Panel>
      )}

      {data && data.length > 0 && (
        <Panel>
          <div className="overflow-x-auto">
            <Table mode="semantic" className="w-full text-sm" data-testid="circuit-breakers-table">
              <thead>
                <tr className="border-b border-[var(--color-border)] text-left text-xs text-[var(--color-muted-foreground)]">
                  <th className="px-3 py-2">ID</th>
                  <th className="px-3 py-2">Source</th>
                  <th className="px-3 py-2">Target</th>
                  <th className="px-3 py-2">Endpoint</th>
                  <th className="px-3 py-2">Failure Threshold</th>
                  <th className="px-3 py-2">Cooldown (s)</th>
                  <th className="px-3 py-2">Success Threshold</th>
                  <th className="px-3 py-2">Enabled</th>
                  <th className="px-3 py-2">Actions</th>
                </tr>
              </thead>
              <tbody>
                {data.map((rule) => (
                  <tr
                    key={rule.id}
                    className="border-b border-[var(--color-border)] hover:bg-white/5"
                  >
                    <td className="px-3 py-2 font-mono text-xs text-[var(--color-primary)]">{rule.id}</td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{rule.source_scenario}</td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{rule.target_scenario}</td>
                    <td className="px-3 py-2 font-mono text-xs text-[var(--color-muted-foreground)]">
                      {rule.endpoint_pattern ?? "-"}
                    </td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{rule.failure_threshold ?? 0}</td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{rule.cooldown_seconds ?? 0}</td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{rule.success_threshold ?? 0}</td>
                    <td className="px-3 py-2">
                      <StatusBadge tone={rule.enabled ? "success" : "neutral"}>{rule.enabled ? "On" : "Off"}</StatusBadge>
                    </td>
                    <td className="px-3 py-2">
                      <RclButton type="submit"
                        onClick={() => {
                          setOverrideTarget(rule.id);
                          setOverrideState("closed");
                          setOverrideTtl(60);
                        }}
                        className="text-xs text-[var(--color-primary)] hover:underline"
                      >
                        Override
                      </RclButton>
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        </Panel>
      )}

      {data && data.length === 0 && (
        <Panel>
          <div className="py-8 text-center text-sm text-[var(--color-muted-foreground)]">
            <Zap className="mx-auto mb-3 h-8 w-8 text-[var(--color-muted-foreground)]" />
            <p>No circuit breaker policies defined yet.</p>
            <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">
              Create a policy rule with type "circuit_breaker" on the{" "}
              <RclButton type="submit"
                onClick={() => navigate("/policies")}
                className="text-[var(--color-primary)] hover:underline"
              >
                Policies page
              </RclButton>.
            </p>
          </div>
        </Panel>
      )}
    </div>
  );
}

// REQ-UI-007: Policy management — rule editor
// DOC: docs/reference/api-endpoints.md#policies
// DOC: docs/guides/managing-policies.md
import { useEffect, useState } from "react";
import { useParams, useNavigate } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck, ArrowLeft } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";
import { fetchPolicy, updatePolicy, type PolicyRule } from "../lib/api";
import { INPUT_CLASS } from "../lib/constants";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";


type FormState = Omit<PolicyRule, "id" | "created_at" | "updated_at">;

export function PolicyEditorPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const policyId = Number(id);

  const { data, isLoading, error } = useQuery({
    queryKey: ["policy", policyId],
    queryFn: () => fetchPolicy(policyId),
    enabled: !Number.isNaN(policyId),
  });

  const [form, setForm] = useState<FormState | null>(null);

  useEffect(() => {
    if (data && !form) {
      const { id: _id, created_at: _c, updated_at: _u, ...rest } = data;
      setForm(rest);
    }
  }, [data, form]);

  const saveMutation = useMutation({
    mutationFn: (rule: Partial<PolicyRule>) => updatePolicy(policyId, rule),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["policies"] });
      queryClient.invalidateQueries({ queryKey: ["policy", policyId] });
      navigate("/policies");
    },
  });

  const handleSave = () => {
    if (!form) return;
    saveMutation.mutate(form);
  };

  const update = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    if (!form) return;
    setForm({ ...form, [key]: value });
  };

  return (
    <div className="space-y-4">
      <PageHeader
        leading={<ShieldCheck className="h-5 w-5 text-[var(--color-primary)]" />} level={2}
        title={`Edit Policy #${id}`}
        actions={
          <Button size="sm" variant="outline" onClick={() => navigate("/policies")} shape="pill">
            <ArrowLeft className="mr-1.5 h-3.5 w-3.5" />
            Back
          </Button>
        }
      />

      {isLoading && <EventLoadingIndicator label="Loading policy..." />}
      {error && <ErrorAlert error={error} compact />}
      {saveMutation.error && <ErrorAlert error={saveMutation.error} compact />}

      {form && (
        <Panel>
          <div className="space-y-4">
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Rule Type</label>
                <RclSelect options={[{ value: "access", label: "Access" }, { value: "rate_limit", label: "Rate Limit" }, { value: "circuit_breaker", label: "Circuit Breaker" }]}
                  value={form.rule_type}
                  onValueChange={(selectedValue) => update("rule_type", selectedValue)}
                  className={`w-full ${INPUT_CLASS}`}
                ></RclSelect>
              </div>
              <div>
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Priority</label>
                <RclInput
                  type="number"
                  value={form.priority}
                  onChange={(e) => update("priority", Number(e.target.value))}
                  className={`w-full ${INPUT_CLASS}`}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Source Scenario</label>
                <RclInput
                  type="text"
                  value={form.source_scenario}
                  onChange={(e) => update("source_scenario", e.target.value)}
                  className={`w-full ${INPUT_CLASS}`}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Target Scenario</label>
                <RclInput
                  type="text"
                  value={form.target_scenario}
                  onChange={(e) => update("target_scenario", e.target.value)}
                  className={`w-full ${INPUT_CLASS}`}
                />
              </div>
              <div className="col-span-2">
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Endpoint Pattern</label>
                <RclInput
                  type="text"
                  value={form.endpoint_pattern ?? ""}
                  onChange={(e) => update("endpoint_pattern", e.target.value || undefined)}
                  className={`w-full ${INPUT_CLASS}`}
                  placeholder="/api/v1/*"
                />
              </div>
            </div>

            {/* Access-specific fields */}
            {form.rule_type === "access" && (
              <div>
                <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Effect</label>
                <RclSelect options={[{ value: "allow", label: "Allow" }, { value: "deny", label: "Deny" }]}
                  value={form.effect ?? "allow"}
                  onValueChange={(selectedValue) => update("effect", selectedValue)}
                  className={`w-full ${INPUT_CLASS}`}
                ></RclSelect>
              </div>
            )}

            {/* Rate-limit-specific fields */}
            {form.rule_type === "rate_limit" && (
              <div className="grid grid-cols-3 gap-4">
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Max Requests</label>
                  <RclInput
                    type="number"
                    value={form.max_requests ?? 0}
                    onChange={(e) => update("max_requests", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Window (seconds)</label>
                  <RclInput
                    type="number"
                    value={form.window_seconds ?? 0}
                    onChange={(e) => update("window_seconds", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Burst Allowance</label>
                  <RclInput
                    type="number"
                    value={form.burst_allowance ?? 0}
                    onChange={(e) => update("burst_allowance", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
              </div>
            )}

            {/* Circuit-breaker-specific fields */}
            {form.rule_type === "circuit_breaker" && (
              <div className="grid grid-cols-3 gap-4">
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Failure Threshold</label>
                  <RclInput
                    type="number"
                    value={form.failure_threshold ?? 0}
                    onChange={(e) => update("failure_threshold", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Cooldown (seconds)</label>
                  <RclInput
                    type="number"
                    value={form.cooldown_seconds ?? 0}
                    onChange={(e) => update("cooldown_seconds", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted-foreground)]">Success Threshold</label>
                  <RclInput
                    type="number"
                    value={form.success_threshold ?? 0}
                    onChange={(e) => update("success_threshold", Number(e.target.value))}
                    className={`w-full ${INPUT_CLASS}`}
                  />
                </div>
              </div>
            )}

            <div className="flex items-center gap-3">
              <RclCheckbox className="flex items-center gap-2 text-sm text-[var(--color-muted-foreground)]" label={<>Enabled
              </>} checked={form.enabled} onChange={(e) => update("enabled", e.target.checked)} />
            </div>

            <div className="flex gap-2">
              <Button size="sm" onClick={handleSave} disabled={saveMutation.isPending} variant="primary" shape="pill">
                {saveMutation.isPending ? "Saving..." : "Save Changes"}
              </Button>
              <Button size="sm" variant="outline" onClick={() => navigate("/policies")} shape="pill">
                Cancel
              </Button>
            </div>
          </div>
        </Panel>
      )}
    </div>
  );
}

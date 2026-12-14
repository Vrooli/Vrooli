import { useState } from "react";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Form } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Filter, Pencil, Plus, Trash2 } from "lucide-react";
import {
  createAllowlistRule,
  deleteAllowlistRule,
  fetchAllowlistRules,
  updateAllowlistRule,
  type AllowlistRule,
  type UpsertAllowlistRulePayload
} from "../lib/api";
import { Button } from '@vrooli/react-component-library/Button/2';
import { Skeleton } from "../components/ui/LoadingStates";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";

type AllowlistFormValues = {
  [key: string]: unknown;
  pathPattern: string;
  typesInput: string;
  description: string;
  enabled: boolean;
};

export function AllowlistRulesManager() {
  const queryClient = useQueryClient();
  const [formStore] = useState(() => createFormStore<AllowlistFormValues>({
    initialValues: { pathPattern: "", typesInput: "*", description: "", enabled: true },
  }));
  const pathPattern = useFormStore(formStore, "pathPattern");
  const typesInput = useFormStore(formStore, "typesInput");
  const description = useFormStore(formStore, "description");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<AllowlistRule | null>(null);

  const listQuery = useQuery({
    queryKey: ["allowlist-rules"],
    queryFn: fetchAllowlistRules,
    refetchOnWindowFocus: false
  });

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ["allowlist-rules"] });

  const createMutation = useMutation({
    mutationFn: (payload: UpsertAllowlistRulePayload) => createAllowlistRule(payload),
    onSuccess: () => {
      invalidate();
      resetForm();
    },
    onError: (err: unknown) => setFormError(err instanceof Error ? err.message : "Failed to create rule")
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: string; payload: UpsertAllowlistRulePayload }) =>
      updateAllowlistRule(id, payload),
    onSuccess: () => {
      invalidate();
      resetForm();
    },
    onError: (err: unknown) => setFormError(err instanceof Error ? err.message : "Failed to update rule")
  });

  const toggleMutation = useMutation({
    mutationFn: ({ rule, enabled }: { rule: AllowlistRule; enabled: boolean }) =>
      updateAllowlistRule(rule.id, {
        path_pattern: rule.path_pattern,
        excluded_types: rule.excluded_types,
        description: rule.description ?? "",
        enabled
      }),
    onSuccess: invalidate
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteAllowlistRule(id),
    onSuccess: () => {
      invalidate();
      setPendingDelete(null);
    }
  });

  const resetForm = () => {
    formStore.reset();
    setEditingId(null);
    setFormError(null);
  };

  const beginEdit = (rule: AllowlistRule) => {
    setEditingId(rule.id);
    formStore.reset({
      pathPattern: rule.path_pattern,
      typesInput: rule.excluded_types.join(", "),
      description: rule.description ?? "",
      enabled: rule.enabled,
    });
    setFormError(null);
  };

  const handleSubmit = (values: AllowlistFormValues) => {
    const pathPatternValue = values.pathPattern.trim();
    const types = values.typesInput
      .split(",")
      .map((t) => t.trim())
      .filter((t) => t.length > 0);
    if (!pathPatternValue) {
      setFormError("Path pattern is required");
      return;
    }
    if (types.length === 0) {
      setFormError("At least one excluded type is required (use '*' to exclude all)");
      return;
    }
    const payload: UpsertAllowlistRulePayload = {
      path_pattern: pathPatternValue,
      excluded_types: types,
      description: values.description.trim() || undefined,
      enabled: values.enabled,
    };
    if (editingId) {
      updateMutation.mutate({ id: editingId, payload });
    } else {
      createMutation.mutate(payload);
    }
  };

  const rules = listQuery.data?.rules ?? [];
  const submitting = createMutation.isPending || updateMutation.isPending;

  return (
    <section id="anchor-allowlist" className="rounded-3xl border border-app-foreground/5 bg-app-foreground/5 p-6">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-lg font-semibold text-app-foreground">Scan Allowlist Rules</h2>
          <p className="mt-1 text-xs text-app-foreground/60">
            Suppress findings by path glob × finding type. Use <code className="rounded bg-app-background/30 px-1 font-mono text-xs">*</code> in excluded types to cover all findings for a pattern.
          </p>
        </div>
        <div className="flex items-center gap-2 text-xs text-app-foreground/60">
          <Filter className="h-4 w-4" />
          {`${rules.length} rules`}
        </div>
      </div>

      <Form store={formStore} onSubmit={handleSubmit} className="mt-4 grid gap-3 md:grid-cols-6">
        <div className="md:col-span-2">
          <label className="text-xs text-app-foreground/60">Path pattern</label>
          <RclInput
            type="text"
            className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 font-mono text-sm text-app-foreground placeholder-app-foreground/30"
            placeholder="e.g. *_test.go"
            value={pathPattern.value}
            onChange={(e) => pathPattern.setValue(e.target.value)}
          />
        </div>
        <div className="md:col-span-2">
          <label className="text-xs text-app-foreground/60">Excluded types (comma-separated, or *)</label>
          <RclInput
            type="text"
            className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 font-mono text-sm text-app-foreground placeholder-app-foreground/30"
            placeholder="pii_email, pii_phone_us"
            value={typesInput.value}
            onChange={(e) => typesInput.setValue(e.target.value)}
          />
        </div>
        <div className="md:col-span-1">
          <label className="text-xs text-app-foreground/60">Description</label>
          <RclInput
            type="text"
            className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground placeholder-app-foreground/30"
            placeholder="(optional)"
            value={description.value}
            onChange={(e) => description.setValue(e.target.value)}
          />
        </div>
        <div className="flex items-end gap-2 md:col-span-1">
          <Button
            type="submit"
            className="flex-1"
            size="sm"
            disabled={submitting}
          >
            {editingId ? (
              <>
                <Pencil className="mr-2 h-4 w-4" />
                {submitting ? "Saving..." : "Save"}
              </>
            ) : (
              <>
                <Plus className="mr-2 h-4 w-4" />
                {submitting ? "Adding..." : "Add"}
              </>
            )}
          </Button>
          {editingId ? (
            <Button type="button" variant="ghost" size="sm" onClick={resetForm}>
              Cancel
            </Button>
          ) : null}
        </div>
        {formError ? (
          <p className="md:col-span-6 text-xs text-app-danger">{formError}</p>
        ) : null}
      </Form>

      <div className="mt-6 space-y-2">
        {listQuery.isLoading ? (
          <>
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
          </>
        ) : rules.length === 0 ? (
          <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6 text-center text-sm text-app-foreground/60">
            No allowlist rules configured.
          </div>
        ) : (
          rules.map((rule) => (
            <div
              key={rule.id}
              className={`flex flex-col gap-2 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 px-4 py-3 md:flex-row md:items-center md:justify-between ${
                rule.enabled ? "" : "opacity-60"
              }`}
            >
              <div className="flex-1 min-w-0">
                <div className="flex items-center gap-2">
                  <code className="truncate rounded bg-app-background/40 px-2 py-0.5 font-mono text-xs text-app-success">
                    {rule.path_pattern}
                  </code>
                  <span className="text-xs text-app-foreground/50">→</span>
                  <span className="truncate text-xs text-app-foreground/70">
                    {rule.excluded_types.join(", ")}
                  </span>
                </div>
                {rule.description ? (
                  <div className="mt-1 text-xs text-app-foreground/50">{rule.description}</div>
                ) : null}
              </div>
              <div className="flex items-center gap-2">
                <label className="flex items-center gap-1 text-xs text-app-foreground/60">
                  <RclCheckbox
                    checked={rule.enabled}
                    disabled={toggleMutation.isPending}
                    onChange={(e) => toggleMutation.mutate({ rule, enabled: e.target.checked })}
                    className="h-4 w-4 rounded border-app-foreground/20 bg-app-surface"
                  />
                  Enabled
                </label>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => beginEdit(rule)}
                  aria-label={`Edit allowlist rule ${rule.path_pattern}`}
                >
                  <Pencil className="h-4 w-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => setPendingDelete(rule)}
                  aria-label={`Delete allowlist rule ${rule.path_pattern}`}
                  className="text-app-danger hover:bg-app-danger/10"
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </div>
            </div>
          ))
        )}
      </div>

      <AlertDialog
        open={Boolean(pendingDelete)}
        title="Delete allowlist rule?"
        description={`Pattern "${pendingDelete?.path_pattern ?? ""}" will be removed. Findings it was suppressing will start appearing again.`}
        confirmLabel={deleteMutation.isPending ? "Deleting..." : "Delete"}
        destructive
        busy={deleteMutation.isPending}
        onCancel={() => setPendingDelete(null)}
        onConfirm={() => {
          if (pendingDelete) deleteMutation.mutate(pendingDelete.id);
        }}
      />
    </section>
  );
}

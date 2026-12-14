import { useState } from "react";
import { Form } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { SelectControl } from "../components/ui/select-control";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Plus, ShieldCheck, Trash2 } from "lucide-react";
import {
  createWatchlistEntry,
  deleteWatchlistEntry,
  fetchWatchlist,
  type CreateWatchlistEntryPayload,
  type WatchlistValueType
} from "../lib/api";
import { Button } from '@vrooli/react-component-library/Button/2';
import { Skeleton } from "../components/ui/LoadingStates";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";

const valueTypeOptions: Array<{ value: WatchlistValueType; label: string }> = [
  { value: "email", label: "Email" },
  { value: "phone", label: "Phone" },
  { value: "path", label: "Path / Username" },
  { value: "ssn", label: "SSN" },
  { value: "custom", label: "Custom" }
];

type WatchlistFormValues = {
  [key: string]: unknown;
  label: string;
  value: string;
  value_type: WatchlistValueType;
};

export function PIIWatchlistManager() {
  const queryClient = useQueryClient();
  const [formStore] = useState(() => createFormStore<WatchlistFormValues>({
    initialValues: { label: "", value: "", value_type: "email" },
  }));
  const label = useFormStore(formStore, "label");
  const value = useFormStore(formStore, "value");
  const valueType = useFormStore(formStore, "value_type");
  const [formError, setFormError] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<{ id: string; label: string } | null>(null);

  const listQuery = useQuery({
    queryKey: ["watchlist"],
    queryFn: fetchWatchlist,
    refetchOnWindowFocus: false,
    retry: (failureCount, error: unknown) => {
      const msg = error instanceof Error ? error.message : "";
      if (msg.includes("(503)")) return false;
      return failureCount < 2;
    }
  });

  const createMutation = useMutation({
    mutationFn: (payload: CreateWatchlistEntryPayload) => createWatchlistEntry(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["watchlist"] });
      formStore.reset();
      setFormError(null);
    },
    onError: (err: unknown) => {
      setFormError(err instanceof Error ? err.message : "Failed to create entry");
    }
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteWatchlistEntry(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["watchlist"] });
      setPendingDelete(null);
    }
  });

  const listErrMsg = listQuery.error instanceof Error ? listQuery.error.message : "";
  const keyMissing = listErrMsg.includes("(503)");

  const handleSubmit = (values: WatchlistFormValues) => {
    const cleanLabel = values.label.trim();
    if (!cleanLabel || !values.value) {
      setFormError("Label and value are required");
      return;
    }
    createMutation.mutate({ ...values, label: cleanLabel });
  };

  const entries = listQuery.data?.entries ?? [];

  return (
    <section id="anchor-watchlist" className="rounded-3xl border border-app-foreground/5 bg-app-foreground/5 p-6">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-lg font-semibold text-app-foreground">PII Watchlist</h2>
          <p className="mt-1 text-xs text-app-foreground/60">
            Values stored here are encrypted at rest and always flagged when found during a scan.
          </p>
        </div>
        <div className="flex items-center gap-2 text-xs text-app-foreground/60">
          <ShieldCheck className="h-4 w-4" />
          {keyMissing ? "Encryption key not configured" : `${entries.length} entries`}
        </div>
      </div>

      {keyMissing ? (
        <div className="mt-4 flex items-start gap-3 rounded-2xl border border-app-warning/30 bg-app-warning/10 p-4 text-sm text-app-warning">
          <AlertTriangle className="mt-0.5 h-4 w-4 flex-none" />
          <div>
            <p className="font-semibold">Watchlist encryption key is not configured.</p>
            <p className="mt-1 text-app-warning/80">
              Set the <code className="rounded bg-app-background/30 px-1 py-0.5 font-mono text-xs">SECRETS_MANAGER_WATCHLIST_KEY</code>
              {" "}environment variable (32-byte hex) to enable watchlist management. Scans still run for secrets and PII.
            </p>
          </div>
        </div>
      ) : (
        <>
          <Form store={formStore} onSubmit={handleSubmit} className="mt-4 grid gap-3 md:grid-cols-4">
            <div className="md:col-span-1">
              <label className="text-xs text-app-foreground/60">Label</label>
              <RclInput
                type="text"
                className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground placeholder-app-foreground/30"
                placeholder="e.g. My work email"
                value={label.value}
                onChange={(e) => label.setValue(e.target.value)}
              />
            </div>
            <div className="md:col-span-1">
              <label className="text-xs text-app-foreground/60">Type</label>
              <SelectControl
                className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground [&_option]:bg-app-surface [&_option]:text-app-foreground"
                value={valueType.value}
                onChange={(e) => valueType.setValue(e.target.value as WatchlistValueType)}
              >
                {valueTypeOptions.map((o) => (
                  <option key={o.value} value={o.value}>{o.label}</option>
                ))}
              </SelectControl>
            </div>
            <div className="md:col-span-1">
              <label className="text-xs text-app-foreground/60">Value</label>
              <RclInput
                type="password"
                autoComplete="off"
                className="mt-2 w-full rounded-2xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground placeholder-app-foreground/30"
                placeholder="Encrypted on save"
                value={value.value}
                onChange={(e) => value.setValue(e.target.value)}
              />
            </div>
            <div className="flex items-end md:col-span-1">
              <Button
                type="submit"
                className="w-full"
                size="sm"
                disabled={createMutation.isPending}
              >
                <Plus className="mr-2 h-4 w-4" />
                {createMutation.isPending ? "Adding..." : "Add entry"}
              </Button>
            </div>
            {formError ? (
              <p className="md:col-span-4 text-xs text-app-danger">{formError}</p>
            ) : null}
          </Form>

          <div className="mt-6 space-y-2">
            {listQuery.isLoading ? (
              <>
                <Skeleton className="h-12 w-full" />
                <Skeleton className="h-12 w-full" />
              </>
            ) : entries.length === 0 ? (
              <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6 text-center text-sm text-app-foreground/60">
                No watchlist entries yet. Add a value above to start flagging it in scans.
              </div>
            ) : (
              entries.map((entry) => (
                <div
                  key={entry.id}
                  className="flex items-center justify-between rounded-2xl border border-app-foreground/10 bg-app-foreground/5 px-4 py-3 text-sm"
                >
                  <div className="flex-1">
                    <div className="font-medium text-app-foreground">{entry.label}</div>
                    <div className="mt-0.5 text-xs text-app-foreground/50">
                      Type: <span className="font-mono">{entry.value_type}</span>
                      {" · "}
                      Added {new Date(entry.created_at).toLocaleDateString()}
                    </div>
                  </div>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => setPendingDelete({ id: entry.id, label: entry.label })}
                    aria-label={`Delete watchlist entry ${entry.label}`}
                    className="text-app-danger hover:bg-app-danger/10"
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </div>
              ))
            )}
          </div>
        </>
      )}

      <AlertDialog
        open={Boolean(pendingDelete)}
        title="Delete watchlist entry?"
        description={`"${pendingDelete?.label ?? ""}" will be permanently removed. The value cannot be recovered without the encryption key.`}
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

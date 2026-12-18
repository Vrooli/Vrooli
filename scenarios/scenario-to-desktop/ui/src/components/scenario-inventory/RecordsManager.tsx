import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Package, RefreshCw } from "lucide-react";
import {
  deleteDesktopBuild,
  fetchDesktopRecords,
  moveDesktopRecord,
} from "../../lib/api";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { AppCard } from "../records/AppCard";
import { AppDetailDrawer } from "../records/AppDetailDrawer";
import { presentDesktopRecords } from "../records/recordPresentation";

interface RecordsManagerProps {
  onSwitchTemplate?: (scenarioName: string, templateType?: string) => void;
  onEditSigning?: (scenarioName: string) => void;
  onRebuildWithSigning?: (scenarioName: string) => void;
}

export function RecordsManager({
  onSwitchTemplate,
  onEditSigning,
  onRebuildWithSigning,
}: RecordsManagerProps) {
  const queryClient = useQueryClient();
  const [selectedRecordId, setSelectedRecordId] = useState<string | null>(null);

  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ["desktop-records"],
    queryFn: fetchDesktopRecords,
    refetchInterval: 20000,
  });

  const moveMutation = useMutation({
    mutationFn: async (params: {
      recordId: string;
      target?: "destination" | "custom";
      destination_path?: string;
    }) => {
      return moveDesktopRecord(params.recordId, {
        target: params.target,
        destination_path: params.destination_path,
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["desktop-records"] });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (scenarioName: string) =>
      deleteDesktopBuild(scenarioName),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["desktop-records"] });
      setSelectedRecordId(null);
    },
  });

  const records = useMemo(() => presentDesktopRecords(data), [data]);
  const selectedItem = useMemo(
    () => records.find((r) => r.record.id === selectedRecordId) ?? null,
    [records, selectedRecordId],
  );

  const handleMove = (
    recordId: string,
    target: "destination" | "custom",
    customPath?: string,
  ) => {
    moveMutation.mutate({
      recordId,
      target,
      destination_path: customPath,
    });
  };

  const handleDelete = async (scenarioName: string) => {
    await deleteMutation.mutateAsync(scenarioName);
  };

  return (
    <div className="space-y-3">
      {/* Header */}
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h2 className="text-lg font-semibold text-app-foreground">
              Your Desktop Apps
            </h2>
            <Badge tone="neutral">{records.length}</Badge>
          </div>
          <p className="text-sm text-app-muted-foreground mt-0.5">
            Manage your generated desktop wrappers. Click an app to view details
            and actions.
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            void refetch();
          }}
          disabled={isFetching}
          className="gap-2 shrink-0"
         shape="square">
          <RefreshCw
            className={`h-4 w-4 ${isFetching ? "animate-spin" : ""}`}
          />
          Refresh
        </Button>
      </div>

      {/* Error state */}
      {error && (
        <div className="rounded border border-[color:var(--color-danger-red-800)] bg-[color:var(--color-danger-red-950)]/30 p-3 text-sm text-[color:var(--color-danger-red-200)] flex items-center gap-2">
          <AlertCircle className="h-4 w-4" />
          {error.message}
        </div>
      )}

      {/* Move mutation feedback */}
      {moveMutation.isError && (
        <p className="text-xs text-[color:var(--color-danger-red-300)]">
          {moveMutation.error.message || "Move failed"}
        </p>
      )}
      {moveMutation.isSuccess && (
        <p className="text-xs text-[color:var(--color-success-green-300)]">Move updated.</p>
      )}

      {/* Content */}
      {isLoading ? (
        <div className="text-sm text-[color:var(--color-neutral-slate-300)]">Loading generated apps…</div>
      ) : records.length === 0 ? (
        <div className="flex flex-col items-center gap-3 rounded-lg border border-[color:var(--color-neutral-slate-800)] bg-app-surface/60 p-8 text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-app-surface-muted/80">
            <Package className="h-7 w-7 text-[color:var(--color-neutral-slate-500)]" />
          </div>
          <div>
            <p className="text-sm font-medium text-[color:var(--color-neutral-slate-200)]">
              No desktop apps yet
            </p>
            <p className="text-xs text-app-muted-foreground mt-1">
              Use the Generator tab to build a desktop wrapper for one of your
              scenarios.
            </p>
          </div>
        </div>
      ) : (
        <>
          {/* Desktop grid */}
          <div className="hidden md:grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {records.map((item) => (
              <AppCard
                key={item.record.id}
                item={item}
                onClick={() => {
                  setSelectedRecordId(item.record.id);
                }}
              />
            ))}
          </div>
          {/* Mobile list */}
          <div className="md:hidden">
            {records.map((item) => (
              <AppCard
                key={item.record.id}
                item={item}
                onClick={() => {
                  setSelectedRecordId(item.record.id);
                }}
              />
            ))}
          </div>
        </>
      )}

      {/* Detail drawer */}
      <AppDetailDrawer
        item={selectedItem}
        open={selectedRecordId !== null}
        onClose={() => {
          setSelectedRecordId(null);
        }}
        onMove={handleMove}
        onDelete={(scenarioName) => {
          void handleDelete(scenarioName);
        }}
        movePending={moveMutation.isPending}
        onSwitchTemplate={onSwitchTemplate}
        onEditSigning={onEditSigning}
        onRebuildWithSigning={onRebuildWithSigning}
      />
    </div>
  );
}

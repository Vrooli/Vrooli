import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  applyNativeRestore, discardNativeExport, discardNativeRestore, downloadWorkspaceFile, getLatestNativeExport, getLatestNativeRestore,
  inspectBackup, nativeExportDownloadURL, prepareNativeExport, prepareNativeRestore, type BackupPreview, type ExportJob, type RestoreJob,
} from "../../api/portability";
import {
  archiveTask, findLifecycleTasks, permanentlyDeleteTask, previewTaskDeletion, undoTaskArchive, type ArchiveTask, type WorkDeletionPreview,
} from "../../api/workLifecycle";
import type { IsoDate } from "../model/time";
import { workKeys } from "./queryKeys";

/** Your data: downloads, background backups and restores, archived and deleted work (Settings → Data, About). */

export type ExportFormat = "workspace.json" | "actuals.csv" | "calendar.ics";
export type CalendarExport = { from: IsoDate; through: IsoDate; includeTitles: boolean; includeSessions: boolean };

export function useDownload() {
  return useMutation({ mutationFn: ({ format, calendar }: { format: ExportFormat; calendar?: CalendarExport }) => downloadWorkspaceFile(format, calendar) });
}

export type { BackupPreview, ExportJob, RestoreJob, ArchiveTask, WorkDeletionPreview };

const portabilityKeys = { exportJob: ["portability", "native-export"], restoreJob: ["portability", "native-restore"] } as const;
const isExporting = (job: ExportJob | null | undefined) => job?.state === "queued" || job?.state === "running";
export const isRestoring = (job: RestoreJob | null | undefined) =>
  job?.state === "queued" || job?.state === "validating" || job?.state === "apply_queued" || job?.state === "applying";

/** Polls quickly while work is running, then until a prepared file expires. */
function untilExpiry(data: { state: string; expires_at: string } | null | undefined, busy: boolean, waiting: string): number | false {
  if (busy) return 2_000;
  if (data?.state !== waiting) return false;
  const left = Date.parse(data.expires_at) - Date.now();
  return left > 0 ? Math.max(1_000, Math.min(30_000, left)) : 30_000;
}

export function useBackgroundExport() {
  return useQuery({
    queryKey: portabilityKeys.exportJob,
    queryFn: ({ signal }) => getLatestNativeExport(signal),
    refetchInterval: ({ state: { data } }) => untilExpiry(data, isExporting(data), "ready"),
  });
}

export function useBackgroundExportCommand() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (command: { prepare: string } | { discard: string }) => ("prepare" in command ? prepareNativeExport(command.prepare) : discardNativeExport(command.discard)),
    onSettled: () => client.invalidateQueries({ queryKey: portabilityKeys.exportJob }),
  });
}

export const backgroundExportUrl = nativeExportDownloadURL;
export const isExportRunning = isExporting;

export function useLatestRestore() {
  return useQuery({
    queryKey: portabilityKeys.restoreJob,
    queryFn: ({ signal }) => getLatestNativeRestore(signal),
    refetchInterval: ({ state: { data } }) => untilExpiry(data, isRestoring(data), "previewed"),
  });
}

export type RestoreCommand =
  | { action: "upload"; file: File; key: string; signal: AbortSignal }
  | { action: "apply"; id: string; digest: string }
  | { action: "cancel"; id: string };

export function useRestoreCommand() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (c: RestoreCommand) => (c.action === "upload" ? prepareNativeRestore(c.file, c.key, c.signal) : c.action === "apply" ? applyNativeRestore(c.id, c.digest) : discardNativeRestore(c.id)),
    onSettled: () => client.invalidateQueries({ queryKey: portabilityKeys.restoreJob }),
  });
}

/** Small backups are checked and applied in one request each. */
export function useInspectBackup() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ file, digest }: { file: File; digest?: string }) => inspectBackup(file, digest),
    onSuccess: (_, { digest }) => { if (digest) void client.invalidateQueries(); },
  });
}

/** After a restore lands every read is stale. */
export function useRefreshAll() {
  const client = useQueryClient();
  return useCallback(() => client.invalidateQueries({ predicate: (q) => q.queryKey[1] !== "native-restore" }), [client]);
}

export function useLifecycleTasks(archived: boolean, search: string, enabled: boolean) {
  return useQuery({ queryKey: [...workKeys.lifecycle, archived, search], queryFn: () => findLifecycleTasks(archived, search), enabled });
}

export function usePreviewDeletion() {
  return useMutation({ mutationFn: previewTaskDeletion });
}

export type LifecycleCommand = { action: "archive" | "undo"; task: ArchiveTask } | { action: "delete"; preview: WorkDeletionPreview };

export function useLifecycleCommand() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (c: LifecycleCommand): Promise<ArchiveTask | null> => {
      switch (c.action) {
        case "archive": return archiveTask(c.task.id);
        case "undo": await undoTaskArchive(c.task); return null;
        case "delete": await permanentlyDeleteTask(c.preview); return null;
      }
    },
    // Archiving moves work out of every list and plan.
    onSuccess: () => client.invalidateQueries(),
  });
}

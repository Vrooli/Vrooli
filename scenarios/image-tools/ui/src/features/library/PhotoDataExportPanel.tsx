import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { photoLibraryClient, type PhotoDataExportItem, type PhotoDataExportRun } from "../../api/photoLibrary";
import { i18n, useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { choosePhotoExportDirectory } from "./photoDirectoryAccess";

type PhotoDataExportPanelProps = {
  libraryId: string;
};

type ExportProgress = {
  runId: string;
  completed: number;
  total: number;
};

type ExportMarker = {
  format_version: 1;
  library_id: string;
  run_id: string;
  verified_assets: number;
  status: "incomplete";
  updated_at: string;
};

const exportRunsKey = (libraryId: string) => ["photo-data-exports", libraryId];

function isIterableDirectory(directory: FileSystemDirectoryHandle): directory is FileSystemDirectoryHandle & {
  entries: () => AsyncIterableIterator<[string, FileSystemHandle]>;
} {
  return "entries" in directory && typeof directory.entries === "function";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isAborted(signal: AbortSignal): boolean {
  return signal.aborted;
}

export function PhotoDataExportPanel({ libraryId }: PhotoDataExportPanelProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirmRun, setConfirmRun] = useState<PhotoDataExportRun | null>(null);
  const [progress, setProgress] = useState<ExportProgress | null>(null);
  const controllerRef = useRef<AbortController | null>(null);
  const runsQuery = useInfiniteQuery({
    queryKey: exportRunsKey(libraryId),
    initialPageParam: "",
    queryFn: ({ pageParam }) => photoLibraryClient.listPhotoDataExports(libraryId, pageParam),
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(libraryId),
  });
  const runs = runsQuery.data?.pages.flatMap((page) => page.runs) ?? [];

  const createSnapshot = async () => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const { run } = await photoLibraryClient.createPhotoDataExport(libraryId);
      await queryClient.invalidateQueries({ queryKey: exportRunsKey(libraryId) });
      setNotice(t(strings.photoLibrary.dataExportSnapshotCreated, { count: run.total_count }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.dataExportFailed));
    } finally {
      setBusy(false);
    }
  };

  const deleteSnapshot = async (run: PhotoDataExportRun) => {
    setConfirmRun(run);
  };

  const confirmDeleteSnapshot = async (run: PhotoDataExportRun) => {
    setConfirmRun(null);
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await photoLibraryClient.deletePhotoDataExport(libraryId, run.id);
      await queryClient.invalidateQueries({ queryKey: exportRunsKey(libraryId) });
      setNotice(t(strings.photoLibrary.dataExportSnapshotDeleted));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.dataExportFailed));
    } finally {
      setBusy(false);
    }
  };

  const downloadSnapshot = async (run: PhotoDataExportRun) => {
    if (run.catalog_snapshot_version !== 1) {
      setError(t(strings.photoLibrary.dataExportSnapshotOutdated));
      return;
    }
    const controller = new AbortController();
    controllerRef.current = controller;
    let folderSelected = false;
    setDownloading(true);
    setError("");
    setNotice("");
    setProgress({ runId: run.id, completed: 0, total: run.total_count });
    try {
      const directory = await choosePhotoExportDirectory();
      if (!directory) throw new Error(t(strings.photoLibrary.dataExportFolderUnsupported));
      folderSelected = true;
      await writePhotoExportPackage(directory, libraryId, run, controller.signal, (completed) => {
        setProgress({ runId: run.id, completed, total: run.total_count });
      });
      setNotice(t(strings.photoLibrary.dataExportDownloaded, { count: run.total_count }));
    } catch (cause) {
      if (cause instanceof DOMException && cause.name === "AbortError") {
        if (folderSelected) setNotice(t(strings.photoLibrary.dataExportCanceled));
      } else {
        setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.dataExportFailed));
      }
    } finally {
      controllerRef.current = null;
      setDownloading(false);
    }
  };

  return (
    <section className="flex w-full flex-col gap-3 rounded-control border border-app-border p-3" aria-labelledby="photo-data-export-heading">
      <h3 id="photo-data-export-heading" className="text-sm font-semibold text-app-foreground">
        {t(strings.photoLibrary.dataExportTitle)}
      </h3>
      <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataExportHelp)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={() => void createSnapshot()} disabled={busy || downloading || !libraryId}>
          {t(strings.photoLibrary.dataExportSnapshot)}
        </Button>
        {runsQuery.isLoading && <span role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</span>}
        {runsQuery.isError && <span role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.dataExportFailed)}</span>}
      </div>
      {error && <p role="alert" className="text-xs text-app-danger">{error}</p>}
      {notice && <p role="status" className="text-xs text-app-muted-foreground">{notice}</p>}
      <AlertDialog open={Boolean(confirmRun)} title={t(strings.photoLibrary.dataExportDeleteConfirm)} description="Choose whether to continue." destructive confirmLabel={t(strings.photoLibrary.dataExportDelete)} onConfirm={() => { if (confirmRun) void confirmDeleteSnapshot(confirmRun); }} onCancel={() => setConfirmRun(null)} />
      {downloading && progress && (
        <div className="flex flex-wrap items-center gap-3 rounded-control bg-app-surface-muted p-2" role="status" aria-live="polite">
          <span className="text-xs text-app-foreground">{t(strings.photoLibrary.dataExportProgress, { completed: progress.completed, total: progress.total })}</span>
          <progress max={Math.max(1, progress.total)} value={progress.completed} aria-label={t(strings.photoLibrary.dataExportProgress, { completed: progress.completed, total: progress.total })} className="min-w-32 flex-1" />
          <Button size="sm" variant="secondary" onClick={() => controllerRef.current?.abort()}>{t(strings.photoLibrary.dataExportCancel)}</Button>
        </div>
      )}
      {runs.length === 0 && !runsQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataExportNoSnapshots)}</p> : (
        <ul className="flex flex-col gap-2">
          {runs.map((run) => (
            <li key={run.id} className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-app-border p-2">
              <div className="min-w-0">
                <p className="text-xs font-medium text-app-foreground">{run.library_name} · {t(strings.photoLibrary.dataExportAssetCount, { count: run.total_count })}</p>
                <p className="break-all text-[11px] text-app-muted-foreground">{run.id} · {new Date(run.created_at).toLocaleString()}</p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" variant="secondary" disabled={busy || downloading || run.catalog_snapshot_version !== 1} onClick={() => void downloadSnapshot(run)}>
                  {t(strings.photoLibrary.dataExportDownload)}
                </Button>
                <Button size="sm" variant="secondary" disabled={busy || downloading} onClick={() => void deleteSnapshot(run)}>
                  {t(strings.photoLibrary.dataExportDelete)}
                </Button>
              </div>
              {run.catalog_snapshot_version !== 1 && <p className="w-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataExportSnapshotOutdated)}</p>}
            </li>
          ))}
        </ul>
      )}
      {runsQuery.hasNextPage && (
        <Button size="sm" variant="secondary" disabled={runsQuery.isFetchingNextPage} onClick={() => void runsQuery.fetchNextPage()}>
          {t(strings.photoLibrary.loadMore)}
        </Button>
      )}
    </section>
  );
}

async function writePhotoExportPackage(
  directory: FileSystemDirectoryHandle,
  libraryId: string,
  run: PhotoDataExportRun,
  signal: AbortSignal,
  onProgress: (completed: number) => void,
) {
  const manifest = await readDirectoryJSON(directory, "manifest.json");
  const marker = await readDirectoryJSON(directory, "INCOMPLETE.json");
  if (manifest && manifest.run_id !== run.id) throw new Error(i18n.t(strings.photoLibrary.dataExportFolderRunMismatch));
  if (marker && marker.run_id !== run.id) throw new Error(i18n.t(strings.photoLibrary.dataExportFolderRunMismatch));
  if (!manifest && !marker) {
    if (!isIterableDirectory(directory)) throw new Error(i18n.t(strings.photoLibrary.dataExportFolderUnsupported));
    for await (const _ of directory.entries()) {
      throw new Error(i18n.t(strings.photoLibrary.dataExportFolderNotEmpty));
    }
  }
  let markerState: ExportMarker = {
    format_version: 1,
    library_id: libraryId,
    run_id: run.id,
    verified_assets: 0,
    status: "incomplete",
    updated_at: new Date().toISOString(),
  };
  await writeDirectoryJSON(directory, "INCOMPLETE.json", markerState);
  const config = await photoLibraryClient.getPhotoDataExportConfiguration(libraryId, run.id, signal);
  await writeDirectoryJSON(directory, "collection-configuration.json", config);
  const photos = await directory.getDirectoryHandle("photos", { create: true });
  const metadata = await directory.getDirectoryHandle("metadata", { create: true });
  const assetsHandle = await directory.getFileHandle("assets.jsonl", { create: true });
  const assetsWriter = await assetsHandle.createWritable();
  let completed = 0;
  let cursor: string | null = "";
  try {
    while (cursor !== null) {
      if (isAborted(signal)) throw new DOMException("Export cancelled", "AbortError");
      const page = await photoLibraryClient.listPhotoDataExportItems(libraryId, run.id, cursor, signal);
      for (const item of page.items) {
        if (isAborted(signal)) throw new DOMException("Export cancelled", "AbortError");
        if (!validExportAssetId(item.asset_id) || !/^[a-f0-9]{64}$/i.test(item.sha256) || item.size_bytes <= 0) {
          throw new Error(i18n.t(strings.photoLibrary.dataExportItemInvalid));
        }
        const extension = safePhotoExtension(item.format);
        const assetKey = `sha256:${item.sha256.toLowerCase()}`;
        const filename = `${item.sha256.toLowerCase()}.${extension}`;
        const existing = await readDirectoryFile(photos, filename);
        let verified = existing ? await matchesExportDigest(existing, item) : false;
        if (!verified) {
          const original = await photoLibraryClient.getPhotoDataExportOriginal(libraryId, run.id, item.asset_id, signal);
          if (original.size !== item.size_bytes || !(await matchesExportDigest(original, item))) {
            throw new Error(i18n.t(strings.photoLibrary.dataExportOriginalInvalid, { asset: item.asset_id }));
          }
          await writeDirectoryFile(photos, filename, original);
          verified = true;
        }
        const portableAsset = { ...item, asset_id: undefined, asset_key: assetKey };
        await writeDirectoryJSON(metadata, `${item.sha256.toLowerCase()}.json`, portableAsset);
        await assetsWriter.write(`${JSON.stringify(portableAsset)}\n`);
        completed += 1;
        onProgress(completed);
      }
      markerState = { ...markerState, verified_assets: completed, updated_at: new Date().toISOString() };
      await writeDirectoryJSON(directory, "INCOMPLETE.json", markerState);
      cursor = page.next_cursor || null;
    }
    await assetsWriter.close();
  } catch (error) {
    await assetsWriter.abort().catch(() => undefined);
    throw error;
  }
  if (completed !== run.total_count) throw new Error(i18n.t(strings.photoLibrary.dataExportCountMismatch, { completed, total: run.total_count }));
  const recordsHandle = await directory.getFileHandle("catalog-records.jsonl", { create: true });
  const recordsWriter = await recordsHandle.createWritable();
  let recordCount = 0;
  let recordCursor: string | null = "";
  try {
    while (recordCursor !== null) {
      if (isAborted(signal)) throw new DOMException("Export cancelled", "AbortError");
      const page = await photoLibraryClient.listPhotoDataExportRecords(libraryId, run.id, recordCursor, signal);
      for (const record of page.records) {
        if (!/^sha256:[a-f0-9]{64}$/i.test(record.asset_key) || !record.kind) {
          throw new Error(i18n.t(strings.photoLibrary.dataExportItemInvalid));
        }
        await recordsWriter.write(`${JSON.stringify(record)}\n`);
        recordCount += 1;
      }
      recordCursor = page.next_cursor || null;
    }
    await recordsWriter.close();
  } catch (error) {
    await recordsWriter.abort().catch(() => undefined);
    throw error;
  }
  if (recordCount !== run.record_count) throw new Error(i18n.t(strings.photoLibrary.dataExportRecordCountMismatch, { completed: recordCount, total: run.record_count }));
  await writeDirectoryJSON(directory, "manifest.json", {
    format: "image-tools-photo-data-export",
    format_version: 2,
    run_id: run.id,
    library_id: libraryId,
    library_name: run.library_name,
    timezone: run.timezone,
    created_at: run.created_at,
    asset_count: completed,
    assets_file: "assets.jsonl",
    catalog_record_count: recordCount,
    catalog_records_file: "catalog-records.jsonl",
    configuration_file: "collection-configuration.json",
    catalog_consistency: "sqlite_snapshot_at_run_creation",
    status: "catalog_snapshot_verified",
    package_complete: true,
    contents_note: "Includes original bytes, catalog metadata and relationships, and collection configuration from one SQLite snapshot. Original bytes are independently digest-verified during transfer. This is not a scenario database backup or restore package. Source-folder labels, relative paths, tag labels, and review notes may contain personal information.",
  });
  await directory.removeEntry("INCOMPLETE.json").catch(() => undefined);
}

async function readDirectoryFile(directory: FileSystemDirectoryHandle, name: string): Promise<File | null> {
  try {
    const handle = await directory.getFileHandle(name);
    return await handle.getFile();
  } catch (error) {
    if (error instanceof DOMException && error.name === "NotFoundError") return null;
    throw error;
  }
}

async function readDirectoryJSON(directory: FileSystemDirectoryHandle, name: string): Promise<Record<string, unknown> | null> {
  const file = await readDirectoryFile(directory, name);
  if (!file) return null;
  try {
    const parsed: unknown = JSON.parse(await file.text());
    return isRecord(parsed) ? parsed : null;
  } catch {
    throw new Error(i18n.t(strings.photoLibrary.dataExportManifestInvalid, { name }));
  }
}

async function writeDirectoryFile(directory: FileSystemDirectoryHandle, name: string, blob: Blob): Promise<void> {
  const handle = await directory.getFileHandle(name, { create: true });
  const writable = await handle.createWritable();
  await writable.write(blob);
  await writable.close();
}

async function writeDirectoryJSON(directory: FileSystemDirectoryHandle, name: string, value: unknown): Promise<void> {
  await writeDirectoryFile(directory, name, new Blob([JSON.stringify(value, null, 2)], { type: "application/json" }));
}

async function matchesExportDigest(file: Blob, item: PhotoDataExportItem): Promise<boolean> {
  if (file.size !== item.size_bytes) return false;
  const digest = await globalThis.crypto.subtle.digest("SHA-256", await file.arrayBuffer());
  const hex = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
  return hex.toLowerCase() === item.sha256.toLowerCase();
}

function validExportAssetId(value: string): boolean {
  return /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value);
}

function safePhotoExtension(value: string): string {
  const extension = value.replace(/^\./, "").toLowerCase();
  return /^[a-z0-9]{1,12}$/.test(extension) ? extension : "bin";
}

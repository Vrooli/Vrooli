import { useCallback, useMemo, useState, type ReactNode } from "react";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { SelectControl } from "../../components/ui/select-control";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { NavLink } from "react-router-dom";
import { Download, FolderInput, Images } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { EmptyState } from "../../components/ui/empty-state";
import { Input } from "@vrooli/react-component-library/Input/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { blobUrl, fetchBlob } from "../../api/client";
import { jobsClient } from "../../api/jobs";
import { photoLibraryClient, type PhotoSourceFolder } from "../../api/photoLibrary";
import { errorMessage } from "../../lib/errorMessage";
import { useTranslation } from "../../i18n";
import { SensitiveImage } from "../sensitive/SensitiveImage";
import { operationLabelKey } from "../workspace/operationLabel";
import { excludedResultCount, imageOutputs, type OutputItem } from "./outputs";
import { useReopenOutput } from "./useReopenOutput";
import { PhotoLibraryPanel } from "./PhotoLibraryPanel";

const JOBS_QUERY_KEY = ["jobs"] as const;

const supportedPhotoExtensions = new Set(["jpg", "jpeg", "png", "gif", "webp", "avif", "heic", "tif", "tiff", "bmp"]);

function outputFileName(item: OutputItem): string {
  const leaf = item.resultRef.split("/").pop() || `${item.jobId}.png`;
  return leaf.replace(/[\\/\0]/g, "_").slice(-180);
}

function OutputImportForm({ item, onClose, onOpenPhotos }: { item: OutputItem; onClose: () => void; onOpenPhotos: () => void }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [libraryId, setLibraryId] = useState("");
  const [folderId, setFolderId] = useState("");
  const librariesQuery = useQuery({ queryKey: ["photo-libraries"], queryFn: photoLibraryClient.listLibraries });
  const libraries = librariesQuery.data?.libraries ?? [];
  const selectedLibraryId = libraries.some((library) => library.id === libraryId) ? libraryId : libraries[0]?.id ?? "";
  const foldersQuery = useQuery({
    queryKey: ["photo-folders", selectedLibraryId],
    queryFn: () => photoLibraryClient.listFolders(selectedLibraryId),
    enabled: Boolean(selectedLibraryId),
  });
  const folders: PhotoSourceFolder[] = foldersQuery.data?.folders ?? [];
  const selectedFolderId = folders.some((folder) => folder.id === folderId) ? folderId : folders[0]?.id ?? "";
  const mutation = useMutation({
    mutationFn: async () => {
      const blob = await fetchBlob(item.resultRef);
      const name = outputFileName(item);
      const file = new File([blob], name, { type: blob.type || "application/octet-stream" });
      const relativePath = `generated-outputs/${item.jobId}/${name}`;
      return photoLibraryClient.importFile(selectedLibraryId, selectedFolderId, relativePath, file, "", "", "");
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["photo-assets", selectedLibraryId] });
    },
  });
  const extension = outputFileName(item).split(".").pop()?.toLowerCase() ?? "";
  const supported = supportedPhotoExtensions.has(extension);

  return (
    <section className="flex flex-col gap-3 rounded-panel border border-app-border bg-app-surface p-3" aria-label={t(strings.library.importOutputTitle)}>
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-sm font-medium text-app-foreground">{t(strings.library.importOutputTitle)}</h3>
        <RclButton type="button" onClick={onClose} className="text-xs text-app-primary hover:underline">{t(strings.library.clearSelection)}</RclButton>
      </div>
      <p className="text-xs text-app-muted-foreground">{t(strings.library.importOutputDescription)}</p>
      {librariesQuery.isLoading ? <p role="status" className="text-xs text-app-muted-foreground">{t(strings.library.loading)}</p> : null}
      {librariesQuery.error ? <p role="alert" className="text-xs text-app-danger">{errorMessage(librariesQuery.error, t)}</p> : null}
      {libraries.length > 0 ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.library.importCollection)}
            <SelectControl value={selectedLibraryId} onChange={(event) => { setLibraryId(event.target.value); setFolderId(""); }} className="rounded-control border border-app-border bg-app-surface px-2 py-2 text-sm text-app-foreground">
              {libraries.map((library) => <option key={library.id} value={library.id}>{library.name}</option>)}
            </SelectControl>
          </label>
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.library.importSourceFolder)}
            <SelectControl value={selectedFolderId} onChange={(event) => setFolderId(event.target.value)} disabled={folders.length === 0} className="rounded-control border border-app-border bg-app-surface px-2 py-2 text-sm text-app-foreground disabled:opacity-60">
              {folders.map((folder) => <option key={folder.id} value={folder.id}>{folder.label}</option>)}
            </SelectControl>
          </label>
        </div>
      ) : null}
      {foldersQuery.error ? <p role="alert" className="text-xs text-app-danger">{errorMessage(foldersQuery.error, t)}</p> : null}
      {libraries.length > 0 && !foldersQuery.isLoading && folders.length === 0 ? <p className="text-xs text-app-muted-foreground">{t(strings.library.importNoSourceFolder)}</p> : null}
      {libraries.length === 0 || (!foldersQuery.isLoading && folders.length === 0) ? (
        <Button size="sm" variant="ghost" onClick={onOpenPhotos}>{t(strings.library.openPhotoCollections)}</Button>
      ) : null}
      {!supported ? <p role="alert" className="text-xs text-app-danger">{t(strings.library.importUnsupportedFormat)}</p> : null}
      {mutation.error ? <p role="alert" className="text-xs text-app-danger">{errorMessage(mutation.error, t)}</p> : null}
      {mutation.isSuccess ? <p role="status" className="text-xs text-emerald-700">{t(strings.library.importOutputSuccess)}</p> : null}
      <div>
        <Button size="sm" onClick={() => mutation.mutate()} disabled={!selectedLibraryId || !selectedFolderId || !supported || mutation.isPending || foldersQuery.isLoading}>
          <FolderInput aria-hidden="true" className="me-2 h-4 w-4"  />
          {mutation.isPending ? t(strings.library.importingOutput) : t(strings.library.importToPhotos)}
        </Button>
      </div>
    </section>
  );
}

/** Fetch an output's bytes and trigger a browser download. */
async function downloadOutput(item: OutputItem): Promise<void> {
  const blob = await fetchBlob(item.resultRef);
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = item.resultRef.split("/").pop() || `${item.jobId}.png`;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

/**
 * Library — the outputs gallery. Derived from `ListJobs` (succeeded jobs with a
 * result blob, per the Stage-4 contract decision — no separate outputs
 * backend); each item renders a thumbnail you can open back into the Workspace,
 * filter by operation, multi-select, bulk-download, and explicitly import a
 * result into a configured photo collection. Loading / error / empty / no-match
 * states are all handled. (Output deletion needs a backend verb
 * image-tools doesn't expose yet — see PROGRESS; outputs stay user-owned and
 * removable on disk.)
 */
export function LibraryView() {
  const { t } = useTranslation();
  const reopen = useReopenOutput();
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<ReadonlySet<string>>(() => new Set<string>());
  const [importingOutput, setImportingOutput] = useState<OutputItem | null>(null);
  const [activeView, setActiveView] = useState<"outputs" | "photos">("outputs");

  const jobsQuery = useInfiniteQuery({
    queryKey: JOBS_QUERY_KEY,
    queryFn: ({ pageParam }) => jobsClient.listJobs({ limit: 100, cursor: pageParam }),
    initialPageParam: "",
    getNextPageParam: (lastPage) => lastPage.nextCursor || undefined,
    enabled: activeView === "outputs",
  });

  const allItems = useMemo(
    () => imageOutputs(jobsQuery.data?.pages.flatMap((page) => page.jobs) ?? []),
    [jobsQuery.data],
  );
  const excludedCount = useMemo(
    () => excludedResultCount(jobsQuery.data?.pages.flatMap((page) => page.jobs) ?? []),
    [jobsQuery.data],
  );

  const items = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      return allItems;
    }
    return allItems.filter((item) => {
      const labelKey = operationLabelKey(item.operation);
      const label = labelKey ? t(labelKey) : item.operation;
      return label.toLowerCase().includes(q) || item.operation.toLowerCase().includes(q);
    });
  }, [allItems, query, t]);

  const toggle = useCallback((id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  }, []);

  const allSelected = items.length > 0 && items.every((item) => selected.has(item.jobId));
  const selectAll = useCallback(() => {
    setSelected(allSelected ? new Set<string>() : new Set(items.map((item) => item.jobId)));
  }, [allSelected, items]);

  const clearSelection = useCallback(() => setSelected(new Set<string>()), []);

  const downloadSelected = useCallback(() => {
    const targets = items.filter((item) => selected.has(item.jobId));
    // Sequential (promise chain, not await-in-loop) so the browser doesn't
    // throttle a burst of simultaneous downloads.
    void targets.reduce((chain, item) => chain.then(() => downloadOutput(item)), Promise.resolve());
  }, [items, selected]);

  const selectedCount = items.filter((item) => selected.has(item.jobId)).length;

  let body: ReactNode;
  if (jobsQuery.isLoading) {
    body = (
      <p data-testid={selectors.library.loading} className="text-app-foreground">
        {t(strings.library.loading)}
      </p>
    );
  } else if (jobsQuery.error) {
    body = (
      <p data-testid={selectors.library.error} className="text-app-danger">
        {errorMessage(jobsQuery.error, t)}
      </p>
    );
  } else if (allItems.length === 0) {
    body = (
      <EmptyState
        testId={selectors.library.empty}
        Icon={Images}
        title={t(strings.library.empty)}
        action={
          <NavLink
            to="/workspace"
            className="inline-flex items-center justify-center rounded-control text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-primary/50 disabled:pointer-events-none disabled:opacity-60 border border-app-border text-app-foreground hover:bg-app-surface-muted h-11 px-5"
          >
            {t(strings.library.tryWorkspace)}
          </NavLink>
        }
      />
    );
  } else if (items.length === 0) {
    body = (
      <p data-testid={selectors.library.noMatches} className="text-app-muted-foreground">
        {t(strings.library.noMatches)}
      </p>
    );
  } else {
    body = (
      <ul
        data-testid={selectors.library.grid}
        className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4"
      >
        {items.map((item, index) => {
          const labelKey = operationLabelKey(item.operation);
          const label = labelKey ? t(labelKey) : item.operation;
          return (
            <li
              key={item.jobId}
              data-testid={selectors.library.item({ index: index + 1 })}
              className="flex flex-col gap-2 rounded-panel border border-app-border bg-app-surface p-2"
            >
              <div className="relative">
                <SensitiveImage
                  src={blobUrl(item.resultRef)}
                  sensitive={item.sensitive}
                  alt={t(strings.library.thumbnailAlt, { operation: label })}
                  loading="lazy"
                  wrapperClassName="rounded-control"
                  className="aspect-square w-full rounded-control object-cover animate-develop"
                  onError={(e) => {
                    e.currentTarget.closest("li")?.setAttribute("hidden", "true");
                  }}
                />
                <label className="absolute left-1.5 top-1.5 flex h-6 w-6 items-center justify-center rounded-control bg-app-surface/90">
                  <span className="sr-only">{label}</span>
                  <RclCheckbox
                    data-testid={selectors.library.select({ index: index + 1 })}
                    checked={selected.has(item.jobId)}
                    onChange={() => toggle(item.jobId)}
                    className="h-4 w-4 accent-app-primary"
                  />
                </label>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-xs font-medium text-app-foreground">{label}</span>
                <RclButton
                  type="button"
                  data-testid={selectors.library.open({ index: index + 1 })}
                  onClick={() => void reopen(item)}
                  className="shrink-0 text-xs font-medium text-app-primary hover:underline"
                >
                  {t(strings.library.open)}
                </RclButton>
              </div>
              <Button size="sm" variant="ghost" onClick={() => setImportingOutput(item)}>
                <FolderInput aria-hidden="true" className="me-2 h-4 w-4"  />
                {t(strings.library.importToPhotos)}
              </Button>
            </li>
          );
        })}
      </ul>
    );
  }

  return (
    <div data-testid={selectors.library.root} className="flex flex-col gap-4">
      <div role="tablist" aria-label={t(strings.library.views)} className="flex gap-2 border-b border-app-border">
        <RclButton
          type="button"
          role="tab"
          id="library-outputs-tab"
          aria-controls="library-panel"
          aria-selected={activeView === "outputs"}
          onClick={() => setActiveView("outputs")}
          className="border-b-2 border-transparent px-3 py-2 text-sm text-app-muted-foreground aria-selected:border-app-primary aria-selected:text-app-foreground"
        >
          {t(strings.library.createdOutputs)}
        </RclButton>
        <RclButton
          type="button"
          role="tab"
          id="library-photos-tab"
          aria-controls="library-panel"
          aria-selected={activeView === "photos"}
          onClick={() => setActiveView("photos")}
          className="border-b-2 border-transparent px-3 py-2 text-sm text-app-muted-foreground aria-selected:border-app-primary aria-selected:text-app-foreground"
        >
          {t(strings.photoLibrary.title)}
        </RclButton>
      </div>
      {activeView === "photos" ? (
        <div id="library-panel" role="tabpanel" aria-labelledby="library-photos-tab">
          <PhotoLibraryPanel  />
        </div>
      ) : <div id="library-panel" role="tabpanel" aria-labelledby="library-outputs-tab">
      {excludedCount > 0 && (
        <p role="status" className="mb-3 text-sm text-app-muted-foreground">
          {t(strings.library.excludedResults, { count: excludedCount })}
        </p>
      )}
      {importingOutput ? <OutputImportForm item={importingOutput} onClose={() => setImportingOutput(null)} onOpenPhotos={() => setActiveView("photos")} /> : null}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <p className="text-sm text-app-muted-foreground">{t(strings.library.description)}</p>
        <Input
          data-testid={selectors.library.search}
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label={t(strings.library.searchLabel)}
          placeholder={t(strings.library.searchPlaceholder)}
          className="sm:w-64"
        />
      </div>

      {allItems.length > 0 ? (
        <div className="flex flex-wrap items-center gap-3 text-xs text-app-muted-foreground">
          <span data-testid={selectors.library.count}>
            {t(strings.library.count, { count: items.length })}
          </span>
          <RclButton
            type="button"
            data-testid={selectors.library.selectAll}
            onClick={selectAll}
            className="font-medium text-app-primary hover:underline"
          >
            {t(strings.library.selectAll)}
          </RclButton>
          {selectedCount > 0 ? (
            <>
              <span>{t(strings.library.selected, { count: selectedCount })}</span>
              <RclButton
                type="button"
                data-testid={selectors.library.clearSelection}
                onClick={clearSelection}
                className="font-medium text-app-primary hover:underline"
              >
                {t(strings.library.clearSelection)}
              </RclButton>
              <Button size="sm" data-testid={selectors.library.downloadSelected} onClick={downloadSelected}
                shape="square">
                <Download aria-hidden="true" className="me-2 h-4 w-4"  />
                {t(strings.library.downloadSelected)}
              </Button>
            </>
          ) : null}
        </div>
      ) : null}

      {body}
      {jobsQuery.hasNextPage && (
        <div className="mt-5 flex justify-center">
          <Button
            onClick={() => void jobsQuery.fetchNextPage()}
            disabled={jobsQuery.isFetchingNextPage}
          >
            {jobsQuery.isFetchingNextPage ? t(strings.library.loadingMore) : t(strings.library.loadMore)}
          </Button>
        </div>
      )}
      </div>}
    </div>
  );
}

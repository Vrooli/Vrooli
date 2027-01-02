import { useEffect, useState } from "react";
import { formatTimestamp } from "../i18n/format";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, ArrowDownToLine, Folder, History, Plus, RotateCcw, Upload } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import { photoLibraryClient as library, type PhotoSourceFolder, type PhotoLibrary } from "../api/photoLibrary";
import { restApiUrl } from "../api/client";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { libraryPath, readLibrary, useChange, useLibraryData } from "../photos/data";
import { Choice, InlineError, Switch } from "./fields";
import { useWords } from "../app/words";
import { explainError } from "../app/problems";
import "./LibrarySettings.css";

const ownerLibraries = ["libraries", false] as const;

function LibraryChooser() {
  const { libraryId, selectLibrary } = useWorkspace();
  const w = useWords();
  const [target, select] = useState(libraryId);
  const options = useQuery({
    queryKey: ownerLibraries,
    queryFn: library.listLibraries,
    staleTime: 60_000,
    enabled: !!selectLibrary,
    retry: false,
  });
  if (!options.data || options.data.libraries.length < 2) return null;
  return (
    <section className="tz-library-chooser">
      <h2>{w("Photo libraries")}</h2>
      <div className="tz-form">
        <label>
          {w("Switch library")}
          <select value={target} disabled={!selectLibrary} onChange={(e) => select(e.currentTarget.value)}>
            {options.data.libraries.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>
        </label>
        {target !== libraryId && (
          <button className="line" type="button" disabled={!selectLibrary} onClick={() => selectLibrary?.(target)}>
            {w("Open Photos")}
          </button>
        )}
        {!selectLibrary && <p role="status">{w("Finish importing before switching libraries.")}</p>}
        <InlineError error={options.error} retry={() => void options.refetch()} />
      </div>
    </section>
  );
}

export function LibrarySettings() {
  const w = useWords();
  const { libraryId } = useWorkspace();
  const [confirm, setConfirm] = useState<"face" | "pet">();
  const [query, setQuery] = useSearchParams();
  const [open, setOpen] = useState<"backup" | "history">();
  const fromWelcome = query.get("restore") === "1";
  const dismissBackup = () => {
    setOpen(undefined);
    if (fromWelcome) {
      const next = new URLSearchParams(query);
      next.delete("restore");
      setQuery(next, { replace: true });
    }
  };
  const faces = useLibraryData("face-policy", library.getFacePolicy);
  const pets = useLibraryData("pet-policy", library.getPetPolicy);
  const change = useChange();
  const update = useMutation({
    mutationFn: async ({ kind, value }: { kind: "face" | "pet"; value: boolean }) => {
      const save = kind === "face" ? library.setFaceDetectionEnabled : library.setPetDetectionEnabled;
      if (!(await change(() => save(libraryId, value)))) throw new Error(w("Could not change this setting."));
      setConfirm(undefined);
    },
  });
  const act = (kind: "face" | "pet", value: boolean) => {
    update.reset();
    if (value) update.mutate({ kind, value });
    else setConfirm(kind);
  };
  if (!libraryId) return null;
  return (
    <>
      <LibraryChooser key={libraryId} />
      <section id="library" tabIndex={-1}>
        <h2>{w("Faces")}</h2>
        <InlineError
          error={faces.error || pets.error}
          retry={() => {
            void faces.refetch();
            void pets.refetch();
          }}
        />
        {(faces.isLoading || pets.isLoading) && <p role="status">{w("Opening…")}</p>}
        {!confirm && update.isPending && <p role="status">{w("Saving…")}</p>}
        {!confirm && update.variables?.value && <InlineError error={update.error} />}
        {faces.data && (
          <Switch
            name="Look for people"
            value={faces.data.face_detection_enabled}
            disabled={update.isPending}
            change={(v) => act("face", v)}
          />
        )}
        {pets.data && (
          <Switch
            name="Look for pets"
            value={pets.data.pet_detection_enabled}
            disabled={update.isPending}
            change={(v) => act("pet", v)}
          />
        )}
      </section>
      <FolderList />
      <section>
        <h2>{w("A safe copy")}</h2>
        <button type="button" className="line" onClick={() => setOpen("backup")}>
          <Archive size={19} />
          {w("Take everything with you")}
        </button>
        <button type="button" className="line" onClick={() => setOpen("history")}>
          <History size={19} />
          {w("What happened")}
        </button>
      </section>
      {confirm && (
        <Sheet title={w("Stop looking?")} onClose={() => setConfirm(undefined)}>
          <div className="tz-form">
            <p>{w("Turning this off can remove detection data. Your original photos stay as they are.")}</p>
            <InlineError error={update.error} />
            <button
              type="button"
              className="solid"
              disabled={update.isPending}
              onClick={() => update.mutate({ kind: confirm, value: false })}
            >
              {w("Turn off")}
            </button>
          </div>
        </Sheet>
      )}
      {(fromWelcome || open === "backup") && <Backup close={dismissBackup} />}
      {open === "history" && <HistorySheet close={() => setOpen(undefined)} />}
    </>
  );
}

export function FolderList({ simple = false }: { simple?: boolean }) {
  const w = useWords();
  const { libraryId, bringIn } = useWorkspace();
  const [removed, setRemoved] = useState(false);
  const folders = useLibraryData(removed ? "removed-folders" : "folders", (id) =>
    library.listFolders(id, removed ? "removed" : "active"),
  );
  const [selected, set] = useState<PhotoSourceFolder>();
  const change = useChange();
  return (
    <section>
      <h2>{w(simple ? "Where your photos are" : "Folders")}</h2>
      <InlineError error={folders.error} retry={() => void folders.refetch()} />
      {folders.isLoading && <p role="status">{w("Opening…")}</p>}
      {!folders.error && folders.data?.folders.length === 0 && (
        <p className="soft">{w(removed ? "No removed folders." : "No connected folders.")}</p>
      )}
      {folders.data?.folders.map((folder) => (
        <div key={folder.id} className="ht-row">
          <Folder size={19} />
          <span>{folder.label}</span>
          {removed ? (
            <button
              className="line"
              type="button"
              onClick={() => void change(() => library.restoreSourceFolder(libraryId, folder.id))}
            >
              {w("Restore")}
            </button>
          ) : (
            <button type="button" className="line" onClick={() => set(folder)}>
              {w("Folder rules")}
            </button>
          )}
        </div>
      ))}
      <div className="ht-actions">
        <button className="line" type="button" onClick={bringIn}>
          <Plus size={18} />
          {w("Add a folder")}
        </button>
        {!simple && (
          <button type="button" className="line" onClick={() => setRemoved(!removed)}>
            {w(removed ? "Active folders" : "Removed folders")}
          </button>
        )}
        {!simple && (
          <Link className="line" to="/activity">
            {w("Check imports")}
          </Link>
        )}
      </div>
      {selected && <FolderSettings folder={selected} close={() => set(undefined)} />}
    </section>
  );
}

function FolderSettings({ folder, close }: { folder: PhotoSourceFolder; close: () => void }) {
  const w = useWords();
  const { libraryId } = useWorkspace();
  const [name, setName] = useState(folder.label);
  const [settings, set] = useState(folder.settings);
  const [remove, confirm] = useState(false);
  const [showMoves, toggle] = useState(false);
  const change = useChange();
  const apply = useMutation({
    mutationFn: async () => {
      const ok = remove
        ? await change(() => library.removeSourceFolder(libraryId, folder.id))
        : await change(() => library.updateSourceFolder(libraryId, folder.id, name.trim(), settings));
      if (!ok) throw new Error(w("Check the folder name and rules, then try again."));
    },
    onSuccess: close,
  });
  return (
    <Sheet title={w("Folder rules")} onClose={close}>
      <form
        className="tz-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!remove && name.trim() && !apply.isPending) apply.mutate();
        }}
      >
        <label>
          {w("Name")}
          <input required value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <Switch
          name="Include subfolders"
          value={settings.recursive}
          change={(recursive) => set({ ...settings, recursive })}
        />
        {settings.recursive && (
          <label>
            {w("Maximum depth")}
            <input
              type="number"
              min={0}
              required
              value={settings.max_depth}
              onChange={(e) => set({ ...settings, max_depth: Number(e.target.value) })}
            />
          </label>
        )}
        <Switch
          name="Keep the folder layout"
          value={settings.preserve_hierarchy}
          change={(v) => set({ ...settings, preserve_hierarchy: v })}
        />
        <Switch
          name="Suggest categories"
          value={settings.suggest_categories_on_import}
          change={(v) => set({ ...settings, suggest_categories_on_import: v })}
        />
        <Choice
          name="File details"
          value={settings.metadata_policy ?? ""}
          change={(v) => set({ ...settings, metadata_policy: v })}
          options={[
            ["", "Default"],
            ["none", "None"],
            ["basic", "Basic"],
            ["descriptive", "Full"],
          ]}
        />
        <Choice
          name="Duplicates"
          value={settings.duplicate_handling ?? "merge"}
          change={(v) => set({ ...settings, duplicate_handling: v })}
          options={[
            ["merge", "Merge"],
            ["link_only", "Link only"],
          ]}
        />
        {(["include_patterns", "exclude_patterns", "default_tags", "accepted_formats"] as const).map((field, i) => (
          <label key={field}>
            {w(["Include patterns", "Exclude patterns", "Default tags", "Formats"][i] || field)}
            <input
              defaultValue={settings[field]?.join(", ")}
              onChange={(e) =>
                set({
                  ...settings,
                  [field]: e.target.value
                    .split(",")
                    .map((s) => s.trim())
                    .filter(Boolean),
                })
              }
            />
          </label>
        ))}
        <button className="line" type="button" onClick={() => toggle(!showMoves)}>
          {w("A file moved")}
        </button>
        {showMoves && <MovedFile folder={folder} />}
        {remove && (
          <p>{w("Remove the folder from future imports? The pictures already here stay in the library.")}</p>
        )}
        <InlineError error={apply.error} />
        {apply.isPending && <p role="status">{w("Saving…")}</p>}
        <div className="ht-actions">
          {remove ? (
            <button className="solid" type="button" disabled={apply.isPending} onClick={() => apply.mutate()}>
              {w("Remove folder")}
            </button>
          ) : (
            <button className="solid" type="submit" disabled={apply.isPending || !name.trim()}>
              {w("Apply")}
            </button>
          )}
          <button
            className="line"
            type="button"
            disabled={apply.isPending}
            onClick={() => {
              apply.reset();
              confirm(!remove);
            }}
          >
            {w(remove ? "Cancel" : "Remove folder")}
          </button>
        </div>
      </form>
    </Sheet>
  );
}

function MovedFile({ folder }: { folder: PhotoSourceFolder }) {
  const w = useWords();
  const { libraryId } = useWorkspace();
  const [from, choose] = useState("");
  const [to, set] = useState("");
  const change = useChange();
  const locations = useInfiniteQuery({
    queryKey: ["library", libraryId, "paths", folder.id],
    initialPageParam: "",
    queryFn: ({ pageParam }) => library.listSourceFolderLocations(libraryId, folder.id, pageParam),
    getNextPageParam: (p) => p.next_cursor || undefined,
  });
  const paths = locations.data?.pages.flatMap((p) => p.locations) ?? [];
  const relink = async () => {
    const item = paths.find((p) => p.relative_path === from);
    if (
      item &&
      (await change(
        () =>
          library.relinkSourceFolderLocation(libraryId, folder.id, {
            from_relative_path: from,
            to_relative_path: to.trim(),
            sha256: item.sha256,
            size_bytes: item.size_bytes,
            source_modified_at: item.source_modified_at || "",
          }),
        w("File linked"),
      ))
    ) {
      choose("");
      set("");
    }
  };
  return (
    <>
      <InlineError
        error={locations.error}
        retry={() => void (locations.isFetchNextPageError ? locations.fetchNextPage() : locations.refetch())}
      />
      {locations.isFetching && <p role="status">{w("Opening…")}</p>}
      <label>
        {w("Previous path")}
        <select value={from} onChange={(e) => choose(e.target.value)}>
          <option value="">{w("Choose a file")}</option>
          {paths.map((p) => (
            <option key={p.relative_path}>{p.relative_path}</option>
          ))}
        </select>
      </label>
      {locations.hasNextPage && (
        <button
          type="button"
          className="line"
          disabled={locations.isFetching}
          onClick={() => void locations.fetchNextPage()}
        >
          {w("Show more")}
        </button>
      )}
      <label>
        {w("New path")}
        <input value={to} onChange={(e) => set(e.target.value)} />
      </label>
      <button
        className="line"
        type="button"
        disabled={!from || !to.trim() || from === to.trim()}
        onClick={() => void relink()}
      >
        {w("Link file")}
      </button>
    </>
  );
}

function HistorySheet({ close }: { close: () => void }) {
  const w = useWords();
  const { libraryId } = useWorkspace();
  const events = useInfiniteQuery({
    queryKey: ["library", libraryId, "events"],
    initialPageParam: "",
    queryFn: ({ pageParam }) => library.listAuditEvents(libraryId, pageParam),
    getNextPageParam: (p) => p.next_cursor || undefined,
  });
  const entries = events.data?.pages.flatMap((p) => p.events);
  return (
    <Sheet title={w("What happened")} onClose={close}>
      <InlineError
        error={events.error}
        retry={() => void (events.isFetchNextPageError ? events.fetchNextPage() : events.refetch())}
      />
      {events.isFetching && <p role="status">{w("Opening…")}</p>}
      {entries?.length === 0 && <p>{w("No changes yet.")}</p>}
      {entries?.map((e) => (
        <div className="ht-row" key={e.id}>
          <span>
            {w(e.event_type.replace(/_/g, " "))}
            <small>{formatTimestamp(e.occurred_at)}</small>
          </span>
          {e.quantity} {e.outcome}
        </div>
      ))}
      {events.hasNextPage && (
        <button
          type="button"
          className="line"
          disabled={events.isFetching}
          onClick={() => void events.fetchNextPage()}
        >
          {w("Older changes")}
        </button>
      )}
    </Sheet>
  );
}

type Restored = { library_id: string; assets: number; albums: number; subjects: number; steps: number };

function Backup({ close }: { close: () => void }) {
  const w = useWords();
  const { libraryId, selectLibrary } = useWorkspace();
  const client = useQueryClient();
  const [separate, create] = useState(false);
  const [name, rename] = useState("");
  const [created, remember] = useState<PhotoLibrary>();
  const [file, choose] = useState<File>();
  const [policies, set] = useState(false);
  const config = file?.name.toLowerCase().endsWith(".json");
  const archive = file?.name.toLowerCase().endsWith(".zip");
  const newLibrary = separate && archive;
  const destination = async (signal: AbortSignal) => {
    if (!newLibrary) return libraryId;
    if (created) return created.id;
    const current = client
      .getQueryData<{ libraries: PhotoLibrary[] }>(ownerLibraries)
      ?.libraries.find((l) => l.id === libraryId);
    const target = await library.createLibrary(
      name.trim(),
      current?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
      signal,
    );
    // A lost restore reply must not create another destination on retry.
    remember(target);
    await client.cancelQueries({ queryKey: ownerLibraries });
    client.setQueryData<{ libraries: PhotoLibrary[] }>(ownerLibraries, (prev) => ({
      libraries: [...(prev?.libraries ?? []).filter((l) => l.id !== target.id), target],
    }));
    return target.id;
  };
  const restore = useMutation({
    mutationFn: async ({ signal }: AbortController) => {
      if (!file || !/\.(zip|json)$/i.test(file.name))
        throw new Error(w("Choose a library ZIP or a settings JSON file."));
      if (config) {
        if (file.size > 8 * 1024 ** 2) throw new Error(w("Choose a settings file of 8 MiB or less."));
        let values: unknown;
        try {
          values = JSON.parse(await file.text());
        } catch {
          throw new Error(w("Choose a library ZIP or a settings JSON file."));
        }
        return library.importConfiguration(libraryId, values, policies, signal);
      }
      const id = await destination(signal);
      const result = await readLibrary<Restored | null>(id, "/restore", "POST", file, signal);
      if (
        result?.library_id !== id ||
        ![result.assets, result.albums, result.subjects, result.steps].every(
          (n) => Number.isSafeInteger(n) && n >= 0,
        )
      )
        throw new Error(w("Check Photos before trying again. The library did not confirm the restore."));
      return result;
    },
    onSettled: (report) => {
      if (!report && newLibrary) void client.invalidateQueries({ queryKey: ownerLibraries });
      void client.invalidateQueries({
        queryKey: ["library", report && "library_id" in report ? report.library_id : libraryId],
      });
    },
  });
  const controller = restore.variables;
  useEffect(() => () => controller?.abort(), [controller]);
  const exportConfig = useMutation({
    mutationFn: async () => {
      const url = URL.createObjectURL(await library.exportConfiguration(libraryId));
      const link = document.createElement("a");
      link.href = url;
      link.download = "library-settings.json";
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
    },
  });
  const report = restore.data;
  const busy = restore.isPending || exportConfig.isPending;
  return (
    <Sheet
      title={w("Take everything with you")}
      onClose={() => {
        if (restore.isPending) controller?.abort();
        else close();
      }}
    >
      {report ? (
        <div className="tz-form tz-restore">
          <p role="status">{w("assets" in report ? "Library restored" : "Settings merged")}</p>
          <dl>
            {"assets" in report ? (
              <>
                <dt>{w("Photos and videos")}</dt>
                <dd>{report.assets}</dd>
                <dt>{w("Steps")}</dt>
                <dd>{report.steps}</dd>
              </>
            ) : (
              <>
                <dt>{w("Folders")}</dt>
                <dd>{report.folders}</dd>
                <dt>{w("Tags")}</dt>
                <dd>{report.tags}</dd>
              </>
            )}
            <dt>{w("Albums")}</dt>
            <dd>{report.albums}</dd>
            <dt>{w("People and pets")}</dt>
            <dd>{report.subjects}</dd>
          </dl>
          {"pet_job_cancellation_failures" in report && report.pet_job_cancellation_failures > 0 && (
            <p role="alert">{w("Some pet detection jobs could not be stopped. Check Activity.")}</p>
          )}
          {"library_id" in report && report.library_id !== libraryId ? (
            <button
              className="solid"
              type="button"
              disabled={!selectLibrary}
              onClick={() => selectLibrary?.(report.library_id)}
            >
              {w("Open Photos")}
            </button>
          ) : (
            <Link className="solid" to="/">
              {w("Open Photos")}
            </Link>
          )}
        </div>
      ) : (
        <div className="tz-form tz-restore">
          <p>{w("Keep this copy somewhere safe. It can include Private photos.")}</p>
          <a className="line" href={restApiUrl(libraryPath(libraryId) + "/backup")} download>
            <ArrowDownToLine size={18} />
            {w("Download library")}
          </a>
          <button className="line" type="button" disabled={busy} onClick={() => exportConfig.mutate()}>
            <Upload size={18} />
            {w("Export library settings")}
          </button>
          {exportConfig.error && <InlineError error={w(explainError(exportConfig.error).message)} />}
          {exportConfig.isPending && <p role="status">{w("Preparing your download…")}</p>}
          <label>
            {w("Restore a ZIP into an empty library, or merge a settings file")}
            <input
              disabled={busy}
              type="file"
              accept=".zip,.json"
              onChange={(e) => {
                restore.reset();
                exportConfig.reset();
                set(false);
                choose(e.target.files?.[0]);
              }}
            />
          </label>
          {archive && selectLibrary && (
            <Switch
              name="Restore to a new library"
              disabled={busy}
              value={separate}
              change={(v) => {
                restore.reset();
                create(v);
              }}
              note={w("The current library stays as it is.")}
            />
          )}
          {newLibrary && (
            <label>
              {w("Library name")}
              <input
                type="text"
                required
                disabled={busy || !!created}
                maxLength={120}
                value={name}
                onChange={(e) => {
                  restore.reset();
                  rename(e.currentTarget.value);
                }}
              />
            </label>
          )}
          {config && (
            <Switch
              name="Include detection settings"
              value={policies}
              disabled={busy}
              change={set}
              note={w("Applying these settings can remove face or pet matches.")}
            />
          )}
          {restore.error && (
            <InlineError
              error={
                controller?.signal.aborted
                  ? w("Check Photos and Settings before trying again. The library may have saved your changes.")
                  : w(explainError(restore.error).message)
              }
            />
          )}
          {restore.isPending && (
            <>
              <p role="status">
                {w(config ? "Merging settings…" : "Checking and restoring the library… Keep this tab open.")}
              </p>
              <button type="button" className="line" onClick={() => controller?.abort()}>
                {w("Stop waiting")}
              </button>
            </>
          )}
          <button
            className="solid"
            type="button"
            disabled={busy || !file || !!(newLibrary && (!name.trim() || !selectLibrary))}
            onClick={() => restore.mutate(new AbortController())}
          >
            <RotateCcw size={18} />
            {w(config ? "Merge settings" : newLibrary && !created ? "Create and restore" : "Restore library")}
          </button>
        </div>
      )}
    </Sheet>
  );
}

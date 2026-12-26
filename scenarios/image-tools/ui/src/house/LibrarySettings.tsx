import { useState } from "react";
import { formatTimestamp } from "../i18n/format";
import { useInfiniteQuery, useMutation } from "@tanstack/react-query";
import { Archive, ArrowDownToLine, Folder, History, Plus, RotateCcw, Upload } from "lucide-react";
import { Link } from "react-router-dom";
import { photoLibraryClient as library, type PhotoSourceFolder } from "../api/photoLibrary";
import { restApiUrl } from "../api/client";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { libraryPath, readLibrary, useChange, useLibraryData } from "../photos/data";
import { Choice, InlineError, Switch } from "./fields";
import { useWords } from "../app/words";

export function LibrarySettings() {
  const w = useWords();
  const { libraryId } = useWorkspace();
  const [confirm, setConfirm] = useState<"face" | "pet">();
  const [open, setOpen] = useState<"backup" | "history">();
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
  const act = (kind: "face" | "pet", value: boolean) => (value ? update.mutate({ kind, value }) : setConfirm(kind));
  if (!libraryId) return null;
  return (
    <>
      <section>
        <h2>{w("Faces")}</h2>
        <InlineError
          error={faces.error || pets.error}
          retry={() => {
            void faces.refetch();
            void pets.refetch();
          }}
        />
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
      {open === "backup" && <Backup close={() => setOpen(undefined)} />}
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
  const apply = async () => {
    const ok = remove
      ? await change(() => library.removeSourceFolder(libraryId, folder.id))
      : await change(() => library.updateSourceFolder(libraryId, folder.id, name, settings));
    if (ok) close();
  };
  return (
    <Sheet title={w("Folder rules")} onClose={close}>
      <form
        className="tz-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!remove) void apply();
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
        <div className="ht-actions">
          {remove ? (
            <button className="solid" type="button" onClick={() => void apply()}>
              {w("Remove folder")}
            </button>
          ) : (
            <button className="solid" type="submit">
              {w("Apply")}
            </button>
          )}
          <button className="line" type="button" onClick={() => confirm(!remove)}>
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
      <InlineError error={locations.error} />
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
        <button type="button" className="line" onClick={() => void locations.fetchNextPage()}>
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
      <InlineError error={events.error} retry={() => void events.refetch()} />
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
        <button type="button" className="line" onClick={() => void events.fetchNextPage()}>
          {w("Older changes")}
        </button>
      )}
    </Sheet>
  );
}

function Backup({ close }: { close: () => void }) {
  const w = useWords();
  const { libraryId, notify } = useWorkspace();
  const [file, choose] = useState<File>();
  const [policies, set] = useState(false);
  const config = file?.name.toLowerCase().endsWith(".json");
  const restore = useMutation({
    mutationFn: async () => {
      if (!file) return;
      if (config) await library.importConfiguration(libraryId, JSON.parse(await file.text()), policies);
      else await readLibrary(libraryId, "/restore", "POST", file);
    },
    onSuccess: () => {
      window.location.assign("./");
    },
  });
  const exportConfig = async () => {
    try {
      const url = URL.createObjectURL(await library.exportConfiguration(libraryId));
      const link = document.createElement("a");
      link.href = url;
      link.download = "library-settings.json";
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
    } catch (e) {
      notify(String(e));
    }
  };
  return (
    <Sheet title={w("Take everything with you")} onClose={close}>
      <div className="tz-form">
        <p>{w("Keep this copy somewhere safe. It can include Private photos.")}</p>
        <a className="line" href={restApiUrl(libraryPath(libraryId) + "/backup")} download>
          <ArrowDownToLine size={18} />
          {w("Download library")}
        </a>
        <button className="line" type="button" onClick={() => void exportConfig()}>
          <Upload size={18} />
          {w("Export library settings")}
        </button>
        <label>
          {w("Restore a ZIP into an empty library, or merge a settings file")}
          <input type="file" accept=".zip,.json" onChange={(e) => choose(e.target.files?.[0])} />
        </label>
        {config && <Switch name="Include detection settings" value={policies} change={set} />}
        <InlineError error={restore.error} />
        <button
          className="solid"
          type="button"
          disabled={restore.isPending || !file}
          onClick={() => restore.mutate()}
        >
          <RotateCcw size={18} />
          {w(config ? "Merge settings" : "Restore library")}
        </button>
      </div>
    </Sheet>
  );
}

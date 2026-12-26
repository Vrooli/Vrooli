import { useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FolderPlus, Paintbrush, Plus, Trash2 } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { adaptersClient, listAdapters, type Adapter } from "../api/evidence";
import { modelsClient } from "../api/models";
import { tools, toolById } from "../api/tools.generated";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { jsonRequest, photoUrl, useLibraryData } from "../photos/data";
import { edit, wordTool } from "../studio/model";
import { bytes, refreshModels } from "./data";
import { Choice, InlineError, Switch } from "./fields";
import { useWords } from "../app/words";

export function Learned({ query }: { query: string }) {
  const w = useWords();
  const { expert, libraryId } = useWorkspace();
  const subjects = useLibraryData("subjects", library.listSubjects);
  const adapters = useQuery({ queryKey: ["studio-adapters"], queryFn: listAdapters, retry: false });
  const [selected, set] = useState<Adapter>();
  const folders = useQuery({
    queryKey: ["style-folders"],
    queryFn: () => jsonRequest<Record<string, string>>("/adapters/folders"),
    retry: false,
  });
  const [folder, filter] = useState("");
  const groups = Array.from(new Set(Object.values(folders.data ?? {}))).sort();
  const matches =
    adapters.data?.filter(
      (a) =>
        (!folder || folder === folders.data?.[a.id]) &&
        [a.name, a.id, a.kind, a.architecture, folders.data?.[a.id]].join(" ").toLocaleLowerCase().includes(query),
    ) ?? [];
  const styles = matches.filter((a) => a.kind === "lora");
  const helpers = matches.filter((a) => a.kind !== "lora");
  return (
    <>
      <section className="ht-group">
        <h2>{w("People and pets")}</h2>
        <p className="soft">{w("Use a photo as a reference. No training is needed.")}</p>
        <InlineError error={subjects.error} retry={() => void subjects.refetch()} />
        <div className="ht-styles">
          {subjects.data?.subjects
            .filter((s) => s.label.toLowerCase().includes(query))
            .map((s) => (
              <Link
                className="ht-style"
                key={s.id}
                to={
                  s.cover_asset_id && edit
                    ? "/studio/" + encodeURIComponent(s.cover_asset_id) + "?tool=" + edit.id
                    : "/collections"
                }
              >
                <span>
                  {s.cover_asset_id ? (
                    <img alt="" src={photoUrl(libraryId, s.cover_asset_id, true)} />
                  ) : (
                    s.label.slice(0, 1)
                  )}
                </span>
                <b>{s.label}</b>
                <small>{w("From your own photos")}</small>
              </Link>
            ))}
          <Link className="ht-style" to="/collections">
            <span>
              <Plus size={32} />
            </span>
            <b>{w("People and pets")}</b>
            <small>{w("In Collections")}</small>
          </Link>
        </div>
      </section>
      <InlineError error={adapters.error} retry={() => void adapters.refetch()} />
      <InlineError error={folders.error} retry={() => void folders.refetch()} />
      {groups.length > 0 && (
        <label className="ht-row ht-family">
          <FolderPlus size={18} />
          {w("Folders")}
          <select className="tz-input" value={folder} onChange={(e) => filter(e.target.value)}>
            <option value="">{w("Everything")}</option>
            {groups.map((g) => (
              <option key={g}>{g}</option>
            ))}
          </select>
        </label>
      )}
      <section className="ht-group">
        <h2>
          {w("Styles")}
          <small>{styles.length}</small>
        </h2>
        {!styles.length && !adapters.isLoading && <p className="soft">{w("Use Add to bring in a style.")}</p>}
        <div className="ht-styles">
          {styles.map((style) => (
            <button className="ht-style" type="button" key={style.id} onClick={() => set(style)}>
              <span>
                <Paintbrush size={30} />
              </span>
              <b>{style.name || style.id}</b>
              <small>
                {style.architecture} · {bytes(style.sizeMbApprox * 1e6)}
              </small>
              <small>
                {[
                  folders.data?.[style.id],
                  expert ? style.kind : w(style.install?.installed ? "On this computer" : "Get"),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            </button>
          ))}
        </div>
      </section>
      {helpers.length > 0 && (
        <section className="ht-group">
          <h2>
            {w("Helpers")}
            <small>{helpers.length}</small>
          </h2>
          <p className="soft">{w("Small add-ons that help a model follow a pose, an outline or a photo.")}</p>
          {helpers.map((a) => (
            <button className="ht-row ht-open" type="button" key={a.id} onClick={() => set(a)}>
              <span>
                {a.name}
                <small>
                  {a.architecture} · {a.preprocessor || a.kind}
                </small>
              </span>
              {bytes(a.sizeMbApprox * 1e6)}
            </button>
          ))}
        </section>
      )}
      {selected && (
        <AdapterSheet
          entry={selected}
          folders={folders.data}
          moved={() => {
            filter("");
            void folders.refetch();
          }}
          close={() => set(undefined)}
        />
      )}
    </>
  );
}

function AdapterSheet({
  entry: a,
  close,
  folders,
  moved,
}: {
  entry: Adapter;
  close: () => void;
  folders?: Record<string, string>;
  moved: () => void;
}) {
  const w = useWords();
  const { notify } = useWorkspace();
  const client = useQueryClient();
  const [remove, set] = useState(false);
  const [folder, rename] = useState(folders?.[a.id] ?? "");
  const move = useMutation({
    mutationFn: () => jsonRequest<undefined>("/adapters/folders", "PUT", { id: a.id, folder: folder.trim() }),
    onSuccess: () => {
      moved();
      close();
    },
  });
  const change = useMutation({
    mutationFn: async (action: "get" | "remove" | "enable") => {
      if (action === "enable") await adaptersClient.setAdapterEnabled({ id: a.id, enabled: !a.enabled });
      if (action === "remove") await adaptersClient.removeAdapter({ id: a.id });
      if (action === "get") {
        const install = await adaptersClient.installAdapter({ id: a.id });
        notify(w(install.alreadyInstalled ? "Already installed" : "Download started"));
      }
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ["studio-adapters"] });
      void client.invalidateQueries({ queryKey: ["jobs"] });
      close();
    },
  });
  return (
    <Sheet title={a.name || a.id} onClose={close}>
      <div className="tz-form">
        <p>
          {a.kind} · {a.architecture} · {bytes(a.sizeMbApprox * 1e6)}
        </p>
        <p>
          {[a.capabilityLabels?.license, a.capabilityLabels?.commercialUseNotes, a.pending]
            .filter(Boolean)
            .join(" · ")}
        </p>
        <Switch
          name="Available for work"
          value={a.enabled}
          change={() => change.mutate("enable")}
          disabled={change.isPending}
        />
        {a.install?.installed ? (
          <>
            {a.enabled && a.ready && a.kind === "lora" && wordTool && (
              <Link className="solid" to={"/studio/new?tool=" + wordTool.id + "&adapter=" + encodeURIComponent(a.id)}>
                {w("Use it")}
              </Link>
            )}
            {remove && <p>{w("Remove this download? Pictures you made stay here.")}</p>}
            <button
              className="line"
              type="button"
              disabled={change.isPending}
              onClick={() => (remove ? change.mutate("remove") : set(true))}
            >
              <Trash2 size={16} />
              {w(remove ? "Confirm removal" : "Remove")}
            </button>
          </>
        ) : (
          <button className="solid" type="button" disabled={change.isPending} onClick={() => change.mutate("get")}>
            {w("Get")}
          </button>
        )}
        {folders && (
          <>
            <label>
              {w("Folder name")}
              <input
                list="style-folders"
                maxLength={80}
                value={folder}
                onChange={(e) => rename(e.currentTarget.value)}
              />
              <datalist id="style-folders">
                {Array.from(new Set(Object.values(folders))).map((v) => (
                  <option key={v} value={v} />
                ))}
              </datalist>
            </label>
            <button
              className="line"
              type="button"
              disabled={move.isPending || folder.trim() === (folders[a.id] ?? "")}
              onClick={() => move.mutate()}
            >
              <FolderPlus size={16} />
              {w(folder.trim() ? "Move to folder" : "Remove from folder")}
            </button>
          </>
        )}
        <InlineError error={change.error || move.error} />
      </div>
    </Sheet>
  );
}

type Source = "model" | "style" | "local";

export function ImportTools({ close, styles }: { close: () => void; styles: boolean }) {
  const w = useWords();
  const { notify } = useWorkspace();
  const client = useQueryClient();
  const local = client.getQueryData<{ mode: string }>(["access"])?.mode === "personal_local";
  const sources: [Source, string][] = [
    ["model", "Model"],
    ["style", "Style"],
  ];
  if (local) sources.push(["local", "Local file"]);
  const [kind, setKind] = useState<Source>(styles ? "style" : "model");
  const [source, setSource] = useState("");
  const [id, setId] = useState("");
  const [name, setName] = useState("");
  const [operation, select] = useState(wordTool?.id ?? "");
  const [backend, setBackend] = useState("");
  const [family, setFamily] = useState("");
  const [rights, attest] = useState(false);
  const inspect = useMutation({
    mutationFn: async () =>
      kind === "style"
        ? adaptersClient.inspectAdapterSource({ source: source.trim() })
        : modelsClient.inspectModelSource({ source: source.trim() }),
    onSuccess: (r) => {
      setId(r.proposed?.id ?? "");
      setName(r.proposed?.name ?? "");
      setFamily(r.architecture?.architecture ?? "");
    },
  });
  const proposal = inspect.data;
  const add = useMutation({
    mutationFn: async () => {
      const details = {
        id: id.trim(),
        name: name.trim(),
        source: source.trim(),
        architecture: family,
        attestCommercialRights: rights,
      };
      if (kind === "local") {
        await modelsClient.addCustomModel({
          model: { id: details.id, name: details.name, backend: backend.trim(), operations: [operation] },
          localPath: details.source,
        });
        return "";
      }
      const result =
        kind === "style" ? await adaptersClient.importAdapter(details) : await modelsClient.importModel(details);
      return result.jobId;
    },
    onSuccess: (id) => {
      refreshModels(client);
      void client.invalidateQueries({ queryKey: ["studio-adapters"] });
      void client.invalidateQueries({ queryKey: ["jobs"] });
      notify(w(id ? "Download started" : "Added to the toolkit"));
      close();
    },
  });
  const reset = () => {
    inspect.reset();
    add.reset();
    attest(false);
    setFamily("");
    setName("");
    setId("");
  };
  const busy = inspect.isPending || add.isPending;
  return (
    <Sheet title={w("Add")} onClose={close}>
      <form
        className="tz-form"
        onSubmit={(event) => {
          event.preventDefault();
          if (kind === "local" || proposal) add.mutate();
          else inspect.mutate();
        }}
      >
        <Choice
          name="Add"
          disabled={busy}
          value={kind}
          change={(v) => {
            reset();
            setSource("");
            setKind(v);
          }}
          options={sources}
        />
        <label>
          {w(kind === "local" ? "Path on this computer" : "Hugging Face link or repository")}
          <input
            required
            disabled={busy}
            value={source}
            onChange={(e) => {
              reset();
              setSource(e.target.value);
            }}
          />
        </label>
        {kind === "local" ? (
          <>
            <label>
              {w("For tool")}
              <select required value={operation} onChange={(e) => select(e.target.value)}>
                {tools
                  .filter((t) => t.engine === "ai")
                  .map((t) => (
                    <option key={t.id} value={t.id}>
                      {w(t.name)}
                    </option>
                  ))}
              </select>
            </label>
            <label>
              {w("Backend")}
              <input required value={backend} onChange={(e) => setBackend(e.target.value)} />
            </label>
          </>
        ) : !proposal ? (
          <p className="soft">{w("Check the source online before downloading its files. No photos are sent.")}</p>
        ) : (
          <>
            <p>
              {proposal.repoId} · {proposal.license || w("Terms unknown")} · {bytes(Number(proposal.sizeBytes))}
            </p>
            {"offeredOperations" in proposal && (
              <p>{proposal.offeredOperations.map((op) => w(toolById[op]?.name || op)).join(", ")}</p>
            )}
            <label>
              {w("Model family")}
              <input value={family} onChange={(e) => setFamily(e.target.value)} />
            </label>
            <Switch name="I hold the commercial rights" value={rights} change={attest} />
          </>
        )}
        {(proposal || kind === "local") && (
          <>
            <label>
              {w("Identifier")}
              <input required value={id} onChange={(e) => setId(e.target.value)} />
            </label>
            <label>
              {w("Name")}
              <input value={name} onChange={(e) => setName(e.target.value)} />
            </label>
          </>
        )}
        <InlineError error={inspect.error || add.error} />
        <button className="solid" disabled={busy || !source.trim()}>
          {w(busy ? "Working…" : kind === "local" ? "Add model" : proposal ? "Add and download" : "Check online")}
        </button>
      </form>
    </Sheet>
  );
}

import { selectors } from "../consts/selectors";
import { useGo } from "../app/navigation";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Cloud, Download, Image, Plus, Search } from "lucide-react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { useWorkspace } from "../app/workspace";
import { IconButton, Sheet } from "../app/controls";
import { tools, toolById, toolGroups, type Tool } from "../api/tools.generated";
import { stepsApi, type Picture } from "../api/steps";
import { PhotoPicker } from "../studio/PhotoPicker";
import { SettingsList } from "../studio/SettingsList";
import { ToolIcon } from "../studio/ToolIcon";
import { cardTools, clipTools } from "../studio/model";
import { useWords } from "../app/words";
import { bytes, useModels } from "./data";
import { InlineError } from "./fields";
import { Models } from "./Models";
import { ImportTools, Learned } from "./Learned";
import { Tryout } from "./Tryout";
import { catalogBytes, managed, remote } from "./modelStatus";
import "./toolkit.css";

const images = import.meta.glob<string>("../assets/toolkit/*.webp", {
  eager: true,
  query: "?url",
  import: "default",
});
const tabs = [
  ["tools", "Tools"],
  ["models", "Models"],
  ["learned", "Learned"],
  ["mine", "Your tools"],
] as const;
const groups = Array.from(new Set([...tools.map((t) => t.group)]));

export function ToolkitPage() {
  const w = useWords();
  const [route, navigate] = useSearchParams();
  const state: unknown = useLocation().state;
  // A router transition can lag behind typing. Commit both filters from
  // the same draft so choosing an operation cannot restore a cleared query.
  const [draft, edit] = useState<{ route: URLSearchParams; value: URLSearchParams }>();
  const params = draft?.route === route ? draft.value : route;
  const filterBy = (key: "q" | "operation" | "model" | "adapter" | "tool", value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    edit({ route, value: next });
    navigate(next, { state, replace: key !== "operation" });
  };
  const { phone } = useWorkspace();
  const [add, setAdd] = useState(false);
  const tab = params.get("tab") || "tools";
  const currentModel = params.get("model") || "";
  const currentAdapter = params.get("adapter") || "";
  const query = params.get("q") || "";
  const filter = query.trim().toLocaleLowerCase();
  if (tab === "try") return <Tryout />;
  return (
    <>
      <header className="lbar ht-tools">
        {!phone && <h1>{w("Toolkit")}</h1>}
        <div role="group" aria-label={w("Show")} className="sw3">
          {tabs.map(([id, title]) => (
            <button key={id} type="button" aria-pressed={tab === id} onClick={() => navigate({ tab: id }, { state })}>
              {w(title)}
            </button>
          ))}
        </div>
        <span className="gap" />
        <label className="find">
          <Search size={18} />
          <input
            type="search"
            data-testid={selectors.surface.toolkit}
            value={query}
            placeholder={w("Find")}
            aria-label={w("Find in the toolkit")}
            onChange={(e) => filterBy("q", e.target.value)}
          />
        </label>
        {phone ? (
          <IconButton label={w("Add")} onClick={() => setAdd(true)}>
            <Plus size={21} />
          </IconButton>
        ) : (
          <button className="solid" type="button" onClick={() => setAdd(true)}>
            <Plus size={18} />
            {w("Add")}
          </button>
        )}
      </header>
      <div key={tab} className="scroll ht-catalog">
        {tab === "models" ? (
          <Models
            query={filter}
            operation={params.get("operation") || ""}
            select={(op) => filterBy("operation", op)}
            modelId={currentModel}
            closeModel={() => filterBy("model", "")}
          />
        ) : tab === "learned" ? (
          <Learned query={filter} adapterId={currentAdapter} closeAdapter={() => filterBy("adapter", "")} />
        ) : tab === "mine" ? (
          <SavedTools query={filter} />
        ) : (
          <Tools query={filter} selectedId={params.get("tool")} select={(id) => filterBy("tool", id)} />
        )}
      </div>
      {add && <ImportTools close={() => setAdd(false)} styles={tab === "learned"} />}
    </>
  );
}

function Tools({
  query,
  selectedId,
  select,
}: {
  query: string;
  selectedId: string | null;
  select: (id: string) => void;
}) {
  const w = useWords();
  const models = useModels();
  const { expert } = useWorkspace();
  const selected = tools.find((tool) => tool.id === selectedId);
  const entries = tools.filter((t) =>
    [t.name, t.id, t.summary, t.line, w(t.name), w(t.line)].join(" ").toLocaleLowerCase().includes(query),
  );
  return (
    <>
      <InlineError error={models.error} retry={() => void models.refetch()} />
      {groups.map((key) => {
        const section = entries.filter((t) => t.group === key);
        if (!section.length) return null;
        return (
          <section className="ht-group" key={key}>
            <h2>
              {w(toolGroups[key] || key)}
              <small>{section.length}</small>
            </h2>
            <div className="ht-tool-grid">
              {section.map((tool) => {
                const image = tool.preview && images["../assets/toolkit/" + tool.preview + ".webp"];
                const available = models.data?.filter(
                  (m) =>
                    m.enabled && m.operations.includes(tool.runs || tool.id) && (!tool.model || m.id === tool.model),
                );
                const local = available?.filter((m) => !remote(m));
                const size = local?.length
                  ? Math.min(...local.map((m) => (m.install?.installed || managed(m) ? 0 : m.sizeMbApprox)))
                  : 0;
                return (
                  <button className="ht-tool" key={tool.id} type="button" onClick={() => select(tool.id)}>
                    <span className="ht-shot">
                      {image ? <img alt="" src={image} loading="lazy" /> : <ToolIcon icon={tool.icon} size={24} />}
                    </span>
                    <span>
                      <b>{w(tool.name)}</b>
                      <small>{expert ? tool.id : w(tool.line || tool.summary)}</small>
                      {size > 0 ? (
                        <small>
                          <Download size={13} /> <bdi dir="ltr">≈ {bytes(catalogBytes(size))}</bdi>
                        </small>
                      ) : available?.length && !local?.length ? (
                        <small>
                          <Cloud size={13} /> {w("Online")}
                        </small>
                      ) : null}
                    </span>
                  </button>
                );
              })}
            </div>
          </section>
        );
      })}
      {!entries.length && <p className="soft">{w("No tool called that.")}</p>}
      {selected && <ToolSheet key={selected.id} tool={selected} close={() => select("")} />}
    </>
  );
}

function ToolSheet({ tool, close }: { tool: Tool; close: () => void }) {
  const w = useWords();
  const { expert } = useWorkspace();
  const navigate = useGo();
  const [values, set] = useState<Record<string, unknown>>({});
  const [picker, choose] = useState(false);
  const start = (asset: string) =>
    navigate("/studio/" + encodeURIComponent(asset) + "?tool=" + encodeURIComponent(tool.id), {
      state: { settings: values },
    });
  const newPicture = tool.group === "make" && !tool.takes.some((t) => t.required && t.kind === "image");
  const video = clipTools.includes(tool);
  const card = cardTools.includes(tool);
  if (picker)
    return (
      <PhotoPicker
        title={w(tool.name)}
        choose={(ids) => {
          if (ids[0]) start(ids[0]);
        }}
        onClose={() => choose(false)}
      />
    );
  return (
    <Sheet title={w(tool.name)} onClose={close}>
      <div className="ht-tool-detail">
        <p>{w(tool.line || tool.summary)}</p>
        {expert && (
          <p className="soft">
            {tool.id} · {tool.engine}
          </p>
        )}
        {card && (
          <SettingsList
            settings={tool.settings}
            values={values}
            expert={expert}
            onChange={(key, value) => set({ ...values, [key]: value })}
          />
        )}
        {card ? (
          <button type="button" className="solid" onClick={() => (newPicture ? start("new") : choose(true))}>
            <Image size={18} />
            {w(newPicture ? "Start a new picture" : "Use it on a photo")}
          </button>
        ) : video ? (
          <Link className="line" to="/">
            {w("Open a clip in Photos")}
          </Link>
        ) : tool.where === "out" ? (
          <Link className="line" to="/">
            {w("Open a photo and choose Send out")}
          </Link>
        ) : tool.where === "read" ? (
          <Link className="line" to="/">
            {w("Find in Photos")}
          </Link>
        ) : tool.where === "helper" ? (
          <Link className="line" to="/make">
            {w("Use in Studio")}
          </Link>
        ) : (
          <p className="soft">{w("Available through the API and command line.")}</p>
        )}
        {(!card || expert) && <code className="ht-code">{tool.cli}</code>}
        {tool.engine === "ai" && (
          <Link
            className="line"
            to={
              "/toolkit?tab=models&operation=" +
              encodeURIComponent(tool.runs || tool.id) +
              (tool.model ? "&model=" + encodeURIComponent(tool.model) : "")
            }
          >
            {w("See the models")}
            <ArrowRight size={17} />
          </Link>
        )}
      </div>
    </Sheet>
  );
}

function SavedTools({ query }: { query: string }) {
  const w = useWords();
  const navigate = useGo();
  const [pick, choose] = useState<Picture>();
  const saved = useQuery({
    queryKey: ["steps", "tools"],
    queryFn: () => stepsApi.list({ kind: "tool" }),
    retry: false,
  });
  const list = saved.data?.filter((p) => p.title.toLocaleLowerCase().includes(query));
  return (
    <section className="ht-group">
      <p className="soft">
        {w("A tool you made is a few steps saved together. It asks only for the parts you want to change.")}
      </p>
      <InlineError error={saved.error} retry={() => void saved.refetch()} />
      {saved.isLoading && <p role="status">{w("Loading…")}</p>}
      {!list?.length && !!saved.data?.length && <p className="soft">{w("No tool called that.")}</p>}
      {!list?.length && !saved.isLoading && !saved.error && (
        <Link className="line" to="/">
          {w("Open a photo to make a tool")}
          <ArrowRight size={18} />
        </Link>
      )}
      <div className="ht-saved">
        {list?.map((tool) => (
          <article key={tool.id}>
            <h2>{tool.title}</h2>
            <ol>
              {tool.steps.map((step) => (
                <li key={step.id}>
                  <ToolIcon icon={toolById[step.tool]?.icon || "all"} />
                  {w(toolById[step.tool]?.name || step.tool)}
                </li>
              ))}
            </ol>
            <button type="button" className="line" onClick={() => choose(tool)}>
              {w("Use it")}
              <ArrowRight size={16} />
            </button>
          </article>
        ))}
      </div>
      {pick && (
        <PhotoPicker
          title={pick.title}
          onClose={() => choose(undefined)}
          choose={(ids) => {
            if (ids[0]) navigate("/studio/" + encodeURIComponent(ids[0]) + "?saved=" + encodeURIComponent(pick.id));
          }}
        />
      )}
    </section>
  );
}

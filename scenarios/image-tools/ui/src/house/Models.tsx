import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Columns2, Download, Pin, Trash2 } from "lucide-react";
import { IconButton, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { getEvidence } from "../api/evidence";
import { modelsClient, VerdictGrade, type Model, type HostSummary, type BackendStatus } from "../api/models";
import { toolById } from "../api/tools.generated";
import { useSettings } from "../features/settings/settingsContext";
import { StorageBar } from "./ComputerPage";
import { bytes, refreshModels, useHost, useModels, useStorage } from "./data";
import { InlineError, Switch } from "./fields";
import { useWords } from "../app/words";
import { active, useJobs } from "./jobs";

const grades = [
  "Not tried here yet",
  "Best results",
  "Works",
  "Being tested",
  "Not tried here yet",
  "Not recommended",
  "Broken",
];
const size = (model: Model) => Number(model.install?.sizeBytes || 0) || model.sizeMbApprox * 1e6;
const task = (op: string) => toolById[op]?.name || op.replace(/_/g, " ");
const remote = (model: Model) => model.backend === "openrouter";
const downloadable = (m: Model) => size(m) > 0 && !remote(m) && m.backend !== "gateway-vision";
function tooLarge(m: Model, h?: HostSummary | null) {
  const hw = m.hardware;
  if (!hw || !h) return false;
  return (
    (hw.gpuRequired && !hw.cpuCapable && (!h.hasGpu || (h.vramKnown && hw.minVramGb > h.vramTotalGb))) ||
    (h.ramGb > 0 && hw.minRamGb > h.ramGb)
  );
}

type Action = "get" | "remove" | "details";
export function Models({ query, operation, select }: {
  query: string;
  operation: string;
  select: (op: string) => void;
}) {
  const w = useWords();
  const { expert, notify } = useWorkspace();
  const [expanded, show] = useState(false);
  const [sheet, set] = useState<{ action: Action; model: Model }>();
  const models = useModels();
  const host = useHost();
  const storage = useStorage();
  const { settings, setSettings } = useSettings();
  const { jobs } = useJobs();
  const client = useQueryClient();
  const all = models.data ?? [];
  const ops = [...new Set(all.flatMap((m) => m.operations))].sort((a, b) => w(task(a)).localeCompare(w(task(b))));
  const matching = all.filter(
    (m) =>
      (!operation || m.operations.includes(operation)) &&
      [m.id, m.name, m.backend, ...m.operations, ...m.operations.map((op) => w(task(op)))]
        .join(" ")
        .toLocaleLowerCase()
        .includes(query),
  );
  const here = matching.filter((m) => m.install?.installed && downloadable(m)).sort((a, b) => size(b) - size(a));
  const worth = matching
    .filter(
      (m) =>
        !m.install?.installed &&
        m.enabled &&
        downloadable(m) &&
        !tooLarge(m, host.data) &&
        m.verdict?.grade === VerdictGrade.RECOMMENDED,
    )
    .sort((a, b) => size(a) - size(b));
  const other = matching
    .filter((m) => !here.includes(m) && !worth.includes(m))
    .sort((a, b) => (a.verdict?.grade || 8) - (b.verdict?.grade || 8));
  const groups: [string, Model[]][] = [
    ["On this computer", here],
    ["Worth getting", worth],
    ["Everything else", other],
  ];
  const refresh = () => {
    refreshModels(client);
    void client.invalidateQueries({ queryKey: ["jobs"] });
  };
  const pin = useMutation({
    mutationFn: ({ id, keep }: { id: string; keep: boolean }) => modelsClient.setModelKeep({ id, keep }),
    onSuccess: refresh,
    onError: (error) => notify(error.message),
  });
  function row(m: Model) {
    const kept = storage.data?.candidates.find((c) => c.modelId === m.id)?.protected.includes("kept_by_operator");
    const pending = jobs.some((j) => active(j) && j.operation === "model_install" && j.request?.modelId === m.id);
    const out = tooLarge(m, host.data);
    const purpose = m.operations
      .slice(0, 3)
      .map((id) => w(task(id)))
      .join(", ");
    return (
      <div className="ht-model" key={m.id}>
        <button className="ht-open" type="button" onClick={() => set({ model: m, action: "details" })}>
          <b>{m.name || m.id}</b>
          <small>
            {expert
              ? m.id + " · " + m.backend
              : purpose + (m.operations.length > 3 ? ` +${m.operations.length - 3}` : "")}
          </small>
        </button>
        <small>
          {w(!m.enabled ? "Off" : out ? "Needs more memory" : grades[m.verdict?.grade ?? 0] || "Not tried here yet")}
        </small>
        <small>
          {remote(m)
            ? w("Online")
            : m.backend === "gateway-vision"
              ? w("Managed by AI Gateway")
              : size(m) > 0
                ? bytes(size(m))
                : w("Built in")}
        </small>
        <div className="ht-actions">
          {pending ? (
            <Link className="line" to="/activity">
              {w("Getting it")}
            </Link>
          ) : here.includes(m) && storage.data?.candidates.some((c) => c.modelId === m.id) ? (
            <>
              <IconButton
                label={w(kept ? "Unpin" : "Keep") + " " + m.name}
                aria-pressed={!!kept}
                disabled={pin.isPending || !storage.data}
                onClick={() => pin.mutate({ id: m.id, keep: !kept })}
              >
                <Pin size={17} />
              </IconButton>
              <IconButton
                label={w("Remove") + " " + m.name}
                disabled={kept}
                onClick={() => set({ model: m, action: "remove" })}
              >
                <Trash2 size={17} />
              </IconButton>
            </>
          ) : (
            !out &&
            downloadable(m) &&
            m.enabled &&
            !m.install?.installed && (
              <button type="button" className="line" onClick={() => set({ model: m, action: "get" })}>
                <Download size={16} />
                {w("Get")}
              </button>
            )
          )}
        </div>
      </div>
    );
  }
  return (
    <>
      <StorageBar compact />
      <Switch
        name="Tell me when space runs short"
        value={settings.storageWarnings}
        change={(storageWarnings) => setSettings({ storageWarnings })}
        note={w("Nothing is removed until you say. Pin the models you want to keep.")}
      />
      <div className="ht-filter">
        <Link className="line" to="/toolkit?tab=try">
          <Columns2 size={17} />
          {w("Which one is better?")}
        </Link>
        <label>
          {w("Show models for")}
          <select
            className="tz-input"
            value={operation}
            onChange={(e) => select(e.target.value)}
          >
            <option value="">{w("Everything")}</option>
            {ops.map((op) => (
              <option value={op} key={op}>
                {w(task(op))}
              </option>
            ))}
          </select>
        </label>
      </div>
      <InlineError error={models.error} retry={() => void models.refetch()} />
      {models.isLoading && <p role="status">{w("Loading…")}</p>}
      {models.data && !matching.length && <p className="soft">{w("No matching models.")}</p>}
      {groups.map(([name, rows]) => {
        if (!rows.length) return null;
        return (
          <section key={name} className="ht-group">
            <h2>
              {w(name)}
              <small>{rows.length}</small>
            </h2>
            {rows === other && !expanded && !operation && !query ? (
              <button className="line" type="button" onClick={() => show(true)}>
                {w("Show them")}
              </button>
            ) : (
              rows.map(row)
            )}
          </section>
        );
      })}
      {expert && <Diagnostics query={query} />}
      {sheet && <ModelSheet {...sheet} close={() => set(undefined)} refresh={refresh} />}
    </>
  );
}

function ModelSheet({
  model: m,
  action,
  close,
  refresh,
}: {
  model: Model;
  action: Action;
  close: () => void;
  refresh: () => void;
}) {
  const w = useWords();
  const { notify, expert } = useWorkspace();
  const [op, select] = useState(m.operations[0] || "");
  const evidence = useQuery({
    queryKey: ["model-evidence", op, m.id],
    queryFn: () => getEvidence(op, m.id),
    retry: false,
    enabled: !!op && m.enabled,
  });
  const { data: host } = useHost();
  const setup = evidence.data?.setup_bytes ?? 0;
  const defaults = useQuery({
    queryKey: ["models", "defaults"],
    queryFn: () => modelsClient.listDefaults({}),
    retry: false,
  });
  const pinned = defaults.data?.defaults.some((d) => d.operation === op && d.modelId === m.id && d.source !== "seed");
  const change = useMutation({
    mutationFn: async (mode: Action | "enabled" | "default") => {
      if (mode === "remove") await modelsClient.removeModel({ id: m.id });
      if (mode === "get") {
        const install = await modelsClient.installModel({ id: m.id });
        notify(w(install.alreadyInstalled ? "Already installed" : "Download started"));
      }
      if (mode === "enabled")
        await modelsClient.setModelEnabled({ id: m.id, enabled: !m.enabled, actor: "operator", reason: "Toolkit" });
      if (mode === "default") await modelsClient.setDefaultModel({ operation: op, modelId: pinned ? "" : m.id });
    },
    onSuccess: () => {
      refresh();
      close();
    },
  });
  return (
    <Sheet title={m.name || m.id} onClose={close}>
      <div className="tz-form">
        <p>{m.operations.map((o) => w(task(o))).join(", ")}</p>
        <p className="soft">
          {[
            expert ? m.id : "",
            m.backend,
            remote(m)
              ? w("Online")
              : m.backend === "gateway-vision"
                ? w("Managed by AI Gateway")
                : size(m) > 0
                  ? bytes(size(m))
                  : w("Built in"),
            m.capabilityLabels?.license,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
        {m.hardware && (
          <p>
            {m.hardware.minVramGb > 0 ? `${m.hardware.minVramGb} GB ${w("graphics memory")}` : ""}{" "}
            {m.hardware.minRamGb > 0 ? `${m.hardware.minRamGb} GB RAM` : ""}{" "}
            {tooLarge(m, host) ? w("Needs more memory") : m.hardware.speedNote}
          </p>
        )}
        {m.verdict?.reason && <p className="soft">{m.verdict.reason}</p>}
        {m.capabilityLabels?.commercialUseNotes && <p>{m.capabilityLabels.commercialUseNotes}</p>}
        {action === "details" ? (
          <>
            <Switch
              name="Available for work"
              value={m.enabled}
              disabled={change.isPending}
              change={() => change.mutate("enabled")}
            />
            {m.operations.length > 1 && (
              <label>
                {w("For tool")}
                <select value={op} onChange={(e) => select(e.target.value)}>
                  {m.operations.map((o) => (
                    <option value={o} key={o}>
                      {w(task(o))}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <InlineError error={evidence.error || defaults.error} />
            {evidence.data && (
              <p>
                {evidence.data.reason}{" "}
                {evidence.data.estimated_seconds > 0 && `≈ ${evidence.data.estimated_seconds} s`}
              </p>
            )}
            {m.enabled && !!op && (
              <button
                className="line"
                type="button"
                disabled={!defaults.data || change.isPending}
                onClick={() => change.mutate("default")}
              >
                <Pin size={16} />
                {w(pinned ? "Choose automatically" : "Always use for this tool")}
              </button>
            )}
          </>
        ) : (
          <>
            <p>
              {w(
                action === "remove"
                  ? "Remove the downloaded model? Your photos and results stay here."
                  : "Download this model to this computer?",
              )}
            </p>
            {action === "get" && (
              <>
                {evidence.isLoading && <p role="status">{w("Checking setup size…")}</p>}
                {evidence.error && <InlineError error={evidence.error} retry={() => void evidence.refetch()} />}
                {setup > 0 && (
                  <p>
                    {w("Extra space for Python on first use")} ≈ <b>{bytes(setup)}</b>. {w("Size varies by system.")}
                  </p>
                )}
              </>
            )}
            <button
              type="button"
              className="solid"
              disabled={change.isPending || (action === "get" && !evidence.data)}
              onClick={() => change.mutate(action)}
            >
              {w(action === "remove" ? "Remove" : "Get")}
            </button>
          </>
        )}
        <InlineError error={change.error} />
      </div>
    </Sheet>
  );
}

function Diagnostics({ query }: { query: string }) {
  const w = useWords();
  const [open, toggle] = useState(false);
  const blocked = useQuery({
    queryKey: ["blocked"],
    queryFn: () => modelsClient.listBlocklist({}),
    enabled: open,
    retry: false,
  });
  const backends = useQuery({
    queryKey: ["backends"],
    queryFn: () => modelsClient.doctorBackends({}),
    enabled: open,
    retry: false,
  });
  return (
    <details className="ht-group" onToggle={(e) => toggle(e.currentTarget.open)}>
      <summary>{w("Backends and blocked models")}</summary>
      <InlineError
        error={blocked.error || backends.error}
        retry={() => {
          void blocked.refetch();
          void backends.refetch();
        }}
      />
      {backends.data?.backends
        .filter((b) => b.name.toLowerCase().includes(query))
        .map((b) => (
          <Backend key={b.name} item={b} />
        ))}
      {blocked.data?.entries
        .filter((b) => b.id.toLowerCase().includes(query))
        .map((b) => (
          <div className="ht-row" key={b.id}>
            <span>
              {b.id}
              <small>{b.reason}</small>
            </span>
          </div>
        ))}
    </details>
  );
}

function Backend({ item }: { item: BackendStatus }) {
  const w = useWords();
  const { notify } = useWorkspace();
  const [confirm, set] = useState(false);
  const setup = useMutation({
    mutationFn: () => modelsClient.ensureBackend({ tool: item.hostTool }),
    onSuccess: (r) => {
      notify(r.detail || w("Download started"));
      set(false);
    },
  });
  return (
    <div className="ht-row">
      <span>
        {item.name}
        <small>{item.detail || item.remediation}</small>
      </span>
      {item.available
        ? w("Ready")
        : item.hostTool && (
            <button type="button" className="line" onClick={() => set(true)}>
              {w("Set up")}
            </button>
          )}
      {confirm && (
        <Sheet title={item.name} onClose={() => set(false)}>
          <p>{item.provision || item.remediation}</p>
          <button className="solid" type="button" disabled={setup.isPending} onClick={() => setup.mutate()}>
            {w("Install")} {item.hostTool}
          </button>
          <InlineError error={setup.error} />
        </Sheet>
      )}
    </div>
  );
}

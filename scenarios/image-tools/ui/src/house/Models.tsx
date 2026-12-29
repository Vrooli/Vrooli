import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { ArrowLeft, Columns2, Download, HardDrive, Pin, Trash2 } from "lucide-react";
import { IconButton, Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { useWorkspace } from "../app/workspace";
import { modelsClient, VerdictGrade, type Model, type BackendStatus } from "../api/models";
import { useSettings } from "../features/settings/settingsContext";
import { StorageBar } from "./ComputerPage";
import { bytes, refreshModels, useHost, useModels, useOperation, useStorage } from "./data";
import { InlineError, Switch } from "./fields";
import { useWords } from "../app/words";
import { jobPath, jobStatus, ongoingSetup, useJobs } from "./jobs";
import {
  busy,
  kept,
  localWeights,
  managed,
  readinessLabel,
  remote,
  requirement,
  setupAction,
  size,
  studioReturn,
  taskName,
} from "./modelStatus";
import { ModelDetail } from "./ModelDetail";
import { FreeSpace } from "./ModelStorage";
import { SetupProgress } from "./Setup";

const grades = [
  "Not tried here yet",
  "Best results",
  "Works",
  "Being tested",
  "Not tried here yet",
  "Not recommended",
  "Broken",
];

export function Models({
  query,
  operation,
  select,
  modelId,
  closeModel,
}: {
  query: string;
  operation: string;
  select: (op: string) => void;
  modelId: string;
  closeModel: () => void;
}) {
  const w = useWords();
  const { expert, notify } = useWorkspace();
  const [expanded, show] = useState(false);
  const [sheet, set] = useState<{ id: string; remove?: boolean }>();
  const state: unknown = useLocation().state;
  const studio = studioReturn(state);
  // The filter can change independently of the step that opened Toolkit.
  const studioOperation = state && typeof state === "object" && "studioOperation" in state ? state.studioOperation : undefined;
  const [params, navigate] = useSearchParams();
  const cleanup = params.get("manage") === "storage";
  function manage(show: boolean) {
    const next = new URLSearchParams(params);
    if (show) next.set("manage", "storage");
    else next.delete("manage");
    navigate(next, { state, replace: true });
  }
  const models = useModels();
  const host = useHost();
  const storage = useStorage();
  const picker = useOperation(operation);
  const { settings, setSettings } = useSettings();
  const jobs = useJobs();
  const client = useQueryClient();
  const all = models.data ?? [];
  const ops = [...new Set([...all.flatMap((m) => m.operations), ...(operation ? [operation] : [])])].sort((a, b) =>
    w(taskName(a)).localeCompare(w(taskName(b))),
  );
  const candidates = new Map(picker.data?.candidates.map((c) => [c.model?.id, c]));
  const files = new Map(storage.data?.candidates.map((c) => [c.modelId, c]));
  // Only the operation picker includes proven and experimental derived techniques.
  const entries =
    operation && picker.data
      ? picker.data.candidates.flatMap((c) => (c.model ? [c.model] : []))
      : operation
        ? all.filter((m) => m.operations.includes(operation))
        : all;
  const matching = entries.filter((m) =>
    [
      m.id,
      m.name,
      m.backend,
      m.capabilityLabels?.license,
      ...m.operations,
      ...m.operations.map((op) => w(taskName(op))),
    ]
      .join(" ")
      .toLocaleLowerCase()
      .includes(query),
  );
  const amount = (m: Model) => size(m, files.get(m.id));
  const grade = (m: Model) => (candidates.get(m.id)?.verdict ?? m.verdict)?.grade ?? VerdictGrade.UNSPECIFIED;
  const offered = (m: Model) => {
    const candidate = candidates.get(m.id);
    if (candidate) return setupAction(candidate) === "get";
    return m.enabled && localWeights(m) && !m.install?.installed && !requirement(m, host.data);
  };
  const here: Model[] = [],
    worth: Model[] = [],
    other: Model[] = [];
  for (const m of matching) {
    if (m.install?.installed && localWeights(m)) here.push(m);
    else if (offered(m) && grade(m) === VerdictGrade.RECOMMENDED) worth.push(m);
    else other.push(m);
  }
  here.sort((a, b) => amount(b) - amount(a));
  worth.sort((a, b) => amount(a) - amount(b));
  other.sort((a, b) => (grade(a) || 8) - (grade(b) || 8));
  const groups: [string, Model[]][] =
    operation && picker.data
      ? [["Models", matching]]
      : [
          ["On this computer", here],
          ["Worth getting", worth],
          ["Everything else", other],
        ];
  const requested = sheet?.id || modelId;
  const selected = entries.find((m) => m.id === requested) ?? all.find((m) => m.id === requested);
  const close = () => {
    set(undefined);
    if (modelId) closeModel();
  };
  const ongoing = (id: string) => ongoingSetup(jobs.jobs, id);
  const pin = useMutation({
    mutationFn: ({ id, keep }: { id: string; keep: boolean }) => modelsClient.setModelKeep({ id, keep }),
    onSuccess: (_, { keep }) => {
      refreshModels(client);
      notify(w(keep ? "Pinned to this computer" : "Unpinned"));
    },
    onError: (error) => notify(w(explainError(error).message)),
  });
  function row(m: Model) {
    const stored = files.get(m.id);
    const pinned = kept(stored);
    const pending = ongoing(m.id);
    const candidate = candidates.get(m.id);
    const out = requirement(m, host.data);
    const purpose = m.operations
      .slice(0, 3)
      .map((id) => w(taskName(id)))
      .join(", ");
    const quality = w(grades[grade(m)] || "Not tried here yet");
    return (
      <div className="ht-model" key={m.id}>
        <button className="ht-open" type="button" onClick={() => set({ id: m.id })}>
          <b>{m.name || m.id}</b>
          <small>
            {expert
              ? m.id + " · " + m.backend
              : operation && candidate
                ? quality
                : purpose + (m.operations.length > 3 ? " +" + String(m.operations.length - 3) : "")}
          </small>
        </button>
        <small>
          {!m.enabled
            ? w("Off")
            : candidate && !remote(m)
              ? [candidate.selected ? w("Current choice") : "", w(readinessLabel(candidate))]
                  .filter(Boolean)
                  .join(" · ")
              : out
                ? w(out)
                : quality}
        </small>
        <small>
          {remote(m) ? (
            w("Online")
          ) : managed(m) ? (
            w("Managed by AI Gateway")
          ) : stored?.bytesBasis === "external_reference" || (m.custom && !amount(m)) ? (
            w("Local file")
          ) : amount(m) > 0 ? (
            <bdi dir="ltr">
              {!m.install?.installed && "≈ "}
              {bytes(amount(m))}
            </bdi>
          ) : (
            w("Built in")
          )}
        </small>
        <div className="ht-actions">
          {pending ? (
            <Link className="ht-mini" to={jobPath(pending.id)}>
              <small>{w(jobStatus(pending))}</small>
              {pending.progress > 0 && <progress aria-label={w("Setup progress")} value={pending.progress} max={100} />}
            </Link>
          ) : m.install?.installed && stored ? (
            <>
              <IconButton
                label={w(pinned ? "Unpin" : "Keep") + " " + m.name}
                aria-pressed={pinned}
                disabled={pin.isPending || !!storage.error}
                onClick={() => pin.mutate({ id: m.id, keep: !pinned })}
              >
                <Pin size={17} />
              </IconButton>
              <IconButton
                label={w("Remove") + " " + m.name}
                disabled={pinned || busy(stored) || !!storage.error || pin.isPending}
                onClick={() => set({ id: m.id, remove: true })}
              >
                <Trash2 size={17} />
              </IconButton>
            </>
          ) : (
            offered(m) && (
              <button type="button" className="line" onClick={() => set({ id: m.id })}>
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
    <div className="ht-models">
      {studio && (
        <Link className="line" to={studio} state={state}>
          <ArrowLeft size={17} />
          {w("Back to Studio")}
        </Link>
      )}
      <StorageBar compact />
      <Switch
        name="Tell me when space runs short"
        value={settings.storageWarnings}
        change={(storageWarnings) => setSettings({ storageWarnings })}
        note={w("Nothing is removed until you say. Pin the models you want to keep.")}
      />
      <div className="ht-filter">
        <label>
          {w("Show models for")}
          <select className="tz-input" value={operation} onChange={(e) => select(e.target.value)}>
            <option value="">{w("Everything")}</option>
            {ops.map((op) => (
              <option value={op} key={op}>
                {w(taskName(op))}
              </option>
            ))}
          </select>
        </label>
        <div className="ht-actions">
          {!!storage.data?.candidates.length && (
            <button type="button" className="line" onClick={() => manage(true)}>
              <HardDrive size={17} />
              {w("Free up space")}
            </button>
          )}
          <Link
            className="line"
            state={state}
            to={"/toolkit?tab=try" + (operation ? "&operation=" + encodeURIComponent(operation) : "")}
          >
            <Columns2 size={17} />
            {w("Which one is better?")}
          </Link>
        </div>
      </div>
      <InlineError error={models.error} retry={() => void models.refetch()} />
      <InlineError error={host.error} retry={() => void host.refetch()} />
      <InlineError error={jobs.error} retry={() => void jobs.refetch()} />
      <InlineError error={picker.error} retry={() => void picker.refetch()} />
      {(models.isLoading || picker.isLoading) && (
        <p role="status">{w(picker.isLoading ? "Checking models…" : "Loading…")}</p>
      )}
      {models.data && !requested && !matching.length && !picker.isLoading && (
        <p className="soft">{w("No matching models.")}</p>
      )}
      {groups.map(([name, rows]) =>
        !rows.length ? null : (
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
        ),
      )}
      {expert && <Diagnostics query={query} />}
      {requested && !selected && models.data && !picker.isLoading && (
        <Sheet title={w("No matching models.")} onClose={close}>
          <p>{requested}</p>
        </Sheet>
      )}
      {selected && !cleanup && (
        <ModelDetail
          key={selected.id}
          model={selected}
          operation={operation}
          remove={sheet?.remove}
          close={close}
          freeSpace={() => manage(true)}
          currentJob={ongoing(selected.id)?.id}
          studio={studioOperation === operation ? studio : undefined}
        />
      )}
      {cleanup && storage.data && <FreeSpace models={all} storage={storage.data} close={() => manage(false)} />}
    </div>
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
      {backends.isFetching && <p role="status">{w("Checking models…")}</p>}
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
  const [job, submitted] = useState("");
  const client = useQueryClient();
  const setup = useMutation({
    mutationFn: () => modelsClient.ensureBackend({ tool: item.hostTool }),
    onSuccess: (r) => {
      if (r.jobId) {
        submitted(r.jobId);
        void client.invalidateQueries({ queryKey: ["jobs"] });
      } else if (!r.manual) {
        notify(r.detail || w("Already installed"));
        refreshModels(client);
        set(false);
      }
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
          {job ? (
            <SetupProgress id={job} onRetry={() => submitted("")} />
          ) : (
            <div className="ht-preparation">
              <p>{setup.data?.detail || item.provision || item.remediation}</p>
              {!setup.data?.manual && (
                <button className="solid" type="button" disabled={setup.isPending} onClick={() => setup.mutate()}>
                  {w(setup.isPending ? "Working…" : "Install")} {item.hostTool}
                </button>
              )}
              <InlineError error={setup.error} />
            </div>
          )}
        </Sheet>
      )}
    </div>
  );
}

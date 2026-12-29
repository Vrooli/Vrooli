import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { CheckCircle2, Cpu, Download, Pin, RefreshCw, Trash2 } from "lucide-react";
import { Sheet } from "../app/controls";
import { useGo } from "../app/navigation";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";
import { getEvidence } from "../api/evidence";
import { modelsClient, type Model } from "../api/models";
import { toolById } from "../api/tools.generated";
import { cardTools, wordTool } from "../studio/model";
import { PhotoPicker } from "../studio/PhotoPicker";
import { bytes, refreshModels, useHost, useOperation, useStorage } from "./data";
import { InlineError, Switch } from "./fields";
import { LastUse } from "./ModelStorage";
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
  taskName,
} from "./modelStatus";
import { SetupProgress, SetupReceipt } from "./Setup";

type Change = "get" | "prepare" | "remove" | "enabled" | "default" | "reset";
interface DetailProps {
  model: Model;
  operation: string;
  close: () => void;
  currentJob?: string;
  onStudioStart?: (jobId: string) => void;
  studio?: string;
  remove?: boolean;
  freeSpace: () => void;
}

export function ModelDetail({ model: m, operation, close, currentJob, onStudioStart, studio, remove, freeSpace }: DetailProps) {
  const w = useWords();
  const { notify, expert } = useWorkspace();
  const client = useQueryClient();
  const state: unknown = useLocation().state;
  const [op, choose] = useState(operation || m.operations[0] || "");
  const [confirm, set] = useState<"remove" | "verify" | undefined>(remove ? "remove" : undefined);
  const [started, track] = useState(currentJob || "");
  const id = m.id;
  // A catalog title often repeats the tool name in parentheses. Keep the
  // full title in Details and preserve custom names exactly as entered.
  const title = !m.custom && !expert ? m.name.replace(/\s+\([^()]+\)$/, "") : m.name;
  const jobId = started || currentJob;
  const storage = useStorage();
  const stored = storage.data?.candidates.find((c) => c.modelId === id);
  const removing = confirm === "remove";
  const checking = confirm === "verify";
  const picker = useOperation(op, !removing && !remote(m));
  const host = useHost();
  const candidate = picker.data?.candidates.find((item) => item.model?.id === id);
  const verdict = candidate?.verdict || m.verdicts.find((item) => item.operation === op) || m.verdict;
  const machine = picker.data?.host ?? host.data;
  const fit = candidate?.fit;
  const needs =
    !candidate || candidate.readyState === "insufficient" || candidate.readyState === "unsupported"
      ? requirement(m, machine)
      : "";
  const approved = !picker.error && !!candidate && candidate.readyState === "ready" && m.enabled && !remote(m);
  const action = checking && approved ? "prepare" : candidate && setupAction(candidate);
  const defaults = useQuery({
    queryKey: ["models", "defaults"],
    enabled: !onStudioStart,
    queryFn: () => modelsClient.listDefaults({}),
    retry: false,
  });
  const fixed = defaults.data?.defaults.filter((d) => d.source !== "seed" && d.modelId === id) ?? [];
  const pinned = fixed.some((d) => d.operation === op);
  const evidenceKey = ["model-evidence", op, id];
  const change = useMutation({
    onMutate: async (mode: Change) => {
      // An availability change can invalidate an in-flight explicit preview.
      if (mode === "enabled" || mode === "reset") await client.cancelQueries({ queryKey: evidenceKey });
    },
    mutationFn: async (mode: Change) => {
      if (mode === "get") {
        const installed = await modelsClient.installModel({ id });
        if (!installed.alreadyInstalled && !installed.jobId)
          throw new Error("Check Activity before starting the same work again.");
        return installed.jobId;
      }
      if (mode === "prepare") {
        // Never send an empty list. It requests the complete catalog.
        const prepared = await modelsClient.provisionModels({ modelIds: [id] });
        if (!prepared.jobId) throw new Error("Check Activity before starting the same work again.");
        return prepared.jobId;
      }
      if (mode === "remove") await modelsClient.removeModel({ id });
      if (mode === "enabled")
        await modelsClient.setModelEnabled({ id, enabled: !m.enabled, actor: "operator", reason: "Toolkit" });
      if (mode === "reset") await modelsClient.clearModelOverride({ id });
      if (mode === "default") await modelsClient.setDefaultModel({ operation: op, modelId: pinned ? "" : id });
      return "";
    },
    onSuccess: (job, mode) => {
      if (job) {
        set(undefined);
        if (onStudioStart) onStudioStart(job);
        else track(job);
        void client.invalidateQueries({ queryKey: ["jobs"] });
        return;
      }
      refreshModels(client);
      if (mode === "get") notify(w("Already installed"));
      if (mode === "remove") notify(w("Downloads removed"));
      if (mode === "default") notify(w(pinned ? "Choosing automatically" : "Default changed"));
      close();
    },
    onError: () => {
      void client.invalidateQueries({ queryKey: ["jobs"] });
      if (removing) void storage.refetch();
    },
  });

  const evidence = useQuery({
    queryKey: evidenceKey,
    queryFn: async ({ signal }) => {
      const quote = await getEvidence(op, id, signal);
      if (quote.model_id !== id) throw new Error("Refresh to read the latest information from this computer.");
      return quote;
    },
    staleTime: 15_000,
    retry: false,
    enabled: !!op && !jobId && !change.isPending && !change.isSuccess && !removing && (!!action || approved),
  });
  const options = [...new Set([op, ...m.operations])];
  const backend = candidate?.backend;
  const manual =
    candidate?.readyState === "needs_backend_manual" ||
    candidate?.readyState === "manual_install" ||
    (!m.install?.installed && evidence.data?.manual_install);
  const blocked = !m.enabled || busy(stored) || !!picker.error || !!evidence.error || manual;
  const checkingFit = picker.isLoading || evidence.isLoading;
  const committing = !!action && !manual && !jobId && !removing;
  const canRemove = !!stored && !storage.error && !busy(stored) && !kept(stored);
  const location = remote(m) ? (
    w("Online")
  ) : managed(m) ? (
    w("Managed by AI Gateway")
  ) : !localWeights(m) ? (
    w("Built in")
  ) : stored?.bytesBasis === "external_reference" ? (
    w("Local file")
  ) : size(m, stored) > 0 ? (
    <bdi dir="ltr">{bytes(size(m, stored))}</bdi>
  ) : (
    w("Size unknown")
  );
  const status = remote(m)
    ? w("Choose a local model.")
    : !m.enabled
      ? w("Off")
      : candidate
        ? w(readinessLabel(candidate))
        : w(needs || (picker.error || picker.data ? "Readiness unknown" : "Checking models…"));
  const license = m.capabilityLabels?.license;
  const showLicense = license && !license.startsWith("n/a");
  const relevant = op === operation && studio ? studio : undefined;
  const note = evidence.data;
  const wait = note?.estimated_seconds || 0;
  const paused = change.isPending || !!jobId;
  function reset() {
    track("");
    set(undefined);
    change.reset();
  }
  return (
    <Sheet title={title || id} onClose={close}>
      <div className="ht-preparation">
        {jobId ? (
          <SetupProgress key={jobId} id={jobId} onRetry={reset} />
        ) : removing ? (
          <>
            <p>
              {w(
                stored?.bytesBasis === "external_reference"
                  ? "Unlink this file? The original stays where it is."
                  : "Remove the downloaded model? Your photos and results stay here.",
              )}
            </p>
            <div className="ht-stat">
              <span>{w("On this computer")}</span>
              <b>{location}</b>
            </div>
            {stored && (
              <small className="soft">
                <LastUse row={stored} />
              </small>
            )}
            {fixed.length > 0 && (
              <p>
                {w("Still the default for")} {fixed.map((d) => w(taskName(d.operation))).join(", ")}
              </p>
            )}
            {!canRemove && (
              <p role="status">
                {w(kept(stored) ? "Unpin this model before removing it." : "This model is in use or unavailable.")}
              </p>
            )}
            <InlineError error={storage.error} retry={() => void storage.refetch()} />
            <div className="ht-actions">
              <button type="button" className="line" onClick={close}>
                {w("Cancel")}
              </button>
              <button
                type="button"
                disabled={!canRemove || paused}
                className="solid"
                onClick={() => change.mutate("remove")}
              >
                <Trash2 size={16} />
                {w(paused ? "Removing…" : "Remove")}
              </button>
            </div>
          </>
        ) : (
          <>
            {!onStudioStart && options.length > 1 ? (
              <label className="tz-form">
                {w("For tool")}
                <select
                  value={op}
                  disabled={paused}
                  onChange={(e) => {
                    reset();
                    choose(e.target.value);
                  }}
                >
                  {options.map((name) => (
                    <option value={name} key={name}>
                      {w(taskName(name))}
                    </option>
                  ))}
                </select>
              </label>
            ) : (
              <p>{w(taskName(op))}</p>
            )}
            <div className="ht-readiness" role="status">
              {approved ? <CheckCircle2 size={19} /> : <Cpu size={19} />}
              <span>
                {status}
                {m.enabled && fit?.runnable && !remote(m) && !managed(m) && (
                  <> · {w(fit.gpuViable ? "Fits this graphics card" : "Runs on the CPU")}</>
                )}
              </span>
            </div>
            {picker.isLoading && !needs && <p className="soft">{w("Checking software and hardware…")}</p>}
            <InlineError error={picker.error} retry={() => void picker.refetch()} />
            {picker.data && !candidate && <p>{w("This model does not support the selected tool.")}</p>}
            {candidate?.caveat && <p>{candidate.caveat}</p>}
            {manual && (
              <p>
                {backend?.hostTool ? <b>{backend.hostTool} · </b> : null}
                {w("This model needs manual setup before it can run.")}
              </p>
            )}
            {candidate?.readyState === "commercial_rights_review_required" && (
              <Link to="/rules" className="line">
                {w("Rules")}
              </Link>
            )}
            {approved && !checking && (
              <>
                {note && (note.picks > 0 || candidate.selected || wait > 0) && (
                  <p className="soft">
                    {note.picks > 0 ? (
                      <>
                        {w("Your picks")} ·{" "}
                        <bdi dir="ltr">
                          {note.wins} / {note.picks}
                        </bdi>
                      </>
                    ) : candidate.selected ? (
                      w("Current choice")
                    ) : (
                      ""
                    )}
                    {wait > 0 && (
                      <>
                        {" "}
                        <bdi dir="ltr">
                          ≈ {wait > 90 ? Math.ceil(wait / 60) : wait} {w(wait > 90 ? "min" : "s")}
                        </bdi>
                      </>
                    )}
                  </p>
                )}
                {onStudioStart ? <button type="button" className="solid" onClick={close}>{w("Continue")}</button> : <UseModel operation={op} id={id} studio={relevant} />}
              </>
            )}
            {checking && <p>{w("Check the files and try loading this model. Setup can download missing files.")}</p>}
            {candidate?.readyState === "artifact_pin_changed" && action === "get" && (
              <p>{w("Download this model to this computer?")}</p>
            )}
            {(action || checkingFit) && !approved && !needs && !remote(m) && !managed(m) && m.enabled && !manual && (
              <SetupReceipt
                freeSpace={freeSpace}
                download={size(m, stored)}
                evidence={note}
                storage={storage.data}
                check={!!m.install?.installed && action !== "get"}
              />
            )}
            {checking && (
              <SetupReceipt
                freeSpace={freeSpace}
                download={size(m, stored)}
                evidence={note}
                storage={storage.data}
                check
              />
            )}
            {(action || approved || !candidate) && (
              <InlineError error={evidence.error} retry={() => void evidence.refetch()} />
            )}
            {evidence.isLoading && !approved && <p role="status">{w("Checking setup size…")}</p>}
            {needs === "Needs more memory" && <p>{w("Choose a smaller model or check this computer’s memory.")}</p>}
            {!managed(m) && (remote(m) || needs || manual || (candidate && !action && !approved)) && (
              <Link
                className="line"
                state={state}
                to={"/toolkit?tab=models&operation=" + encodeURIComponent(op)}
                onClick={close}
              >
                {w("See the models")}
              </Link>
            )}
            {busy(stored) && <p>{w("This model is in use or unavailable.")}</p>}
            {stored && (
              <small className="soft">
                <LastUse row={stored} />
              </small>
            )}
            {(!action || showLicense) && (
              <p className="ht-state">
                {!action && location}
                {showLicense && (
                  <>
                    {!action && " · "}
                    <bdi>{license}</bdi>
                  </>
                )}
              </p>
            )}
            {m.capabilityLabels?.commercialUseNotes && (
              <details>
                <summary>{w("Terms of use")}</summary>
                <p dir="auto">{m.capabilityLabels.commercialUseNotes}</p>
              </details>
            )}
            <details open={!!needs || expert}>
              <summary>{w("Details")}</summary>
              {title !== m.name && (
                <p>
                  <bdi>{m.name}</bdi>
                </p>
              )}
              <p className="soft">
                <bdi>{id}</bdi> · <bdi>{m.backend}</bdi>
              </p>
              {!!m.geometry?.nativeWidth && (
                <p>
                  {w("Native size")} ·{" "}
                  <bdi dir="ltr">
                    {m.geometry.nativeWidth} × {m.geometry.nativeHeight}
                  </bdi>
                </p>
              )}
              {m.hardware && (
                <p>
                  {m.hardware.minVramGb > 0 && (
                    <>
                      <bdi dir="ltr">
                        {m.hardware.minVramGb} {w("GB")} {w("graphics memory")}
                      </bdi>{" "}
                    </>
                  )}
                  {m.hardware.minRamGb > 0 && (
                    <>
                      <bdi dir="ltr">
                        {m.hardware.minRamGb} {w("GB")} {w("RAM")}
                      </bdi>{" "}
                    </>
                  )}
                  {m.hardware.speedNote && <bdi>{m.hardware.speedNote}</bdi>}
                </p>
              )}
              {machine && (
                <p className="soft">
                  {machine.gpuName && <bdi>{machine.gpuName}</bdi>}
                  {machine.vramKnown && machine.vramTotalGb > 0 && (
                    <>
                      {" "}
                      <bdi dir="ltr">
                        {machine.vramTotalGb} {w("GB")} {w("graphics memory")}
                      </bdi>
                    </>
                  )}
                  {machine.ramGb > 0 && (
                    <>
                      {" "}
                      <bdi dir="ltr">
                        {machine.ramGb} {w("GB")} {w("RAM")}
                      </bdi>
                    </>
                  )}
                </p>
              )}
              {verdict?.reason && <p dir="auto">{verdict.reason}</p>}
              {note?.reason && (
                <p dir="auto">
                  {note.reason}
                  {wait > 0 && (
                    <>
                      {" "}
                      <bdi dir="ltr">
                        ≈ {wait} {w("s")}
                      </bdi>
                    </>
                  )}
                </p>
              )}
              {manual && (backend?.manualHint || backend?.remediation) && (
                <p dir="auto">{backend.manualHint || backend.remediation}</p>
              )}
              {expert && backend?.detail && !backend.ready && <p dir="auto">{backend.detail}</p>}
              {!!m.install?.checksum && (
                <p>
                  <code dir="ltr" className="ht-code">
                    {m.install.checksum}
                  </code>
                </p>
              )}
              {expert &&
                verdict?.evidence.map((e, i) => (
                  <p dir="auto" key={i}>
                    {e.summary} {e.date}
                  </p>
                ))}
            </details>
            {!checking && !onStudioStart && (
              <>
                <Switch
                  name="Available for work"
                  value={m.enabled}
                  disabled={paused}
                  change={() => change.mutate("enabled")}
                  note={pinned ? w("This model is the default for this tool.") : undefined}
                />
                {m.override && m.override.relation !== "superseded" && (
                  <button type="button" className="line" disabled={paused} onClick={() => change.mutate("reset")}>
                    {w("Follow catalog settings")}
                  </button>
                )}
                <InlineError error={defaults.error} retry={() => void defaults.refetch()} />
                {(pinned || approved) && (
                  <button
                    type="button"
                    className="line"
                    disabled={!defaults.data || !!defaults.error || paused}
                    onClick={() => change.mutate("default")}
                  >
                    <Pin size={16} />
                    {w(pinned ? "Choose automatically" : "Always use for this tool")}
                  </button>
                )}
                {approved && localWeights(m) && !busy(stored) && (
                  <button type="button" className="line" disabled={paused} onClick={() => set("verify")}>
                    <RefreshCw size={16} />
                    {w("Check installation")}
                  </button>
                )}
              </>
            )}
            {committing && (
              <div className="ht-commit">
                <InlineError error={change.error} />
                {checking && (
                  <button type="button" className="line" disabled={paused} onClick={reset}>
                    {w("Back")}
                  </button>
                )}
                <button
                  type="button"
                  className="solid"
                  disabled={paused || blocked || checkingFit || note?.model_id !== id}
                  onClick={() => change.mutate(action)}
                >
                  {action === "get" ? <Download size={18} /> : <RefreshCw size={18} />}
                  {w(
                    paused
                      ? "Working…"
                      : checking
                        ? "Run check"
                        : action === "get" && !note?.local_file
                          ? onStudioStart ? "Download" : "Get"
                          : "Set up",
                  )}
                </button>
              </div>
            )}
          </>
        )}
        {!committing && <InlineError error={change.error} />}
      </div>
    </Sheet>
  );
}

function UseModel({ operation, id, studio }: { operation: string; id: string; studio?: string }) {
  const w = useWords();
  const navigate = useGo();
  const [choose, select] = useState(false);
  const tool = toolById[operation];
  const query = new URLSearchParams({ tool: operation, model: id });
  const state: unknown = useLocation().state;
  const location = (asset: string) => "/studio/" + encodeURIComponent(asset) + "?" + query.toString();
  if (studio) {
    const [path = "", search] = studio.split("?");
    const next = new URLSearchParams(search);
    next.set("model", id);
    return (
      <Link to={path + "?" + next.toString()} state={state} className="solid">
        {w("Use in Studio")}
      </Link>
    );
  }
  if (!tool || !cardTools.includes(tool) || tool.engine !== "ai") return null;
  if (tool === wordTool)
    return (
      <Link className="solid" to={location("new")}>
        {w("Start a new picture")}
      </Link>
    );
  return (
    <>
      <button className="solid" type="button" onClick={() => select(true)}>
        {w("Use it on a photo")}
      </button>
      {choose && (
        <PhotoPicker
          title={w(tool.name)}
          onClose={() => select(false)}
          choose={(ids) => {
            if (ids[0]) navigate(location(ids[0]));
          }}
        />
      )}
    </>
  );
}

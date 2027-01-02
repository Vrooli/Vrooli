import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { Header } from "../app/controls";
import { type CandidateModel, type Model } from "../api/models";
import { followJob, JobState } from "../api/jobs";
import { pick } from "../api/evidence";
import { submitAI } from "../api/ai";
import { blobUrl } from "../api/client";
import { stepsApi } from "../api/steps";
import { toolById, type Tool } from "../api/tools.generated";
import { TrialArea } from "./TrialArea";
import { wordTool } from "../studio/model";
import { refreshModels, useModels, useOperation } from "./data";
import { InlineError } from "./fields";
import { jobPath } from "./jobs";
import { useWords } from "../app/words";

interface Entry {
  job: string;
  ref: string;
  model: string;
}
const rounds = 3;

function ready(c: CandidateModel): c is CandidateModel & { model: Model } {
  return (
    c.readyState === "ready" && !!c.model?.enabled && c.model.backend !== "openrouter" && !!c.model.install?.installed
  );
}

const cutout = toolById.background_removal;
const repair = toolById.object_removal;
const trialTools = [wordTool, cutout, repair].filter((t): t is Tool => !!t);
type Trial = { tool: Tool; words: string; inputRef?: string; maskRef?: string; seed: bigint };
async function picture(
  model: Model,
  trial: Trial,
  signal: AbortSignal,
  progress: (value: number) => void,
  track: (id: string) => void,
): Promise<Entry> {
  signal.throwIfAborted();
  const started = await submitAI(
    trial.tool.id,
    {
      prompt: trial.words,
      seed: trial.seed,
      forceCpu: trial.tool !== wordTool && !!model.hardware?.cpuCapable,
      modelOverride: model.id,
      allowByok: false,
      autoAcquire: false,
      fallbackPolicy: "local_only",
    },
    { signal, operationId: crypto.randomUUID(), inputRef: trial.inputRef, maskRef: trial.maskRef },
  );
  // A render can outlive a unary proxy timeout. Watch the durable job
  // until its stream closes, then read the released result exactly once.
  track(started.jobId);
  const job = await followJob(started.jobId, signal, (event) => progress(event.progress));
  if (job.state !== JobState.SUCCEEDED || !job.resultRef)
    throw new Error(job.error || "The picture did not finish. See Activity for details.");
  if (job.resultMeta.cover === "true" || job.resultMeta.private === "true")
    throw new Error("A result needs review. Look in Activity before trying again.");
  return { job: job.id, ref: job.resultRef, model: model.id };
}

export function Tryout() {
  const w = useWords();
  const client = useQueryClient();
  const [params] = useSearchParams();
  const state: unknown = useLocation().state;
  const initial = params.get("operation");
  const [selected, selectTool] = useState<Tool | undefined>(() => trialTools.find((t) => t.id === initial));
  const [jobId, track] = useState("");
  const [loadAttempt, retry] = useState(0);
  const [files, attach] = useState<File[]>([]);
  const [marking, mark] = useState(false);
  const [words, write] = useState("");
  const [first, a] = useState("");
  const [second, b] = useState("");
  const [pair, show] = useState<Entry[]>([]);
  const [entrants, lock] = useState<[Model, Model]>();
  const [picks, vote] = useState<string[]>([]);
  const [seen, loaded] = useState<string[]>([]);
  const [progress, measure] = useState(0);
  const [broken, unavailable] = useState(false);
  const controller = useRef<AbortController>();
  useEffect(() => () => controller.current?.abort(), []);
  const modelsQuery = useModels();
  // Probing execution backends can take several seconds. First rule out
  // unavailable comparisons from the same installation list as Toolkit.
  const options = trialTools.filter(
    (tool) =>
      (modelsQuery.data?.filter(
        (m) => m.install?.installed && m.enabled && m.backend !== "openrouter" && m.operations.includes(tool.id),
      ).length ?? 0) >= 2,
  );
  const tool = selected ?? options[0] ?? wordTool;
  const enough = !!tool && options.includes(tool);
  const isRepair = tool === repair;
  const usesFiles = tool !== wordTool;
  const catalog = useOperation(tool?.id ?? "", enough);
  const candidates = enough ? (catalog.data?.candidates.filter(ready).map((item) => item.model) ?? []) : [];
  const left = entrants?.[0] ?? candidates.find((m) => m.id === first) ?? candidates[0];
  const right = entrants?.[1] ?? candidates.find((m) => m.id === second) ?? candidates.find((m) => m.id !== left?.id);
  const canStart = !!(left && right && left.id !== right.id && (usesFiles ? files.length === rounds : words.trim()));
  const make = useMutation({
    mutationFn: async ({ round, maskRef }: { round: number; maskRef?: string }) => {
      if (!tool || !left || !right || !canStart) throw new Error("The comparison is not ready.");
      lock([left, right]);
      selectTool(tool);
      measure(0);
      track("");
      const abort = new AbortController();
      controller.current = abort;
      const number = crypto.getRandomValues(new Uint32Array(1))[0] ?? 0;
      const file = usesFiles ? files[round] : undefined;
      const trial: Trial = {
        tool,
        seed: BigInt(number),
        maskRef,
        words: usesFiles ? "" : words.trim(),
        inputRef: file ? (await stepsApi.upload(file, abort.signal)).ref : undefined,
      };
      const one = await picture(left, trial, abort.signal, measure, track);
      measure(100);
      const two = await picture(right, trial, abort.signal, (value) => measure(100 + value), track);
      return number % 2 ? [one, two] : [two, one];
    },
    onError: () => {
      if (!picks.length) lock(undefined);
    },
    onSuccess: (data) => {
      loaded([]);
      unavailable(false);
      show(data);
    },
  });
  function begin(round: number) {
    if (isRepair && left && right) {
      lock([left, right]);
      selectTool(tool);
      mark(true);
    } else make.mutate({ round });
  }
  const choose = useMutation({
    mutationFn: async (entry?: Entry) => {
      const [one, two] = pair;
      if (!one || !two) throw new Error("The comparison is not ready.");
      await pick(one.job, two.job, entry?.job ?? "");
      return entry?.model ?? "";
    },
    onSuccess: (id) => {
      const next = [...picks, id];
      vote(next);
      show([]);
      void client.invalidateQueries({ queryKey: ["model-evidence"] });
      if (controller.current?.signal.aborted) return;
      if (next.length < rounds) begin(next.length);
      else refreshModels(client);
    },
  });
  const currentFile = marking ? files[picks.length] : undefined;
  const setup = !marking && !pair.length && !make.isPending && !picks.length;
  const done = picks.length === rounds;
  const models = [left, right].filter((m): m is Model => !!m);
  const score = (id: string) => picks.filter((choice) => choice === id).length;
  const title = w("Which is better?") + (setup || done ? "" : `  ${picks.length + 1} ${w("of")} ${rounds}`);
  const select = (label: string, value: string, set: (v: string) => void) => (
    <label>
      {w(label)}
      <select value={value} onChange={(e) => set(e.target.value)}>
        {candidates.map((m) => (
          <option key={m.id} value={m.id}>
            {m.name}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <>
      <Header
        title={title}
        back={"/toolkit?tab=models" + (initial ? "&operation=" + encodeURIComponent(initial) : "")}
      />
      {currentFile ? (
        <TrialArea
          file={currentFile}
          done={(maskRef) => {
            mark(false);
            make.mutate({ round: picks.length, maskRef });
          }}
        />
      ) : pair.length > 0 ? (
        <div className="ht-try">
          <div>
            {pair.map((entry, i) => (
              <button
                key={entry.job}
                type="button"
                disabled={seen.length !== 2 || broken || choose.isPending}
                aria-label={w(i ? "The second is better" : "The first is better")}
                onClick={() => choose.mutate(entry)}
              >
                <img
                  key={loadAttempt}
                  alt={`${w("Picture")} ${i + 1}`}
                  src={blobUrl(entry.ref)}
                  onLoad={() => loaded((ids) => (ids.includes(entry.job) ? ids : [...ids, entry.job]))}
                  onError={() => unavailable(true)}
                />
              </button>
            ))}
          </div>
          <InlineError error={choose.error} />
          {broken ? (
            <p role="alert">
              {w("A picture could not be loaded.")}{" "}
              <button
                type="button"
                className="line"
                onClick={() => {
                  loaded([]);
                  unavailable(false);
                  retry((n) => n + 1);
                }}
              >
                {w("Try again")}
              </button>
            </p>
          ) : (
            <button
              type="button"
              className="line"
              disabled={seen.length !== 2 || choose.isPending}
              onClick={() => choose.mutate(undefined)}
            >
              {w("No difference")}
            </button>
          )}
        </div>
      ) : (
        <div className="scroll">
          <section className="ht-group ht-try-start tz-form">
            {setup && trialTools.length > 1 && (
              <label>
                {w("What to compare")}
                <select
                  value={tool?.id}
                  onChange={(e) => {
                    selectTool(trialTools.find((item) => item.id === e.currentTarget.value));
                    a("");
                    b("");
                    attach([]);
                    make.reset();
                    track("");
                  }}
                >
                  {trialTools.map((item) => (
                    <option key={item.id} value={item.id}>
                      {w(item.name)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <InlineError error={modelsQuery.error} retry={() => void modelsQuery.refetch()} />
            <InlineError error={catalog.error} retry={() => void catalog.refetch()} />
            {(catalog.isLoading || modelsQuery.isLoading) && <p>{w("Loading…")}</p>}
            {setup &&
              modelsQuery.data &&
              (!enough || catalog.data) &&
              (!left || !right ? (
                <>
                  <h2>{w("Two local models are needed")}</h2>
                  <p>{w("Choose two models for the same tool. Both must be ready on this computer.")}</p>
                  <Link className="line" state={state} to={"/toolkit?tab=models&operation=" + (tool?.id ?? "")}>
                    {w("See the models")}
                  </Link>
                </>
              ) : (
                <>
                  <h2>{w(usesFiles ? "Two models, the same photo" : "Two models, the same words")}</h2>
                  <p className="soft">
                    {w(
                      isRepair
                        ? "Choose three photos. Paint the area to remove on each one. Both models repair the same area here."
                        : usesFiles
                          ? "Choose three photos. Each model cuts out the subject of each photo here. The names stay hidden while you choose."
                          : "Make three pairs here, six pictures in all. The names stay hidden while you choose. Your picks help select the next model.",
                    )}
                  </p>
                  {select("First model", left.id, a)}
                  {select("Second model", right.id, b)}
                  <label>
                    {usesFiles ? (
                      <>
                        {w("Choose three photos")}
                        <input
                          type="file"
                          required
                          multiple
                          accept="image/png,image/jpeg,image/webp"
                          onChange={(e) => attach(Array.from(e.target.files ?? []))}
                        />
                        {files.length > 0 && (
                          <small role="status">
                            <bdi dir="ltr">
                              {files.length} / {rounds}
                            </bdi>
                          </small>
                        )}
                      </>
                    ) : (
                      <>
                        {w("Describe your picture")}
                        <textarea required rows={3} value={words} onChange={(e) => write(e.target.value)} />
                      </>
                    )}
                  </label>
                  {left.id === right.id && <p role="status">{w("Choose two different models.")}</p>}
                  <button type="button" className="solid" disabled={!canStart} onClick={() => begin(picks.length)}>
                    {w("Start try-out")}
                  </button>
                </>
              ))}
            {make.isPending && (
              <>
                <p role="status">
                  {w("Making two pictures here…")} <bdi dir="ltr">{progress < 100 ? "1" : "2"} / 2</bdi>
                </p>
                <progress aria-label={w("Making two pictures here…")} max={200} value={progress || undefined} />
              </>
            )}
            {(make.isPending || make.isError) && jobId && (
              <Link className="line" to={jobPath(jobId)}>
                {w("Open in Activity")}
              </Link>
            )}
            <InlineError error={make.error} retry={!setup ? () => begin(picks.length) : undefined} />
            {done && (
              <>
                <h2>{w("Your picks")}</h2>
                {models.map((m) => (
                  <div key={m.id} className="ht-score">
                    <Link
                      className="line"
                      state={state}
                      to={
                        "/toolkit?tab=models&operation=" +
                        encodeURIComponent(tool?.id ?? "") +
                        "&model=" +
                        encodeURIComponent(m.id)
                      }
                    >
                      <b>{m.name}</b>
                    </Link>
                    <span>
                      <bdi dir="ltr">
                        {score(m.id)} / {rounds}
                      </bdi>
                    </span>
                    <progress max={rounds} value={score(m.id)} />
                  </div>
                ))}
                <div className="ht-actions">
                  <Link
                    to={usesFiles ? "/toolkit?tab=models&operation=" + (tool?.id ?? "") : "/studio/new"}
                    className="solid"
                  >
                    {w(usesFiles ? "See the models" : "Start a new picture")}
                  </Link>
                  <button
                    type="button"
                    className="line"
                    onClick={() => {
                      lock(undefined);
                      vote([]);
                      attach([]);
                    }}
                  >
                    {w("Try three more")}
                  </button>
                </div>
              </>
            )}
          </section>
        </div>
      )}
    </>
  );
}

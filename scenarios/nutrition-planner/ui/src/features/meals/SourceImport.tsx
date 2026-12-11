import { useEffect, useRef, useState } from "react";
import type { MealImport } from "@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { cancelMealImport, getMealImport, runMealImport, stageMealImport, type MealImportSource } from "../../api/capture";
import { lastImport, rememberImport } from "./sourceImportState";

const text = strings.capture.sourceImport;
const errors: Partial<Record<string, typeof text[keyof typeof text]>> = {
  blocked_url: text.blockedUrl,
  source_too_large: text.oversizeSource,
  fetch_failed: text.fetchFailed,
  unsupported_source: text.unsupportedSource,
  no_recipe_data: text.noRecipeData,
  multiple_recipes: text.multipleRecipes,
  interrupted: text.interrupted,
  ocr_unavailable: text.ocrUnavailable,
  ocr_no_text: text.ocrNoText,
};

export type SelectedImport = { source: MealImport; title: string; ingredients: string[]; instructions: string[] };

export function SourceImport({ workspaceId, title, notes, url, disabled, onApply }: {
  workspaceId: string;
  title: string;
  notes: string;
  url: string;
  disabled: boolean;
  onApply: (selection: SelectedImport) => void;
}) {
  const { t } = useTranslation();
  const [job, setJob] = useState<MealImport>();
  const [busy, setBusy] = useState<"staging" | "reading" | "canceling">();
  const [error, setError] = useState("");
  const [photo, setPhoto] = useState<{ id: string; file: File }>();
  const [photoPreview, setPhotoPreview] = useState("");
  const action = useRef<AbortController>();

  useEffect(() => {
    if (!photo) return;
    const preview = URL.createObjectURL(photo.file);
    setPhotoPreview(preview);
    return () => URL.revokeObjectURL(preview);
  }, [photo]);

  useEffect(() => {
    const id = lastImport(workspaceId);
    if (id) {
      const request = new AbortController();
      action.current = request;
      void getMealImport(workspaceId, id, request.signal).then((result) => {
        if (!request.signal.aborted) setJob(result);
      }).catch(() => {});
    }
    return () => action.current?.abort();
  }, [workspaceId]);

  useEffect(() => {
    if (job?.state !== "running" || busy) return;
    const request = new AbortController();
    const timer = window.setInterval(() => {
      void getMealImport(workspaceId, job.id, request.signal).then((result) => {
        if (!request.signal.aborted) setJob(result);
      }).catch(() => {});
    }, 1200);
    return () => { request.abort(); window.clearInterval(timer); };
  }, [workspaceId, job?.id, job?.state, busy]);

  function begin(kind: NonNullable<typeof busy>) {
    action.current?.abort();
    const request = new AbortController();
    action.current = request;
    setBusy(kind);
    setError("");
    return request;
  }

  function report(request: AbortController, err: unknown) {
    if (!request.signal.aborted) setError(err instanceof Error ? err.message : t(text.genericFailure));
  }

  async function stage(input: MealImportSource | File) {
    const request = begin("staging");
    try {
      let source: MealImportSource;
      if (input instanceof File) {
        const limit = /\.(png|jpe?g)$/i.test(input.name) ? 2 * 1024 * 1024 : 24000;
        if (input.size > limit) throw new Error(t(text.fileSize));
        source = { case: "attachment", value: { filename: input.name, content: new Uint8Array(await input.arrayBuffer()) } };
      } else source = input;
      const staged = await stageMealImport(workspaceId, source, request.signal);
      if (request.signal.aborted) return;
      setPhoto(input instanceof File && staged.sourceKind === "image" ? { id: staged.id, file: input } : undefined);
      rememberImport(workspaceId, staged.id);
      setJob(staged);
      if (staged.state === "queued") {
        setBusy("reading");
        await loadAttempt(staged, request);
      }
    } catch (err) { report(request, err); }
    finally { if (!request.signal.aborted) setBusy(undefined); }
  }

  async function retry() {
    if (!job) return;
    const request = begin("reading");
    try {
      await loadAttempt(job, request);
    } catch (err) { report(request, err); }
    finally { if (!request.signal.aborted) setBusy(undefined); }
  }

  async function loadAttempt(job: MealImport, request: AbortController) {
    const result = await runMealImport(workspaceId, job.id, job.attempts, request.signal);
    if (!request.signal.aborted) setJob(result);
  }

  async function cancel() {
    if (!job) return;
    const request = begin("canceling");
    try {
      // The original run may have reached the server before the browser
      // disconnected. Read its attempt number before discarding it.
      const current = await getMealImport(workspaceId, job.id, request.signal);
      const result = await cancelMealImport(workspaceId, current.id, current.attempts, request.signal);
      if (!request.signal.aborted) setJob(result);
    } catch (err) { report(request, err); }
    finally { if (!request.signal.aborted) setBusy(undefined); }
  }

  const reading = busy === "reading" || job?.state === "running";
  const jobError = job ? errors[job.errorCode] ?? text.genericFailure : text.genericFailure;
  return <details className="capture-import" open={job ? true : undefined}>
    <summary>{t(text.title)}</summary>
    <div className="meals-capture-actions">
      <button type="button" disabled={disabled || Boolean(busy) || reading || !url.trim()} onClick={() => void stage({ case: "url", value: url })}>{t(text.readLink)}</button>
      <button type="button" disabled={disabled || Boolean(busy) || reading || !notes.trim()} onClick={() => void stage({ case: "notes", value: notes })}>{t(text.reviewNotes)}</button>
    </div>
    <label htmlFor="meal-import-file">{t(text.attachment)}</label>
    <input id="meal-import-file" type="file" accept=".txt,.md,.markdown,.png,.jpg,.jpeg" disabled={disabled || Boolean(busy) || reading} onChange={(event) => {
      const file = event.target.files?.[0];
      event.target.value = "";
      if (file) void stage(file);
    }} />
    <p>{t(text.attachmentHint)}</p>
    {(reading || busy === "staging" || busy === "canceling") && <p role="status">{t(busy === "staging" ? text.staging : busy === "canceling" ? text.canceling : text.reading)}</p>}
    {error && <p role="alert">{error}</p>}
    {job && <div className="capture-import-result">
      <p className="capture-import-source"><strong>{t(text.source)}</strong> {job.sourceName}</p>
      {photo?.id === job.id && photoPreview && <img className="capture-import-photo" src={photoPreview} alt={t(text.photoAlt)} />}
      {job.finalUrl && job.finalUrl !== job.sourceName && <p className="capture-import-source">{t(text.fetchedFrom)} {job.finalUrl}</p>}
      {job.state === "failed" && <p role="alert">{t(jobError)} {t(text.manualFallback)}</p>}
      {job.state === "canceled" && <p role="status">{t(text.canceled)}</p>}
      {job.proposal && !reading && <ImportReview key={`${job.id}:${job.attempts}`} job={job} currentTitle={title} currentURL={url} disabled={disabled || Boolean(busy)} onApply={onApply} />}
      <div className="meals-capture-actions">
        {!reading && ["queued", "failed", "canceled"].includes(job.state) && <button type="button" disabled={disabled || Boolean(busy)} onClick={() => void retry()}>{t(job.state === "queued" ? text.read : text.retry)}</button>}
        {(reading || job.state === "queued" || job.state === "waiting_for_review") && <button type="button" disabled={disabled || (Boolean(busy) && busy !== "reading")} onClick={() => void cancel()}>{t(text.cancel)}</button>}
      </div>
    </div>}
  </details>;
}

function ImportReview({ job, currentTitle, currentURL, disabled, onApply }: {
  job: MealImport;
  currentTitle: string;
  currentURL: string;
  disabled: boolean;
  onApply: (selection: SelectedImport) => void;
}) {
  const { t } = useTranslation();
  const isPhoto = job.sourceKind === "image";
  const proposal = job.proposal;
  const [selectedName, setSelectedName] = useState<string | undefined>(() => !isPhoto && !currentTitle.trim() ? currentTitle : undefined);
  const [ingredients, setIngredients] = useState(() => new Set(isPhoto ? [] : proposal?.ingredients.map((item) => item.sourceLine)));
  const [instructions, setInstructions] = useState(false);
  const includeTitle = selectedName === currentTitle;
  const changedURL = job.sourceKind === "url" && currentURL.trim() !== "" && currentURL.trim() !== job.sourceName;
  if (!proposal) return null;
  return <fieldset className="capture-review">
    <legend>{t(text.review)}</legend>
    {isPhoto && <p>{t(text.ocrReview)}</p>}
    {proposal.name && <label><input type="checkbox" checked={includeTitle} onChange={(event) => setSelectedName(event.target.checked ? currentTitle : undefined)} />{t(strings.capture.useTitle, { title: proposal.name })}</label>}
    {proposal.name && currentTitle.trim() && currentTitle !== proposal.name && <p>{t(text.existingTitle, { title: currentTitle })}</p>}
    {proposal.ingredients.map(({ sourceLine }) => <label key={sourceLine}>
      <input type="checkbox" checked={ingredients.has(sourceLine)} onChange={(event) => {
        const next = new Set(ingredients);
        if (event.target.checked) next.add(sourceLine);
        else next.delete(sourceLine);
        setIngredients(next);
      }} />
      {sourceLine}
    </label>)}
    {proposal.ingredients.length > 0 && <p>{t(strings.capture.checkIngredients)}</p>}
    {job.instructions.length > 0 && <>
      <label><input type="checkbox" checked={instructions} onChange={(event) => setInstructions(event.target.checked)} />{t(text.keepDirections)}</label>
      <ol>{job.instructions.map((step, index) => <li key={index}>{step}</li>)}</ol>
    </>}
    {proposal.questions.length > 0 && <ul aria-label={t(strings.capture.openQuestions)}>{proposal.questions.map((question) => <li key={question}>{question}</li>)}</ul>}
    <details><summary>{t(text.original)}</summary><pre>{job.originalText}</pre></details>
    <p>{t(text.unknowns)}</p>
    {changedURL && <p role="status">{t(text.linkConflict)}</p>}
    <div className="meals-capture-actions"><button type="button" disabled={disabled || changedURL} onClick={() => onApply({
      source: job,
      title: includeTitle ? proposal.name : "",
      ingredients: proposal.ingredients.map((item) => item.sourceLine).filter((line) => ingredients.has(line)),
      instructions: instructions ? job.instructions : [],
    })}>{t(strings.capture.useSelected)}</button></div>
  </fieldset>;
}

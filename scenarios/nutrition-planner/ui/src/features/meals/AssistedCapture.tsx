import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useRef, useState } from "react";
import { ConnectError } from "@connectrpc/connect";
import type { ExtractMealResponse } from "@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb";
import { extractMeal } from "../../api/capture";

type Review = {
  source: string;
  proposal: ExtractMealResponse;
  selectedTitleFor: string | undefined;
  includedLines: string[];
};

export function AssistedCapture({ workspaceId, available, source, title, disabled, onApply, onFailure, onRead, onCorrectSource }: {
  workspaceId: string;
  available: boolean;
  source: string;
  title: string;
  disabled: boolean;
  onApply: (title: string, lines: string[]) => void;
  onFailure: (source: string, message: string) => void;
  onRead: () => void;
  onCorrectSource: () => void;
}) {
  const { t } = useTranslation();
  const [review, setReview] = useState<Review>();
  const [retry, setRetry] = useState(false);
  const [busy, setBusy] = useState(false);
  const action = useRef<AbortController>();
  const currentReview = review?.source === source ? review : undefined;
  const includeTitle = currentReview?.selectedTitleFor === title;

  useEffect(() => {
    setReview(undefined);
    setBusy(false);
    return () => action.current?.abort();
  }, [source, workspaceId]);

  async function extract() {
    action.current?.abort();
    const request = new AbortController();
    action.current = request;
    setBusy(true);
    onRead();
    setReview(undefined);
    try {
      const proposal = await extractMeal(workspaceId, source, request.signal);
      if (request.signal.aborted) return;
      if (proposal.schemaVersion !== 1 || !proposal.sourceId) throw new Error(t(strings.capture.invalidProposal));
      setRetry(false);
      setReview({
        source, proposal, selectedTitleFor: proposal.name && !title.trim() ? title : undefined,
        includedLines: proposal.ingredients.map((ingredient) => ingredient.sourceLine),
      });
    } catch (err) {
      if (!request.signal.aborted) {
        setRetry(true);
        onFailure(source, err instanceof ConnectError ? err.rawMessage : err instanceof Error ? err.message : t(strings.capture.assistanceUnavailable));
      }
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }

  if (!available) return null;
  return <div className="capture-assist">
    <div className="meals-capture-actions">
      {retry && <button type="button" disabled={disabled} onClick={onCorrectSource}>{t(strings.capture.correctSource)}</button>}
      <button type="button" disabled={disabled || busy || !source.trim()} onClick={() => void extract()}>
        {t(busy ? strings.capture.reading : retry ? strings.capture.retryExtraction : strings.capture.suggest)}
      </button>
    </div>
    {currentReview && <fieldset className="capture-review">
      <legend>{t(strings.capture.reviewDetails)}</legend>
      {currentReview.proposal.name && <label>
        <input type="checkbox" checked={includeTitle} onChange={(event) => setReview({ ...currentReview, selectedTitleFor: event.target.checked ? title : undefined })} />
        {t(strings.capture.useTitle, { title: currentReview.proposal.name })}
      </label>}
      {currentReview.proposal.ingredients.map(({ sourceLine }) => <label key={sourceLine}>
        <input type="checkbox" checked={currentReview.includedLines.includes(sourceLine)} onChange={(event) => {
          const selected = new Set(currentReview.includedLines);
          if (event.target.checked) selected.add(sourceLine);
          else selected.delete(sourceLine);
          setReview({ ...currentReview, includedLines: currentReview.proposal.ingredients.map((item) => item.sourceLine).filter((line) => selected.has(line)) });
        }} />
        {sourceLine}
      </label>)}
      {currentReview.proposal.questions.length > 0 && <ul aria-label={t(strings.capture.openQuestions)}>
        {currentReview.proposal.questions.map((question, index) => <li key={index}>{question}</li>)}
      </ul>}
      {currentReview.proposal.ingredients.length > 0 && <p>{t(strings.capture.checkIngredients)}</p>}
      {!currentReview.proposal.name && currentReview.proposal.ingredients.length === 0 && <p>{t(strings.capture.noDetails)}</p>}
      <div className="meals-capture-actions">
        <button type="button" disabled={disabled || (!includeTitle && currentReview.includedLines.length === 0)} onClick={() => {
          onApply(includeTitle ? currentReview.proposal.name : "", currentReview.includedLines);
          setReview(undefined);
        }}>{t(strings.capture.useSelected)}</button>
        <button type="button" onClick={() => setReview(undefined)}>{t(strings.capture.dismiss)}</button>
      </div>
    </fieldset>}
  </div>;
}

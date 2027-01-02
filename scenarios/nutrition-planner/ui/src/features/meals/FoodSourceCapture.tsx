import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useRef, useState, type FormEvent } from "react";
import type { FoodMatch, ReviewFoodResponse } from "@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb";
import { reviewFood, saveFood, searchFoods } from "../../api/capture";
import type { CatalogRevision } from "../../api/catalog";

export function FoodSourceCapture({ workspaceId, available, onSave }: {
  workspaceId: string;
  available: boolean;
  onSave: (revision: CatalogRevision) => void;
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  const [matches, setMatches] = useState<FoodMatch[]>();
  const [reviewedSourceId, setReviewedSourceId] = useState("");
  const [review, setReview] = useState<ReviewFoodResponse>();
  const [saved, setSaved] = useState<CatalogRevision>();
  const [busy, setBusy] = useState<"search" | "review" | "save">();
  const [error, setError] = useState("");
  const request = useRef<AbortController>();
  const capture = useRef<HTMLDetailsElement>(null);
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  const reviewedMatch = useRef<HTMLButtonElement>(null);
  const saveConfirmation = useRef<HTMLParagraphElement>(null);

  useEffect(() => () => request.current?.abort(), [workspaceId]);

  useEffect(() => {
    const activeElement = document.activeElement;
    if (!capture.current?.open || (activeElement !== document.body && !capture.current.contains(activeElement))) return;
    const target = saved ? saveConfirmation.current : review?.candidate ? reviewHeading.current : reviewedMatch.current;
    target?.focus();
  }, [review, saved]);

  function start(action: "search" | "review" | "save") {
    request.current?.abort();
    const nextRequest = new AbortController();
    request.current = nextRequest;
    setBusy(action);
    setError("");
    setSaved(undefined);
    return nextRequest;
  }

  async function search(event: FormEvent) {
    event.preventDefault();
    const { signal } = start("search");
    setMatches(undefined);
    setReviewedSourceId("");
    setReview(undefined);
    try {
      const result = await searchFoods(workspaceId, query, signal);
      if (!signal.aborted) setMatches(result.matches);
    } catch (err) {
      if (!signal.aborted) setError(err instanceof Error ? err.message : t(strings.capture.foodSearchFailed));
    } finally {
      if (!signal.aborted) setBusy(undefined);
    }
  }

  async function openReview(sourceId: string) {
    const { signal } = start("review");
    setReviewedSourceId(sourceId);
    try {
      const result = await reviewFood(workspaceId, sourceId, signal);
      if (!result.candidate) throw new Error(t(strings.capture.noFoodEvidence));
      if (!signal.aborted) setReview(result);
    } catch (err) {
      if (!signal.aborted) setError(err instanceof Error ? err.message : t(strings.capture.foodReviewFailed));
    } finally {
      if (!signal.aborted) setBusy(undefined);
    }
  }

  async function saveReviewedFood() {
    if (!review) return;
    const { signal } = start("save");
    try {
      const result = await saveFood(workspaceId, review.reviewId);
      if (!result.revision) throw new Error(t(strings.capture.noSavedFood));
      if (signal.aborted) return;
      onSave(result.revision);
      setSaved(result.revision);
      setReview(undefined);
    } catch (err) {
      if (!signal.aborted) setError(err instanceof Error ? err.message : t(strings.capture.foodSaveFailed));
    } finally {
      if (!signal.aborted) setBusy(undefined);
    }
  }

  const food = review?.candidate;
  return <details ref={capture} className="meals-capture food-source-capture">
    <summary>{t(strings.capture.fdcTitle)}<span>{t(strings.capture.fdcSummary)}</span></summary>
    {!available ? <p>{t(strings.capture.fdcUnavailable)}</p> : <>
      <form onSubmit={(event) => void search(event)} aria-label={t(strings.capture.findFood)}>
        <label htmlFor="food-source-search">{t(strings.capture.foodName)}</label>
        <input id="food-source-search" type="search" value={query} maxLength={160} disabled={Boolean(busy)} onChange={(event) => {
          setQuery(event.target.value);
          setMatches(undefined);
          setReviewedSourceId("");
          setReview(undefined);
          setSaved(undefined);
          setError("");
        }} placeholder={t(strings.capture.foodQueryHint)} />
        <div className="meals-capture-actions">
          <button type="submit" disabled={Boolean(busy) || query.trim().length < 2}>{t(strings.capture.searchUsda)}</button>
        </div>
      </form>
      {busy && <p role="status">{t(busy === "search" ? strings.capture.fdcSearching : busy === "review" ? strings.capture.fdcReviewing : strings.capture.fdcSaving)}</p>}
      {error && <p role="alert">{error}</p>}
      {matches?.length === 0 && <p role="status">{t(strings.capture.noMatches)}</p>}
      {matches && matches.length > 0 && !food && !saved && <ul className="food-source-results" aria-label={t(strings.capture.fdcMatches)}>
        {matches.map((match) => <li key={match.sourceId}>
          <div><strong>{match.name}</strong><p>{[match.brand, match.dataType, `FDC ${match.sourceId}`].filter(Boolean).join(" · ")}</p></div>
          <div className="meals-capture-actions"><button ref={match.sourceId === reviewedSourceId ? reviewedMatch : undefined} type="button" disabled={Boolean(busy)} onClick={() => void openReview(match.sourceId)} aria-label={t(strings.capture.reviewFdcMatch, { name: match.name, id: match.sourceId })}>{t(strings.capture.reviewFood)}</button></div>
        </li>)}
      </ul>}
      {food && <section className="food-source-review" aria-labelledby="food-source-review-title">
        <h3 id="food-source-review-title" ref={reviewHeading} tabIndex={-1}>{food.name}</h3>
        <p>{[food.productName, review.dataType, review.sourceVersion].filter(Boolean).join(" · ")}</p>
        <p><a href={food.sourceRef} target="_blank" rel="noreferrer">{t(strings.capture.fdcEvidence)}</a>{review.observedAt && <> · {t(strings.capture.retrieval, { date: review.observedAt })}</>}</p>
        <table>
          <caption>{t(strings.capture.foodBasis, { quantity: food.servingQuantity, unit: food.servingUnit })}</caption>
          <thead><tr><th scope="col">{t(strings.capture.nutrient)}</th><th scope="col">{t(strings.capture.amount)}</th><th scope="col">{t(strings.capture.evidence)}</th></tr></thead>
          <tbody>{food.nutrients.map((item) => <tr key={item.nutrientId}>
            <th scope="row">{item.nutrientId.replace(/_/g, " ")}</th>
            <td>{item.amount} {item.unit}</td>
            <td>{t(item.evidence === "label" ? strings.capture.productLabel : strings.capture.usdaSource)}</td>
          </tr>)}</tbody>
        </table>
        {review.warnings.map((warning) => <p key={warning}>{warning}</p>)}
        <div className="meals-capture-actions">
          <button type="button" disabled={Boolean(busy)} onClick={() => void saveReviewedFood()}>{t(strings.capture.saveFood)}</button>
          <button type="button" disabled={Boolean(busy)} onClick={() => {
            setError("");
            setReview(undefined);
          }}>{t(strings.capture.backToResults)}</button>
        </div>
      </section>}
      {saved && <p ref={saveConfirmation} role="status" tabIndex={-1}>{t(strings.capture.foodSaved, { name: saved.name })}</p>}
    </>}
  </details>;
}

import { useEffect, useState } from "react";
import { previewBatchPreparation, type BatchPreparationInput, type BatchPreparationPreview } from "../../api/inventory";

export type PreparationReview =
  | { status: "inactive" | "loading" | "failed" | "stale" }
  | { status: "ready"; preview: BatchPreparationPreview };

export function useBatchPreparation(input: BatchPreparationInput | undefined) {
  const key = input ? JSON.stringify({ ...input, recipeRevision: input.recipeRevision.toString() }) : "";
  const [result, setResult] = useState<{ key: string; review: PreparationReview }>();
  const [staleKey, setStaleKey] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!input || key === staleKey) return;
    const cancelled = new AbortController();
    async function load(payload: BatchPreparationInput) {
      try {
        const preview = await previewBatchPreparation(payload, cancelled.signal);
        if (!preview.reviewToken && !preview.alreadyRecorded) throw new Error("Missing batch review token.");
        if (!cancelled.signal.aborted) setResult({ key, review: { status: "ready", preview } });
      } catch {
        if (!cancelled.signal.aborted) setResult({ key, review: { status: "failed" } });
      }
    }
    const request = window.setTimeout(() => { void load(input); }, 150);
    return () => {
      window.clearTimeout(request);
      cancelled.abort();
    };
  }, [input, key, staleKey, attempt]);

  const review: PreparationReview = !input ? { status: "inactive" }
    : key === staleKey ? { status: "stale" }
      : result?.key === key ? result.review : { status: "loading" };

  function refresh() {
    setResult(undefined);
    setStaleKey("");
    setAttempt((count) => count + 1);
  }

  function markStale() {
    setStaleKey(key);
  }

  return { review, refresh, markStale };
}

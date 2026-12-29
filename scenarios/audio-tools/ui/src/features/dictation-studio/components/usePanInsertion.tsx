import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";

type InsertionResult = "inserted" | "undone" | "cancelled" | "refused" | "unconfirmed";

declare global {
  interface Window {
    panInsertion?: {
      available(): Promise<boolean>;
      request(text: string): Promise<InsertionResult>;
      maxBytes?(): Promise<number>;
      undo?(): Promise<InsertionResult>;
    };
  }
}

// Both dictation surfaces share one owner-negotiated, atomic native request.
// A draft with a missing acknowledgment stays locked until the user edits it.
export function usePanInsertion(value: string, onStart: () => void) {
  const { t } = useTranslation();
  const [limit, setLimit] = useState(0);
  const [receipt, setReceipt] = useState<{ value: string; undo: boolean }>();
  const locked = receipt?.value === value;
  const tooLong = limit > 0 && new TextEncoder().encode(value).length > limit;
  const [insertionPending, setInsertionPending] = useState(false);
  const [insertionResult, setInsertionResult] = useState<{ value: string; result: InsertionResult }>();

  useEffect(() => {
    let active = true;
    const owner = window.panInsertion;
    void owner?.available().then(async available => {
      if (!available) return;
      const bytes = await owner.maxBytes?.().catch(() => 1024) ?? 1024;
      if (active) setLimit(bytes);
    }).catch(() => {});
    return () => { active = false; };
  }, []);

  const requestInsertion = async (undo = false) => {
    const owner = window.panInsertion;
    if (!owner || insertionPending || (undo ? !receipt?.undo || !locked : locked || tooLong)) return;
    setInsertionResult(undefined);
    onStart();
    setInsertionPending(true);
    try {
      const result = undo ? await owner.undo?.() ?? "refused" : await owner.request(value);
      setInsertionResult({ value, result });
      if (result === "undone") setReceipt(undefined);
      if (result === "inserted" || result === "unconfirmed") {
        setReceipt({ value, undo: result === "inserted" && !!owner.undo && limit > 1024 });
      }
    } catch {
      setReceipt({ value, undo: false });
      setInsertionResult({ value, result: "unconfirmed" });
    } finally {
      setInsertionPending(false);
    }
  };

  const controls = (
    <>
      {limit > 0 && (
        <Button type="button" size="sm" variant="secondary"
          disabled={!value.trim() || insertionPending || tooLong || locked}
          onClick={() => void requestInsertion()}>
          {t(strings.dictationStudio.insertTranscript)}
        </Button>
      )}
      {locked && receipt.undo && (
        <Button type="button" size="sm" variant="secondary" disabled={insertionPending}
          onClick={() => void requestInsertion(true)}>
          {t(strings.dictationStudio.undoInsertion)}
        </Button>
      )}
    </>
  );
  const status = tooLong ? t(strings.dictationStudio.insertionTooLong) :
    insertionResult?.value === value && t({
      inserted: strings.dictationStudio.insertTranscriptSuccess,
      undone: strings.dictationStudio.insertionUndone,
      cancelled: strings.dictationStudio.insertTranscriptCancelled,
      refused: strings.dictationStudio.insertTranscriptRefused,
      unconfirmed: strings.dictationStudio.insertTranscriptUnconfirmed,
    }[insertionResult.result]);
  return { pending: insertionPending, controls, status };
}

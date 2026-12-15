import { useEffect, useRef, useState } from "react";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { selectors } from "../../../consts/selectors";

type InsertionResult = "inserted" | "cancelled" | "refused" | "unconfirmed";

declare global {
  interface Window {
    panInsertion?: {
      available(): Promise<boolean>;
      request(text: string): Promise<InsertionResult>;
    };
  }
}

interface Props {
  value: string;
  onChange: (value: string) => void;
  readOnly?: boolean;
}

// TranscriptEditor lets the operator correct the streamed batch transcript
// into the exact ground-truth reference text stored with the clip.
export function TranscriptEditor({ value, onChange, readOnly = false }: Props) {
  const { t } = useTranslation();
  const editor = useRef<HTMLTextAreaElement>(null);
  const [copyResult, setCopyResult] = useState<{ value: string; copied: boolean }>();
  const [copyPending, setCopyPending] = useState(false);

  const [insertionAvailable, setInsertionAvailable] = useState(false);
  const [insertionPending, setInsertionPending] = useState(false);
  const [insertionResult, setInsertionResult] = useState<{ value: string; result: InsertionResult }>();

  useEffect(() => {
    let active = true;
    void window.panInsertion?.available().then((available) => {
      if (active) setInsertionAvailable(available);
    }).catch(() => {});
    return () => { active = false; };
  }, []);

  const requestInsertion = async () => {
    const owner = window.panInsertion;
    if (!owner || insertionPending) return;
    setInsertionResult(undefined);
    setCopyResult(undefined);
    setInsertionPending(true);
    try {
      setInsertionResult({ value, result: await owner.request(value) });
    } catch {
      setInsertionResult({ value, result: "unconfirmed" });
    } finally {
      setInsertionPending(false);
    }
  };

  const copyTranscript = async () => {
    setCopyResult(undefined);
    setInsertionResult(undefined);
    setCopyPending(true);
    try {
      await navigator.clipboard.writeText(value);
      setCopyResult({ value, copied: true });
    } catch {
      if (editor.current?.value === value) {
        editor.current.focus();
        editor.current.select();
        setCopyResult({ value, copied: false });
      }
    } finally {
      setCopyPending(false);
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-app-muted-foreground">
        {readOnly ? t(strings.dictationStudio.transcriptLockedHint) : t(strings.dictationStudio.transcriptHint)}
      </p>
      <Textarea
        ref={editor}
        data-testid={selectors.dictationStudio.transcriptEditor}
        aria-label={t(strings.dictationStudio.transcriptTitle)}
        value={value}
        placeholder={t(strings.dictationStudio.transcriptPlaceholder)}
        readOnly={readOnly}
        onChange={(e) => {
          setCopyResult(undefined);
          setInsertionResult(undefined);
          onChange(e.currentTarget.value);
        }}
        rows={4}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" variant="secondary" disabled={!value.trim() || copyPending} onClick={() => void copyTranscript()}>
          {t(strings.dictationStudio.copyTranscript)}
        </Button>
        {insertionAvailable && (
          <Button type="button" size="sm" variant="secondary"
            disabled={!value.trim() || insertionPending || new TextEncoder().encode(value).length > 1024}
            onClick={() => void requestInsertion()}>
            {t(strings.dictationStudio.insertTranscript)}
          </Button>
        )}
        <span role="status" className="text-xs text-app-muted-foreground">
          {copyResult?.value === value && t(copyResult.copied
            ? strings.dictationStudio.copyTranscriptSuccess
            : strings.dictationStudio.copyTranscriptManual)}
          {insertionResult?.value === value && t({
            inserted: strings.dictationStudio.insertTranscriptSuccess,
            cancelled: strings.dictationStudio.insertTranscriptCancelled,
            refused: strings.dictationStudio.insertTranscriptRefused,
            unconfirmed: strings.dictationStudio.insertTranscriptUnconfirmed,
          }[insertionResult.result])}
        </span>
      </div>
    </div>
  );
}

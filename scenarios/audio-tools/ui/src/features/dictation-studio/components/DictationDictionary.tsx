import type { useDictationDictionary } from "../useDictationDictionary";
import { useLayoutEffect, useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { appendPronunciation, dictionaryLimit, dictionaryTerms } from "../dictionary";

interface Props {
  dictionary: ReturnType<typeof useDictationDictionary>;
  disabled: boolean;
  download: (blob: Blob, filename: string) => void;
}

export function DictationDictionary({ dictionary, disabled, download }: Props) {
  const { value, enabled, change: onChange, importFile } = dictionary;
  const { t } = useTranslation();
  const labels = strings.dictationStudio;
  const picker = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const [importing, setImporting] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const [spoken, setSpoken] = useState("");
  const [spelling, setSpelling] = useState("");
  const pair = appendPronunciation(value, spoken, spelling);
  const list = dictionaryTerms(value).join("\n");

  useLayoutEffect(() => {
    setSpoken("");
    setSpelling("");
    setInvalid(false);
  }, [dictionary.storageKey]);

  const summary = !list ? labels.dictionary : enabled ? labels.dictionaryActive : labels.dictionaryPaused;

  useLayoutEffect(() => {
    setImporting(false);
    return () => pending.current?.abort();
  }, [disabled, importFile]);

  async function importList(file: File) {
    const request = new AbortController();
    pending.current = request;
    setImporting(true);
    setInvalid(false);
    try {
      await importFile(file, request.signal);
    } catch {
      if (!request.signal.aborted) setInvalid(true);
    } finally {
      if (!request.signal.aborted) setImporting(false);
    }
  }

  return (
    <details className="text-sm">
      <summary className="cursor-pointer">{t(summary)}</summary>
      <fieldset disabled={disabled || importing}>
        <label>
          {t(labels.dictionaryHelp)}
          <textarea
            className="mt-1 block w-full rounded border bg-transparent p-2"
            rows={3} maxLength={dictionaryLimit} spellCheck={false} autoComplete="off"
            value={value}
            onChange={event => { setInvalid(false); onChange(event.target.value); }}
          />
        </label>
        <details className="my-2">
          <summary className="cursor-pointer">{t(labels.pronunciation)}</summary>
          <p>{t(labels.pronunciationHelp)}</p>
          <div className="my-2 flex flex-wrap items-end gap-2">
            {([[labels.heard, spoken, setSpoken], [labels.preferred, spelling, setSpelling]] as const).map(([key, text, change]) => (
              <label key={key}>{t(key)}
                <input className="mt-1 block w-full rounded border bg-transparent p-2" dir="auto"
                  autoComplete="off" spellCheck={false} maxLength={dictionaryLimit}
                  value={text} onChange={event => change(event.target.value)} />
              </label>
            ))}
            <Button type="button" variant="secondary" disabled={!pair} onClick={() => {
              if (!pair) return;
              onChange(pair);
              setInvalid(false);
              setSpoken("");
              setSpelling("");
            }}>{t(labels.addPronunciation)}</Button>
          </div>
          {spoken.trim() && spelling.trim() && !pair && <p role="status">{t(labels.pronunciationInvalid)}</p>}
        </details>
        {list && (
          <div className="mt-2">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={enabled} onChange={event => dictionary.toggle(event.target.checked)} />
              {t(labels.dictionaryUse)}
            </label>
            <p>{t(labels.dictionaryWarning)}</p>
          </div>
        )}
        <input hidden ref={picker} type="file" accept=".txt,text/plain" onChange={event => {
          const file = event.target.files?.[0];
          if (file) void importList(file);
          event.target.value = "";
        }} />
        <div className="mt-2 flex flex-wrap gap-2">
          <Button type="button" variant="secondary" onClick={() => picker.current?.click()}>
            {t(labels.dictionaryImport)}
          </Button>
          <Button type="button" variant="secondary" disabled={!list}
            onClick={() => download(new Blob([list], { type: "text/plain;charset=utf-8" }), "dictionary.txt")}>
            {t(labels.dictionaryExport)}
          </Button>
          <Button type="button" variant="secondary" disabled={!list || !dictionary.dirty || dictionary.unavailable}
            onClick={dictionary.save}>
            {t(labels.dictionarySave)}
          </Button>
          {dictionary.dirty && dictionary.stored && (
            <Button type="button" variant="secondary" onClick={dictionary.revert}>{t(labels.dictionaryRevert)}</Button>
          )}
          <Button type="button" variant="secondary" disabled={!dictionary.canClear}
            onClick={() => { setInvalid(false); dictionary.clear(); }}>
            {t(labels.dictionaryClear)}
          </Button>
        </div>
        {dictionary.stored && <p role="status">{t(dictionary.dirty ? labels.dictionaryUnsaved : labels.dictionarySaved)}</p>}
        {(dictionary.unavailable || dictionary.failed) && <p role="alert">{t(labels.dictionaryStorage)}</p>}
        {invalid && <p role="alert">{t(labels.dictionaryInvalid)}</p>}
      </fieldset>
    </details>
  );
}

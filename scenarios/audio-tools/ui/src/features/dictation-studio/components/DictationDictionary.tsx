import type { useDictationDictionary } from "../useDictationDictionary";
import { useEffect, useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { dictionaryLimit, dictionaryTerms, mergeDictionary } from "../dictionary";

interface Props {
  dictionary: ReturnType<typeof useDictationDictionary>;
  disabled: boolean;
  download: (blob: Blob, filename: string) => void;
}

export function DictationDictionary({ dictionary, disabled, download }: Props) {
  const { value, enabled, toggle: onEnable, change: onChange } = dictionary;
  const { t } = useTranslation();
  const labels = strings.dictationStudio;
  const picker = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [invalid, setInvalid] = useState(false);
  const list = dictionaryTerms(value).join("\n");

  const summary = !list ? labels.dictionary : enabled ? labels.dictionaryActive : labels.dictionaryPaused;

  useEffect(() => {
    if (!file) return;
    if (disabled) {
      setFile(null);
      return;
    }
    let active = true;
    void mergeDictionary(value, file).then(
      merged => { if (active) onChange(merged); },
      () => { if (active) setInvalid(true); },
    ).finally(() => { if (active) setFile(null); });
    return () => { active = false; };
  }, [disabled, file, onChange, value]);

  return (
    <details className="text-sm">
      <summary className="cursor-pointer">{t(summary)}</summary>
      <fieldset disabled={disabled || !!file}>
        <label>
          {t(labels.dictionaryHelp)}
          <textarea
            className="mt-1 block w-full rounded border bg-transparent p-2"
            rows={3} maxLength={dictionaryLimit} spellCheck={false} autoComplete="off"
            value={value}
            onChange={event => { setInvalid(false); onChange(event.target.value); }}
          />
        </label>
        {list && (
          <div className="mt-2">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={enabled} onChange={event => onEnable(event.target.checked)} />
              {t(labels.dictionaryUse)}
            </label>
            <p>{t(labels.dictionaryWarning)}</p>
          </div>
        )}
        <input hidden ref={picker} type="file" accept=".txt,text/plain" onChange={event => {
          setInvalid(false);
          setFile(event.target.files?.[0] ?? null);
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
          <Button type="button" variant="secondary" disabled={!value && !dictionary.stored}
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

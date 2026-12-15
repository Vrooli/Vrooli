import { useState } from "react";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useNamedSelection, type NamedSelectionClient } from "./useNamedSelection";

/** Parts of a picture people name most often; each is a phrase the default model selects well. */
const QUICK_PHRASES = [
  { phrase: "hair", label: strings.workspace.mask.select.hair },
  { phrase: "jacket", label: strings.workspace.mask.select.jacket },
] as const;

export interface MaskSelectByNameProps {
  /** The picture to select in (the current canvas image), or null. */
  image: File | null;
  /** Receives the selection's mask and the phrase that produced it. */
  onSelected: (mask: File, phrase: string) => void;
  /** Injected seam for tests; the live service client otherwise. */
  client?: NamedSelectionClient;
}

/**
 * Name what to change instead of painting it: a typed phrase or a quick choice
 * runs a segmentation job and hands its mask to the edit. A phone can type a word
 * where a finger cannot trace hair.
 */
export function MaskSelectByName({ image, onSelected, client }: MaskSelectByNameProps) {
  const { t } = useTranslation();
  const selection = useNamedSelection(client);
  const [formStore] = useState(() => createFormStore({ initialValues: { phrase: "" } }));
  const phrase = useFormStore(formStore, "phrase");

  const run = async (text: string) => {
    if (!image || selection.busy || !text.trim()) return;
    const mask = await selection.select(image, text);
    if (mask) onSelected(mask, text.trim());
  };

  return (
    <Form
      store={formStore}
      data-testid={selectors.workspace.mask.selectRoot}
      onSubmit={(values: { phrase: string }) => run(values.phrase)}
      className="flex flex-col gap-2"
      aria-label={t(strings.workspace.mask.select.title)}
    >
      <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
        <span>{t(strings.workspace.mask.select.title)}</span>
        <div className="flex gap-2">
          <RclInput
            data-testid={selectors.workspace.mask.selectInput}
            type="text"
            value={phrase.value}
            maxLength={120}
            placeholder={t(strings.workspace.mask.select.placeholder)}
            onChange={(event) => phrase.setValue(event.target.value)}
            className="min-w-0 flex-1 rounded-control border border-app-border bg-app-surface px-2 py-2 text-sm text-app-foreground"
          />
          <RclButton
            type="submit"
            data-testid={selectors.workspace.mask.selectRun}
            disabled={!image || selection.busy || !phrase.value.trim()}
            className="rounded-control bg-app-primary px-3 py-2 text-sm font-medium text-app-primary-foreground disabled:opacity-50"
          >
            {selection.busy ? t(strings.workspace.mask.select.busy) : t(strings.workspace.mask.select.run)}
          </RclButton>
        </div>
      </label>
      <div className="flex flex-wrap gap-2" role="group" aria-label={t(strings.workspace.mask.select.quick)}>
        {QUICK_PHRASES.map((quick) => (
          <RclButton
            key={quick.phrase}
            type="button"
            data-testid={selectors.workspace.maskQuickSelect({ phrase: quick.phrase })}
            disabled={!image || selection.busy}
            onClick={() => {
              phrase.setValue(quick.phrase);
              void run(quick.phrase);
            }}
            className="rounded-control border border-app-border px-3 py-2 text-sm text-app-foreground disabled:opacity-50"
          >
            {t(quick.label)}
          </RclButton>
        ))}
      </div>
      {selection.busy && (
        <p data-testid={selectors.workspace.mask.selectBusy} role="status" className="text-xs text-app-muted-foreground">
          {t(strings.workspace.mask.select.working)}
        </p>
      )}
      {selection.error && (
        <p data-testid={selectors.workspace.mask.selectError} role="alert" className="text-xs text-app-danger">
          {selection.error}
        </p>
      )}
    </Form>
  );
}

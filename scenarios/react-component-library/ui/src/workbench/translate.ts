import { useCallback } from "react";

import { useTranslation } from "../i18n";

/**
 * The loosely typed translator the workbench's copy builders accept.
 *
 * Builders such as the fit rows, the verdict badges and the evidence status
 * line pick their catalog key from data (a check id, a verdict), so the key is
 * a runtime string rather than a `strings.*` accessor. They pair it with its
 * English fallback in a `{ key, fallback }` table the catalog sync can read.
 */
export type Translate = (key: string, options?: Record<string, unknown>) => string;

/** `t()` as a `Translate`, stable across renders for as long as the language is. */
export function useTranslate(): Translate {
  const { t } = useTranslation();
  return useCallback<Translate>(
    (key, options) => t(key as never, options as never) as unknown as string,
    [t],
  );
}

import { useCallback } from "react";
import { useTranslation } from "../i18n";
import en from "../i18n/locales/en.json";
import { strings } from "../consts/strings";

export const brand = en.app.title;
type Key = keyof typeof en.ui;
const keys = new Map((Object.keys(en.ui) as Key[]).map((key) => [en.ui[key], key]));

// The manifest, the rules and the screens share the same vocabulary.
// File names and model-specific labels pass through when the app has no entry.
export function useWords() {
  const { i18n } = useTranslation();
  const language = i18n.language;
  return useCallback(
    (text: string): string => {
      const key = keys.get(text);
      if (!key || language === "en") return text;
      const value: unknown = i18n.getResource(language, "translation", strings.ui[key]);
      return typeof value === "string" ? value : text;
    },
    [i18n, language],
  );
}

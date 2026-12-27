import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import en from "./locales/en.json";

void i18n.use(initReactI18next).init({
  resources: { en: { translation: en } },
  lng: "en",
  fallbackLng: "en",
  // React escapes what it prints. Names come from other people and are only ever text.
  interpolation: { escapeValue: false },
  returnNull: false,
});

/** Every word on a screen comes through here. */
export const t = (key: string, values?: Record<string, unknown>): string => i18n.t(key, { ...values });

export { i18n };

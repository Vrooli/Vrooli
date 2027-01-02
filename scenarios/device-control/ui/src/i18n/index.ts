import i18n from "i18next";
import { initReactI18next, useTranslation } from "react-i18next";
import { LOCALE_CODES, type Locale } from "./locales";
import en from "./locales/en.json";
import enWorkbench from "../workbench/i18n/en.json";

export { LOCALE_CODES, type Locale, i18n, useTranslation };
const STORAGE_KEY = "vrooli.locale";

const LOCALE_CONFIG = {
  en: { nativeLabel: "English", dir: "ltr" },
  ja: { nativeLabel: "日本語", dir: "ltr" },
  ar: { nativeLabel: "العربية", dir: "rtl" },
} as const satisfies Record<Locale, { nativeLabel: string; dir: "ltr" | "rtl" }>;

const catalogs = {
  ar: () => import("./ar"),
  ja: () => import("./ja"),
};

const isSupported = (value?: string | null): value is Locale =>
  Boolean(value && (LOCALE_CODES as readonly string[]).includes(value));

export const getLocaleConfig = (lng: Locale) => LOCALE_CONFIG[lng];
export const getCurrentLocale = (): Locale => (isSupported(i18n.language) ? i18n.language : "en");

function preferredLocale(): Locale {
  if (typeof window === "undefined") return "en";
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (isSupported(stored)) return stored;
  } catch {
    // Storage is optional in an embedded or private browser.
  }
  const primary = window.navigator.language.split("-")[0]?.toLowerCase();
  return isSupported(primary) ? primary : "en";
}

function applyDocumentLocale(lng: string) {
  if (typeof document === "undefined") return;
  document.documentElement.lang = lng;
  document.documentElement.dir = isSupported(lng) ? LOCALE_CONFIG[lng].dir : "ltr";
}

// Keep a complete fallback in the entry bundle, including the recording-to-draft
// path which uses workbench strings before the Library route has loaded.
void i18n.use(initReactI18next).init({
  resources: { en: { translation: en, workbench: enWorkbench } },
  lng: "en",
  fallbackLng: "en",
  interpolation: { escapeValue: false },
  returnNull: false,
});
applyDocumentLocale(i18n.language);

i18n.on("languageChanged", (lng) => {
  applyDocumentLocale(lng);
  if (typeof window !== "undefined" && isSupported(lng)) {
    try {
      window.localStorage.setItem(STORAGE_KEY, lng);
    } catch {
      // Apply the chosen language for this tab.
    }
  }
});

let request = 0;
export async function setLocale(lng: Locale): Promise<boolean> {
  const revision = ++request;
  if (lng !== "en" && !i18n.hasResourceBundle(lng, "translation")) {
    const loaded = await catalogs[lng]().catch(() => undefined);
    // The latest selection owns the document direction and saved preference.
    if (revision !== request) return false;
    if (!loaded) return false;
    i18n.addResourceBundle(lng, "translation", loaded.translation);
    i18n.addResourceBundle(lng, "workbench", loaded.workbench);
  }
  await i18n.changeLanguage(lng);
  return true;
}

export function loadPreferredLocale() {
  const lng = preferredLocale();
  return lng === "en" ? Promise.resolve(true) : setLocale(lng);
}

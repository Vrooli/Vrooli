import i18n from "i18next";
import { initReactI18next, useTranslation } from "react-i18next";
import { LOCALE_CODES, type Locale } from "./locales";
import en from "./locales/en.json";
import { logActionFailure } from "../lib/errors";

interface LocaleConfig {
  /** Native-language label shown in switchers; never translated. */
  nativeLabel: string;
  /** HTML text direction. Set up now so adding RTL locales is a config change, not a code change. */
  dir: "ltr" | "rtl";
  load?: () => Promise<{ default: Record<string, unknown> }>;
}

// `LOCALE_CODES` (in ./locales) is the canonical list of supported locales.
// `LOCALE_CONFIG` is keyed against it so adding a code without an entry — or
// vice versa — is a TypeScript error.
const LOCALE_CONFIG: Record<Locale, LocaleConfig> = {
  en: { nativeLabel: "English", dir: "ltr" },
  ja: { nativeLabel: "日本語", dir: "ltr", load: () => import("./locales/ja.json") },
  ar: { nativeLabel: "العربية", dir: "rtl", load: () => import("./locales/ar.json") },
};

// Re-export so callers that already import { Locale } from "./i18n" keep working.
export { LOCALE_CODES, type Locale };
export const SUPPORTED_LOCALES = LOCALE_CODES;

const STORAGE_KEY = "vrooli.locale";

const isSupported = (lng: string | null | undefined): lng is Locale =>
  Boolean(lng && (SUPPORTED_LOCALES as readonly string[]).includes(lng));

const detectInitialLocale = (): Locale => {
  if (typeof window === "undefined") return "en";
  const stored = window.localStorage.getItem(STORAGE_KEY);
  if (isSupported(stored)) return stored;
  const primary = window.navigator.language.split("-")[0]?.toLowerCase();
  return isSupported(primary) ? primary : "en";
};

const applyDocumentLocale = (lng: string) => {
  if (typeof document === "undefined") return;
  const config = isSupported(lng) ? LOCALE_CONFIG[lng] : LOCALE_CONFIG.en;
  document.documentElement.lang = lng;
  document.documentElement.dir = config.dir;
};

const initialLocale = detectInitialLocale();
const initialized = i18n.use(initReactI18next).init({
  resources: { en: { translation: en } },
  lng: "en",
  fallbackLng: "en",
  // React already escapes interpolated values; double-escaping mangles output.
  interpolation: { escapeValue: false },
  returnNull: false,
});

i18n.on("languageChanged", (lng) => {
  if (typeof window !== "undefined" && isSupported(lng)) {
    window.localStorage.setItem(STORAGE_KEY, lng);
  }
  applyDocumentLocale(lng);
});

applyDocumentLocale(i18n.language);

let latestLocaleRequest = 0;

export async function setLocale(lng: Locale): Promise<void> {
  const request = ++latestLocaleRequest;
  try {
    const { load } = LOCALE_CONFIG[lng];
    if (load && !i18n.hasResourceBundle(lng, "translation")) {
      const catalog = await load();
      i18n.addResourceBundle(lng, "translation", catalog.default);
    }
    if (request === latestLocaleRequest) await i18n.changeLanguage(lng);
  } catch (error) {
    if (request === latestLocaleRequest) {
      logActionFailure("web_console.locale.set", error, { locale: lng });
      throw error;
    }
  }
}

// Keep the launch screen up until the first render has the chosen language and
// direction. A failed chunk leaves English usable and the stored choice intact.
export const localeReady = initialized.then(() =>
  initialLocale === "en" ? undefined : setLocale(initialLocale).catch(() => {}),
);

export const getLocaleConfig = (lng: Locale): LocaleConfig => LOCALE_CONFIG[lng];

/**
 * Resolve the active locale as a typed `Locale`. `i18n.language` at runtime can
 * be `cimode` (test pseudo-locale), a region-tagged code like `en-US`, or a
 * fallback — all of which are typed as `string`. Use this helper anywhere the
 * caller needs to compare against `SUPPORTED_LOCALES` or index `LOCALE_CONFIG`.
 */
export const getCurrentLocale = (): Locale =>
  isSupported(i18n.language) ? i18n.language : "en";

export { i18n, useTranslation };


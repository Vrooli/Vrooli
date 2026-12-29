/**
 * i18n initialization
 *
 * Wires i18next + react-i18next with bundled JSON resources. Components
 * consume strings through `useTranslation()` and the typed key registry
 * in `src/consts/strings.ts`. Non-component code can use the exported
 * `i18n` singleton directly (`i18n.t(strings.x.y)`).
 *
 * Locale resolution order on first load:
 *   1. localStorage (returning visitor's last choice)
 *   2. navigator.language primary subtag (browser preference)
 *   3. "en" (fallback)
 *
 * On every `languageChanged` event we mirror the choice into `<html lang>`,
 * `<html dir>`, and localStorage so SSR-style consumers, RTL CSS, and
 * returning visits all stay in sync.
 *
 * Adding a locale:
 *   1. Drop `./locales/<code>.json` next to en.json (same shape).
 *   2. Append the code to `LOCALE_CODES` in `./locales.ts`.
 *   3. Add the matching entry to `LOCALE_CONFIG` below (TypeScript will fail
 *      the build if you forget — the Record is keyed by `Locale`).
 *   4. Add a local JSON import in `catalogs` below.
 *   5. The language switcher reads `LOCALE_CONFIG` directly — no UI changes.
 *      The locales-parity test (`./locales/locales.test.ts`) verifies that
 *      `LOCALE_CODES`, `LOCALE_CONFIG`, and the catalog files all agree.
 */
import i18n, { type BackendModule } from "i18next";
import { initReactI18next, useTranslation } from "react-i18next";
import { LOCALE_CODES, type Locale } from "./locales";
import en from "./locales/en.json";

interface LocaleConfig {
  /** Native-language label shown in switchers; never translated. */
  nativeLabel: string;
  /** HTML text direction. Set up now so adding RTL locales is a config change, not a code change. */
  dir: "ltr" | "rtl";
}

// `LOCALE_CODES` (in ./locales) is the canonical list of supported locales.
// `LOCALE_CONFIG` is keyed against it so adding a code without an entry — or
// vice versa — is a TypeScript error.
const LOCALE_CONFIG = {
  en: { nativeLabel: "English", dir: "ltr" },
  ja: { nativeLabel: "日本語", dir: "ltr" },
  ar: { nativeLabel: "العربية", dir: "rtl" },
} as const satisfies Record<Locale, LocaleConfig>;

// Re-export so callers that already import { Locale } from "./i18n" keep working.
export { LOCALE_CODES, type Locale };
export const SUPPORTED_LOCALES = LOCALE_CODES;

const STORAGE_KEY = "vrooli.locale";

const isSupported = (lng: string | null | undefined): lng is Locale =>
  lng !== null && lng !== undefined && SUPPORTED_LOCALES.some((locale) => locale === lng);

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

// The English source is also the lookup vocabulary for tool manifests.
// Fetch only the chosen translation, in parallel with the application.
const catalogs = {
  ja: () => import("./locales/ja.json"),
  ar: () => import("./locales/ar.json"),
} satisfies Record<Exclude<Locale,"en">, () => Promise<unknown>>;

const translations: BackendModule = {
  type: "backend",
  init() {},
  read(language, _namespace, done) {
    if (!isSupported(language) || language === "en") {
      done(null, {});
      return;
    }
    void catalogs[language]().then(
      catalog => done(null, catalog.default),
      (error: unknown) => done(error instanceof Error ? error : new Error("Language unavailable"), false),
    );
  },
};

export const localeReady = i18n.use(translations).use(initReactI18next).init({
  resources: {en: {translation: en}},
  partialBundledLanguages: true,
  lng: detectInitialLocale(),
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

applyDocumentLocale(i18n.language || detectInitialLocale());

export const setLocale = (lng: Locale): Promise<void> =>
  i18n.changeLanguage(lng).then(() => undefined);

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

/**
 * i18n initialization
 *
 * Wires i18next + react-i18next with English and on-demand locale catalogs. Components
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
 *   4. Register the JSON in the deferred catalog map below.
 *   5. The language switcher reads `LOCALE_CONFIG` directly — no UI changes.
 *      The locales-parity test (`./locales/locales.test.ts`) verifies that
 *      `LOCALE_CODES`, `LOCALE_CONFIG`, and the catalog files all agree.
 */
import i18n from "i18next";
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

const deferredCatalogs = {
  ar: () => import("./locales/ar.json"),
  ja: () => import("./locales/ja.json"),
} satisfies Record<Exclude<Locale, "en">, () => Promise<{ default: object }>>;

// Re-export so callers that already import { Locale } from "./i18n" keep working.
export { LOCALE_CODES, type Locale };
export const SUPPORTED_LOCALES = LOCALE_CODES;

const STORAGE_KEY = "vrooli.locale";

const isSupported = (lng: string | null | undefined): lng is Locale =>
  Boolean(lng && SUPPORTED_LOCALES.some((supported) => supported === lng));

const detectInitialLocale = (): Locale => {
  if (typeof window === "undefined") return "en";
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (isSupported(stored)) return stored;
  } catch { /* Browser preferences remain available when storage is blocked. */ }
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
    try { window.localStorage.setItem(STORAGE_KEY, lng); } catch { /* Use the choice for this session. */ }
  }
  applyDocumentLocale(lng);
});

let latestSelection = 0;

export async function setLocale(lng: Locale): Promise<void> {
  const selection = ++latestSelection;
  await initialized;
  if (lng !== "en" && !i18n.hasResourceBundle(lng, "translation")) {
    const catalog = await deferredCatalogs[lng]();
    i18n.addResourceBundle(lng, "translation", catalog.default);
  }
  if (selection === latestSelection) await i18n.changeLanguage(lng);
}

export const localeReady = setLocale(initialLocale).catch(() => {
  // If the preferred catalog is unavailable, English is already bundled.
  applyDocumentLocale(i18n.language);
});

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

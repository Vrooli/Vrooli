// The selector registry only needs the language codes and must not load i18next.
export const LOCALE_CODES = ["en", "ja", "ar"] as const;
export type Locale = (typeof LOCALE_CODES)[number];

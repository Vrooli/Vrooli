/** Browsers and systems also hand out names such as "en-US@posix" or "C", which `Intl` throws on. */
const taken = (tag: string): boolean => {
  try {
    return Intl.getCanonicalLocales(tag).length > 0;
  } catch {
    return false;
  }
};
const languageOf = (tag: string): string => tag.toLowerCase().split(/[^a-z]/)[0] ?? '';

/** The first of the person's own tags for the language they read that can write a date. Else that language itself. */
export const localeFor = (language: string, tags: readonly string[] = navigator.languages): string =>
  tags.find(tag => languageOf(tag) === languageOf(language) && taken(tag)) ?? usableLocale(language);

/** The tag itself, or the language it starts with, or English. */
export function usableLocale(tag: string): string {
  if (taken(tag)) return tag;
  const language = languageOf(tag);
  return language.length > 1 && taken(language) ? language : 'en';
}

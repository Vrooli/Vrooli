/**
 * @libraryId react-component-library:useLocale
 * @displayName useLocale
 * @description A locale primitive exposing formatting, collation, segmentation, calendar behavior, and localized accessibility labels through the localization adapter.
 * @version 1.1.3
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:useLocale
 * @vrooliComponentSourceSlot hooks.use-locale */

import {
  createContext,
  createElement,
  useContext,
  useSyncExternalStore,
  type ReactNode,
} from "react";

export type StringDefaults = Readonly<Record<string, string>>;
export interface DefinedStrings {
  namespace: string;
  defaults: StringDefaults;
}
export interface LibraryStringsProviderProps {
  children: ReactNode;
  strings?: DefinedStrings | readonly DefinedStrings[];
  translate?: (key: string, fallback: string) => string;
}

interface StringsContextValue {
  translate: (key: string, fallback: string) => string;
}

const StringsContext = createContext<StringsContextValue | null>(null);

export function defineStrings(namespace: string, defaults: StringDefaults): DefinedStrings {
  return { namespace, defaults };
}

function flattenStrings(
  strings: DefinedStrings | readonly DefinedStrings[] | undefined,
): StringDefaults {
  const entries = Array.isArray(strings) ? strings : strings ? [strings] : [];
  return Object.fromEntries(entries.flatMap((entry) => Object.entries(entry.defaults)));
}

export function LibraryStringsProvider({
  children,
  strings,
  translate,
}: LibraryStringsProviderProps) {
  // The host translator can be a stable callback into a mutable catalog.
  // Refresh context consumers in place when the document language changes.
  useLocale();
  const defaults = flattenStrings(strings);
  const value: StringsContextValue = {
    translate: (key, fallback) =>
      translate?.(key, defaults[key] ?? fallback) ?? defaults[key] ?? fallback,
  };
  return createElement(StringsContext.Provider, { value }, children);
}

const listeners = new Set<() => void>();
let observer: MutationObserver | undefined;

function subscribeLocale(listener: () => void) {
  listeners.add(listener);
  if (!observer && typeof MutationObserver !== "undefined" && typeof document !== "undefined") {
    observer = new MutationObserver(() => listeners.forEach((notify) => notify()));
    observer.observe(document.documentElement, { attributeFilter: ["lang"] });
  }
  return () => {
    listeners.delete(listener);
    if (!listeners.size) {
      observer?.disconnect();
      observer = undefined;
    }
  };
}

const currentLocale = () =>
  (typeof document !== "undefined" && document.documentElement.lang) || "en";

export function useLocale() {
  return useSyncExternalStore(subscribeLocale, currentLocale, () => "en");
}

export function useStrings(): (key: string, fallback: string) => string;
export function useStrings(key: string, fallback: string): string;
export function useStrings(
  key?: string,
  fallback?: string,
): ((key: string, fallback: string) => string) | string {
  const context = useContext(StringsContext);
  const resolver = (nextKey: string, nextFallback: string) =>
    context?.translate(nextKey, nextFallback) ?? nextFallback;
  return key === undefined ? resolver : resolver(key, fallback ?? "");
}

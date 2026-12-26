import { useCallback, useEffect, useRef, useState } from "react";

import { useFileViewerHost } from "../i18n/context.js";
import { readViewPreference, writeViewPreference } from "../lib/viewPreferences.js";

/**
 * One viewer option backed by the host's preference store.
 *
 * The initial value is read once per provider/key. A change is applied
 * immediately and written through best-effort, so a blocked storage engine
 * degrades to "persists for this page" rather than an error.
 */
export function useViewPreference<T>(
  key: string,
  fallback: T,
  isValid?: (value: unknown) => value is T,
): [T, (value: T) => void] {
  const preferences = useFileViewerHost().viewPreferences;
  const preferencesRef = useRef(preferences);
  preferencesRef.current = preferences;
  const isValidRef = useRef(isValid);
  isValidRef.current = isValid;
  const [value, setValue] = useState<T>(() => readViewPreference(preferences, key, fallback, isValid));
  const keyRef = useRef(key);
  keyRef.current = key;

  useEffect(() => {
    setValue(readViewPreference(preferencesRef.current, key, fallback, isValid));
    // `fallback` and `isValid` are frequently inline values; re-reading on
    // every render would undo a change that has just been made. The provider
    // is also read through a ref: a host that passes an inline adapter object
    // must not reset the option on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const update = useCallback(
    (next: T) => {
      // Never persist a value the reader would reject on the next mount.
      if (isValidRef.current && !isValidRef.current(next)) return;
      setValue(next);
      writeViewPreference(preferencesRef.current, keyRef.current, next);
    },
    [],
  );

  return [value, update];
}

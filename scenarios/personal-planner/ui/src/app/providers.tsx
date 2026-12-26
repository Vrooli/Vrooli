import type { ReactNode } from "react";
import { AppearanceProvider } from "../observatory/state/appearance";
import { preferenceCache } from "../observatory/state/preferenceCache";
import { PreferencesProvider } from "../observatory/state/preferences";

/**
 * Cross-cutting providers that must exist before the workspace answers:
 * preferences (this device's cached copy) and the appearance they drive, so
 * the access screen already wears the right sky.
 */
export function Providers({ children }: { children: ReactNode }) {
  return (
    <PreferencesProvider store={preferenceCache}>
      <AppearanceProvider>{children}</AppearanceProvider>
    </PreferencesProvider>
  );
}

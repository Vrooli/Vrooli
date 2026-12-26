import type { ReactNode } from "react";

import { SettingsProvider } from "../features/settings/SettingsProvider";
import { ThemeProvider } from "../theme/ThemeProvider";

// Theme and preferences share a lifetime with the current browser tab.
export function Providers({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider>
      <SettingsProvider>{children}</SettingsProvider>
    </ThemeProvider>
  );
}

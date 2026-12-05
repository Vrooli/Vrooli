import type { ReactNode } from "react";

import { ThemeProvider } from "../theme/ThemeProvider";

/**
 * Composes the cross-cutting providers a real `<App />` mount needs.
 *
 * The workspace owns its query cache. Theme context can be mounted before
 * the workspace resolves so the access and error screens can also use it.
 */
export function Providers({ children }: { children: ReactNode }) {
  return <ThemeProvider>{children}</ThemeProvider>;
}

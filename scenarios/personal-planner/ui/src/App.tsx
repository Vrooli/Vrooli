import { Providers } from "./app/providers";
import { AppRouter } from "./app/routes";
import { WorkspaceAccess } from "./features/access/WorkspaceAccess";

/**
 * Top-level composition: preferences and appearance first (so the workspace
 * gate already wears the right sky), then the gate, then the routes. The
 * product UI itself lives in `observatory/`.
 */
export default function App() {
  return (
    <Providers>
      <WorkspaceAccess>
        <AppRouter />
      </WorkspaceAccess>
    </Providers>
  );
}

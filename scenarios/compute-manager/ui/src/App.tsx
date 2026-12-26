import { AppRouter } from "./app/routes";
import type { Start } from "./app/start";
import { ThemeProvider } from "./theme/ThemeProvider";

/** The whole app, over the real services or an invented world. */
export default function App({ start }: { start: Start }) {
  return (
    <ThemeProvider>
      <AppRouter start={start} />
    </ThemeProvider>
  );
}

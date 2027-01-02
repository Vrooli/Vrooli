import { ThemeProvider, useTheme } from "./ThemeProvider";

function ThemeStatus() {
  const { mode, resolvedTheme } = useTheme();
  return (
    <p data-testid="theme-provider-story">
      Preference: {mode}; active token mode: {resolvedTheme}
    </p>
  );
}

export function Default() {
  return (
    <ThemeProvider>
      <ThemeStatus />
    </ThemeProvider>
  );
}

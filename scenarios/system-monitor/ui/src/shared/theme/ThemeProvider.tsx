import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import type { ReactNode } from 'react';

export type Theme = 'light' | 'dark';

interface ThemeContextValue {
  theme: Theme;
  toggleTheme: () => void;
  motionEnabled: boolean;
  toggleMotion: () => void;
  setTheme: (theme: Theme) => void;
}

const MOTION_KEY = 'system-monitor-gauge-motion';

function initialMotion() {
  if (new URLSearchParams(window.location.search).get('motion') === 'off') return false;
  try {
    return localStorage.getItem(MOTION_KEY) !== 'off';
  } catch {
    return true;
  }
}

const STORAGE_KEY = 'system-monitor-theme';

const ThemeContext = createContext<ThemeContextValue | null>(null);

function getInitialTheme(): Theme {
  // A preview URL never changes the saved choice.
  try {
    const requested = new URLSearchParams(window.location.search).get('theme');
    if (requested === 'light' || requested === 'dark') return requested;
  } catch {
    // URL APIs unavailable in a non-browser test environment.
  }
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (stored === 'light' || stored === 'dark') return stored;
  } catch {
    // localStorage unavailable
  }
  return 'dark';
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(getInitialTheme);

  const [motionEnabled, setMotionEnabled] = useState(initialMotion);
  const toggleMotion = () => {
    setMotionEnabled(!motionEnabled);
    try {
      localStorage.setItem(MOTION_KEY, motionEnabled ? 'off' : 'on');
    } catch {
      // The in-memory preference still applies across route changes.
    }
  };

  const applyTheme = useCallback((t: Theme) => {
    const root = document.documentElement;
    root.dataset.theme = t;
    root.dataset.resolvedTheme = t;
    root.style.colorScheme = t;
    const background = getComputedStyle(root).getPropertyValue('--color-background').trim();
    if (background) document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')?.setAttribute('content', background);
  }, []);

  const setTheme = useCallback((t: Theme) => {
    setThemeState(t);
    try {
      localStorage.setItem(STORAGE_KEY, t);
    } catch {
      // Keep the choice in memory when storage is unavailable.
    }
  }, []);

  const toggleTheme = useCallback(() => {
    setTheme(theme === 'dark' ? 'light' : 'dark');
  }, [setTheme, theme]);

  useEffect(() => {
    applyTheme(theme);
  }, [applyTheme, theme]);

  return (
    <ThemeContext.Provider value={{ theme, toggleTheme, setTheme, motionEnabled, toggleMotion }}>
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error('useTheme must be used within ThemeProvider');
  return ctx;
}

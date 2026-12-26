import { useCallback, useEffect, useState } from "react";

// Whether passers-by are on, which ones you have met, and whether the device
// asks for less movement. Kept in one place so the sky and Settings agree.

const ENABLED_KEY = "secrets-manager.passers.enabled";
const SEEN_KEY = "secrets-manager.passers.seen";

export type PassersState = {
  enabled: boolean;
  setEnabled: (value: boolean) => void;
  seen: string[];
  markSeen: (id: string) => void;
  reducedMotion: boolean;
};

function readEnabled(): boolean {
  try { return localStorage.getItem(ENABLED_KEY) !== "off"; } catch { return true; }
}

function readSeen(): string[] {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(SEEN_KEY) || "[]");
    return Array.isArray(raw) ? raw.filter((value): value is string => typeof value === "string") : [];
  } catch {
    return [];
  }
}

export function usePassers(): PassersState {
  const [enabled, setEnabledState] = useState<boolean>(readEnabled);
  const [seen, setSeen] = useState<string[]>(readSeen);
  const [reducedMotion, setReducedMotion] = useState(false);

  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const query = window.matchMedia("(prefers-reduced-motion: reduce)");
    setReducedMotion(query.matches);
    const onChange = () => setReducedMotion(query.matches);
    query.addEventListener?.("change", onChange);
    return () => query.removeEventListener?.("change", onChange);
  }, []);

  const setEnabled = useCallback((value: boolean) => {
    setEnabledState(value);
    try { localStorage.setItem(ENABLED_KEY, value ? "on" : "off"); } catch { /* the choice is not fatal */ }
  }, []);

  const markSeen = useCallback((id: string) => {
    setSeen((current) => {
      if (current.includes(id)) return current;
      const next = [...current, id];
      try { localStorage.setItem(SEEN_KEY, JSON.stringify(next)); } catch { /* the list is not fatal */ }
      return next;
    });
  }, []);

  return { enabled, setEnabled, seen, markSeen, reducedMotion };
}

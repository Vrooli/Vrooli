import { createContext, useRef, useState } from "react";

export const ReleaseWorkspace = createContext(null);

export function useChange() {
  const locked = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function run(fn) {
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(e.rawMessage || e.message || "Couldn’t reach Channel Manager.");
    } finally {
      locked.current = false;
      setBusy(false);
    }
  }
  return { busy, error, run, setError };
}

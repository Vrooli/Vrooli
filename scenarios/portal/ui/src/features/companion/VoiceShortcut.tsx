import { createContext, useEffect, useState, type ReactNode } from "react";
import { useNavigate } from "react-router-dom";

// The shell survives navigation from settings. Only a fresh native gesture
// can start audio, even if the composer remounts or React replays effects.
export const VoiceShortcut = createContext<null | { claim: () => boolean }>(null);

export function VoiceShortcutProvider({ children }: { children: ReactNode }) {
  const navigate = useNavigate();
  const [request, setRequest] = useState<React.ContextType<typeof VoiceShortcut>>(null);
  useEffect(() => window.desktopPresentation?.onShortcut?.(() => {
    const expires = performance.now() + 3000;
    let consumed = false;
    setRequest({ claim() {
      if (consumed || performance.now() >= expires || document.hidden) return false;
      consumed = true;
      return true;
    } });
    navigate("/");
  }), [navigate]);
  return <VoiceShortcut.Provider value={request}>{children}</VoiceShortcut.Provider>;
}

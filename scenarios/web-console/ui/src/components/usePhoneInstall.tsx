import { useState } from "react";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { HomeScreenGuide, phonePlatform } from "@vrooli/react-component-library/HomeScreenGuide/1";
import { distributionPolicy } from "../lib/distribution";
import type { MaybeBanner } from "./banners/types";

const dismissedKey = "web-console.hide-install-guide";
export function eligibleForInstall() {
  if (!distributionPolicy.installPrompt || window.top !== window || location.protocol !== "https:") return false;
  if (!phonePlatform(navigator.userAgent, navigator.maxTouchPoints)) return false;
  if ((navigator as Navigator & { standalone?: boolean }).standalone ||
      window.matchMedia?.("(display-mode: standalone), (display-mode: fullscreen)").matches) return false;
  try { return localStorage.getItem(dismissedKey) !== "yes"; } catch { return false; }
}

export function usePhoneInstall() {
  const [visible, setVisible] = useState(eligibleForInstall);
  const [open, setOpen] = useState(false);
  const banner: MaybeBanner = visible && {
    id: "phone-install", testId: "phone-install", tone: "info", priority: 1,
    title: "Add Web Console to your Home Screen",
    actions: [{ id: "guide", label: "Show me", onSelect: () => setOpen(true) }],
    dismissLabel: "Don’t show installation tips again",
    onDismiss: () => {
      setVisible(false);
      try { localStorage.setItem(dismissedKey, "yes"); } catch { /* Private browsing. */ }
    },
  };
  return { banner, guide: open && <BottomSheet avoidKeyboard open title="Add to Home Screen" closeLabel="Close"
    onClose={() => setOpen(false)} testId="phone-guide"><HomeScreenGuide appName="Web Console" /></BottomSheet> };
}

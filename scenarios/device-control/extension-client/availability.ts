// Only session observations prove a load. The app URL and the release
// catalog tell us nothing about a particular Chrome profile or agent grant.
export type ExtensionContext = {
  targetId?: string;
  paneHandle?: string;
  openPopup?: (id: string) => Promise<PopupSession>;
  provider?: string;
  managed_extensions?: Record<string, string>;
};

export function sessionAvailability(context: ExtensionContext, entry: { id: string }) {
  const inventory = context.managed_extensions;
  const version = inventory?.[entry.id];
  if (typeof version === "string" && version) return { label: "extensionLoaded", version } as const;
  if (context.provider === "chrome") return { label: "extensionChrome" } as const;
  return { label: inventory ? "extensionAbsent" : "extensionUnknown" } as const;
}

export interface BrowserExtensionOption {
  id: string;
  name: string;
  description?: string;
  version?: string;
  scenario?: string;
  permissions: string[];
  host_permissions: string[];
  popup?: boolean;
  icon?: string;
  interface_url?: string;
  interface_label?: string;
  connected?: boolean;
}

const key = "vrooli.browser.pinned-extensions";

export function readPins(): string[] {
  try {
    const ids = JSON.parse(localStorage.getItem(key) ?? "[]");
    return Array.isArray(ids) ? ids.filter(id => typeof id === "string") : [];
  } catch {
    return [];
  }
}

export function togglePin(ids: string[], id: string) {
  const next = ids.includes(id) ? ids.filter(item => item !== id) : [...ids, id];
  try {
    localStorage.setItem(key, JSON.stringify(next));
  } catch {
    // Keep pins for this view when browser storage is unavailable.
  }
  return next;
}

export type PopupCommand =
  | { action: "open_popup" | "popup_frame" | "popup_close" }
  | { action: "popup_click"; args: { x: number; y: number } }
  | { action: "popup_key"; args: { key: string } }
  | { action: "popup_text"; args: { text: string } };

export type PopupResult = { opened?: boolean; closed?: boolean; image_base64?: string; width?: number; height?: number };
export type PopupSession = (command: PopupCommand) => Promise<PopupResult>;

export async function openSession(send: PopupSession) {
  if ((await send({ action: "open_popup" })).opened !== true) throw new Error("Popup rejected");
  return send;
}

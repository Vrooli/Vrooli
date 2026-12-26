import { useSyncExternalStore } from "react";

const revisions = { intake: 0, stock: 0, activity: 0 };
const listeners = new Set<() => void>();
function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}
export function useCaptureRevision(kind: keyof typeof revisions) {
  return useSyncExternalStore(subscribe, () => revisions[kind]);
}

export function publishCapture(kind: keyof typeof revisions) {
  revisions[kind]++;
  listeners.forEach(listener => listener());
}

export function parseCapture(value: string) {
  const text = value.trim();
  if (/\b(ran(?! out of)|run|running|jogged|row(?:ed|ing)?|sprint(?:ed)?|walk(?:ed|ing)?|cycl(?:e|ed|ing)|biked?|swam|swim(?:ming)?|hiked?|lifted|strength|yoga|workout|exercise|burn(?:ed|t)?|miles?|km)\b/i.test(text)) return parseMovement(text);
  const stock = /^(out of|ran out of|have|got|bought)\s+(.+)$/i.exec(text);
  if (stock?.[2]) return { kind: "stock", out: /out of/i.test(text), item: stock[2].trim() } as const;
  const calories = /^(?:([^\d]+?)\s*,?\s*)?(\d+(?:\.\d+)?)\s*(?:k?cal(?:ories|s)?)?$/i.exec(text);
  if (calories?.[2] && Number(calories[2]) > 0 && (!calories[1] || /[a-z]$/i.test(text))) {
    return { kind: "intake", amount: calories[2], label: calories[1]?.replace(/,$/, "").trim() } as const;
  }
  return { kind: "search" } as const;
}


// Distance and duration describe the activity. Only explicit energy values
// (or a bare number in the dedicated movement sheet) are calories.
export function parseMovement(value: string) {
  const text = value.trim();
  const energy = [...text.matchAll(/(?:^|[\s,])([+-]?\d+(?:\.\d+)?)\s*(?:k?cal(?:ories|s)?)\b/gi)];
  const energyKcal = energy[0]?.[1] ?? (/^[+-]?\d+(?:\.\d+)?$/.test(text) ? text : undefined);
  const description = energy[0] ? text.replace(energy[0][0], " ").trim() : text;
  const valid = text.length > 0 && text.length <= 500 && energy.length <= 1 &&
    (energyKcal === undefined || /^\d{1,6}(?:\.\d{1,3})?$/.test(energyKcal));
  return { kind: "activity", description, energyKcal, valid } as const;
}

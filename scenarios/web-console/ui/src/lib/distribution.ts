// Packaging controls availability. Server authorization still applies to every operation.
declare global { interface Window { __VROOLI_DISTRIBUTION__?: string } }
const managers = {
  "apple-store": { name: "Apple", url: "https://apps.apple.com/account/subscriptions" },
  "google-play": { name: "Google Play", url: "https://play.google.com/store/account/subscriptions" },
  "microsoft-store": { name: "Microsoft", url: "https://account.microsoft.com/services" },
} as const;

export function policyFor(channel = "web") {
  const direct = channel === "web" || channel === "direct" || channel === "sideload";
  const store = Object.prototype.hasOwnProperty.call(managers, channel) ? managers[channel as keyof typeof managers] : undefined;
  return { channel, store, phoneAccess: direct, installPrompt: channel === "web",
    billing: direct ? "web" : store ? "store" : "disabled" } as const;
}
const packaged = typeof document === "undefined" ? undefined
  : document.querySelector<HTMLMetaElement>('meta[name="vrooli-distribution"]')?.content;
export const distributionPolicy = policyFor(
  (typeof window !== "undefined" ? window.__VROOLI_DISTRIBUTION__ : undefined)
    ?? (packaged === "vrooli-packaging-channel" ? undefined : packaged)
    ?? import.meta.env.VITE_DISTRIBUTION,
);

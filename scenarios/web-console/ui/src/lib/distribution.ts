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
// A generic web build has no channel declaration. A native shell must
// identify itself, and independent packaging inputs must agree.
export function resolveDistribution({ renderer, meta, build, desktop }: {
  renderer?: string; meta?: string; build?: string; desktop: boolean;
}) {
  const declarations = new Set([renderer, meta === "vrooli-packaging-channel" ? undefined : meta, build]
    .filter((value): value is string => value !== undefined));
  if (declarations.size > 1) return policyFor("conflict");
  const [channel] = declarations;
  if (desktop && (!channel || channel === "web")) return policyFor("unknown");
  return policyFor(channel);
}

export const distributionPolicy = resolveDistribution({
  renderer: typeof window === "undefined" ? undefined : window.__VROOLI_DISTRIBUTION__,
  meta: typeof document === "undefined" ? undefined
    : document.querySelector<HTMLMetaElement>('meta[name="vrooli-distribution"]')?.content,
  build: import.meta.env.VITE_DISTRIBUTION,
  desktop: typeof window !== "undefined" && Boolean(window.desktop),
});

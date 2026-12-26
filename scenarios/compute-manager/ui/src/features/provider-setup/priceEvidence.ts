import type { PriceFact, Provider } from "@vrooli/proto-types/compute-manager/v1/setup/setup_pb";

export const milliseconds = (value: PriceFact["expiresAt"]) =>
  value ? Number(value.seconds) * 1000 + value.nanos / 1_000_000 : Number.NaN;

export function isFreshPrice(price: PriceFact, provider: Provider, now: number) {
  const observed = milliseconds(price.observedAt);
  return (
    price.provider === provider.id &&
    !!price.region.trim() &&
    provider.offers.some(
      (offer) =>
        !!offer.id &&
        offer.id === price.offerId &&
        offer.id === price.size &&
        (!offer.regions.length || offer.regions.includes(price.region)),
    ) &&
    ["USD", "EUR"].includes(price.currency) &&
    price.taxBasis === "pre-tax" &&
    price.serverMinorPerMonth >= 0n &&
    price.ipv4MinorPerMonth >= 0n &&
    URL.canParse(price.sourceUrl) &&
    new URL(price.sourceUrl).protocol === "https:" &&
    !!price.sourceVersion.trim() &&
    observed > 0 &&
    observed <= now &&
    milliseconds(price.expiresAt) > now
  );
}

// Same upper bound as delivery-ramp-go ListingPrice.ValidDraft.
export const maxCents = 100_000_000;
export function monthlyAmount(cents: number) {
  return (
    "$" +
    (cents / 100).toLocaleString("en-US", {
      minimumFractionDigits: cents % 100 ? 2 : 0,
      maximumFractionDigits: 2,
    })
  );
}
export function priceCents(input: string) {
  const parts = /^(\d{1,7})(?:[.,](\d{1,2}))?$/.exec(input.trim());
  if (!parts) return null;
  const cents =
    Number(parts[1]) * 100 + Number((parts[2] ?? "").padEnd(2, "0"));
  return cents <= maxCents ? cents : null;
}

// Illustrative checkout routes for the draft comparison. A desktop row
// assumes the seller's web checkout. It does not describe store terms.
const examples: Readonly<Record<string, "web" | "store">> = {
  website: "web",
  ios: "store",
  play: "store",
  win: "web",
  mac: "web",
  linux: "web",
};
export function estimatedProceeds(
  shop: string,
  cents: number,
  includeTaxService: boolean,
) {
  const route = examples[shop];
  if (route !== "web" && route !== "store") return null;
  const basisPoints =
    route === "store" ? 1500 : 290 + (includeTaxService ? 420 : 0);
  const fixed = route === "web" ? 30 : 0;
  return Math.max(
    0,
    Math.round((cents * (10000 - basisPoints)) / 10000) - fixed,
  );
}

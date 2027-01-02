export function formatEstimate(cost?: number | null) {
  if (cost == null || !Number.isFinite(cost) || cost < 0) return 'Unknown'
  if (cost > 0 && cost < 0.0001) return '< $0.0001 USD'
  return cost.toLocaleString('en-US', { style:'currency', currency:'USD', maximumFractionDigits:4 }) + ' USD'
}

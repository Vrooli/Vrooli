/** Keep minor units exact even when a balance exceeds Number.MAX_SAFE_INTEGER. */
export function formatMoney(value: bigint, currency: string, locale?: string): string {
  const code = currency.toUpperCase() || "USD";
  const native = code === "OUSD";
  const digits = native ? 6 : 2;
  const scale = 10n ** BigInt(digits);
  const magnitude = value < 0n ? -value : value;
  const whole = value / scale;
  const fraction = new Intl.NumberFormat(locale, { minimumIntegerDigits: digits, useGrouping: false })
    .format(magnitude % scale);
  // OUSD is not an ISO currency code. Render its symbol explicitly.
  const formatter = new Intl.NumberFormat(locale, {
    style: native ? "decimal" : "currency",
    currency: native ? undefined : code,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
  const amount = formatter.formatToParts(value < 0n && whole === 0n ? -0 : whole)
    .map((part) => part.type === "fraction" ? fraction : part.value).join("");
  return native ? `${amount} OUSD` : amount;
}

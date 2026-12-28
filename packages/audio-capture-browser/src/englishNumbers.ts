export const units = "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen".split(" ");

/** Only unambiguous small whole-dollar amounts, with an explicit unit. */
export function smallDollarAmount(value: string): number | null {
  const digits = /^\$(0|[1-9]|1\d)$/.exec(value);
  if (digits) return Number(digits[1]);
  const match = /^([a-z]+) (dollars?)$/i.exec(value);
  if (!match) return null;
  const amount = units.indexOf(match[1].toLowerCase());
  if (amount < 0 || (amount === 1) !== (match[2].toLowerCase() === "dollar")) return null;
  return amount;
}

export const tens = "zero ten twenty thirty forty fifty sixty seventy eighty ninety".split(" ");

/** Quantities below one hundred, whether spoken or transcribed as digits. */
export function wholeQuantity(text: string): number | null {
  if (/^(?:0|[1-9]\d?)$/.test(text)) return Number(text);
  const single = units.indexOf(text.toLowerCase());
  if (single >= 0) return single;
  const [decade, tail, extra] = text.toLowerCase().split(/[ -]/);
  const base = tens.indexOf(decade);
  if (base < 2 || extra !== undefined) return null;
  if (tail === undefined) return base * 10;
  const ones = units.indexOf(tail);
  return ones >= 1 && ones <= 9 ? base * 10 + ones : null;
}

import type { ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";

export const otherAisle = "other";
const aisles = new Map([
  ["produce", strings.manualGroceries.aisles.produce],
  ["bakery", strings.manualGroceries.aisles.bakery],
  ["meat-seafood", strings.manualGroceries.aisles["meat-seafood"]],
  ["dairy-eggs", strings.manualGroceries.aisles["dairy-eggs"]],
  ["pantry", strings.manualGroceries.aisles.pantry],
  ["frozen", strings.manualGroceries.aisles.frozen],
  ["household", strings.manualGroceries.aisles.household],
  [otherAisle, strings.manualGroceries.aisles.other],
]);
export function aisleLabel(aisle: string) {
  return aisles.get(aisle) ?? strings.manualGroceries.aisles.other;
}

export function pickupGroup(line: ShoppingLine) {
  if (/^0(?:\.0+)?(?:\s|$)/.test(line.missing)) return "onHand";
  return !line.missing || line.missing === "unknown" ? "checkPantry" : "toBuy";
}

export function isOnHand(line: ShoppingLine) {
  return pickupGroup(line) === "onHand";
}

export function stillToPickUp(line: ShoppingLine) {
  return !isOnHand(line) && (!line.checked || Boolean(line.pickup &&
    !/^0(?:\.0+)?(?:\s|$)/.test(line.remainingToPickUp ?? "")));
}

export function purchaseQuantityImpact(line: ShoppingLine, amount: string, unit: string) {
  if (line.manual) return;
  const planUnit = /^\d+(?:\.\d+)?\s+(.+)$/.exec(line.need)?.[1];
  if (!/^\d+(?:\.\d+)?$/.test(amount.trim()) || !unit.trim()) return;
  if (planUnit && planUnit !== unit.trim()) return { differentUnit: true } as const;
  const entries = [amount.trim(), line.stock, line.missing].map((value, index) => {
    const fields = /^(\d+)(?:\.(\d+))?(?:\s+(.+))?$/.exec(value);
    if (!fields || (index > 0 && fields[3] !== unit.trim())) return undefined;
    return { whole: fields[1] ?? "0", fraction: fields[2] ?? "" };
  });
  const precision = entries.reduce((max, quantity) => Math.max(max, quantity?.fraction.length ?? 0), 0);
  const [actual, stock, missing] = entries.map((quantity) => quantity &&
    BigInt(`${quantity.whole}${quantity.fraction.padEnd(precision, "0")}`));
  if (actual === undefined || actual === 0n) return;
  function format(value: bigint) {
    const digits = value.toString().padStart(precision + 1, "0");
    if (precision === 0) return `${digits} ${unit.trim()}`;
    const fraction = digits.slice(-precision).replace(/0+$/, "");
    return `${digits.slice(0, -precision)}${fraction ? `.${fraction}` : ""} ${unit.trim()}`;
  }
  return {
    differentUnit: false,
    before: stock === undefined ? undefined : format(stock),
    acquired: format(actual),
    after: stock === undefined ? undefined : format(stock + actual),
    remaining: missing === undefined ? undefined : format(missing > actual ? missing - actual : 0n),
  } as const;
}

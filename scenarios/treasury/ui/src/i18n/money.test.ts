import { expect, it } from "vitest";
import { formatMoney } from "./money";

it.each([
  [1n, "OUSD", "0.000001 OUSD"],
  [-1n, "OUSD", "-0.000001 OUSD"],
  [9007199254740993n, "OUSD", "9,007,199,254.740993 OUSD"],
  [9007199254740993n, "USD", "$90,071,992,547,409.93"],
  [-1n, "", "-$0.01"],
] as const)("formats %s minor units of %s", (value, currency, expected) => {
  expect(formatMoney(value, currency, "en-US")).toBe(expected);
});

it("localizes OUSD decimal separators", () => {
  expect(formatMoney(1234567n, "OUSD", "de")).toBe("1,234567 OUSD");
});

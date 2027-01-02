import { describe, expect, it } from "vitest";
import { formatShoppingQuantity } from "./shoppingLine";

describe("shopping quantities", () => {
  it.each([
    ["1 bottle", "1 bottle"],
    ["1.00 bottle", "1.00 bottle"],
    ["2 bottle", "2 bottles"],
    ["0 item", "0 items"],
    ["1.5 box", "1.5 boxes"],
    ["2 loaf", "2 loaves"],
  ])("displays the English count in %s", (value, display) => {
    expect(formatShoppingQuantity(value, "en")).toBe(display);
  });

  it.each(["2 bottles", "2 g", "2 mL", "2 oz", "2 custom units", "2 個", "2 batch", "unknown"])(
    "leaves %s unchanged", (value) => expect(formatShoppingQuantity(value, "en")).toBe(value),
  );

  it("keeps entered units intact outside the English UI", () => {
    expect(formatShoppingQuantity("2 bottle", "ja")).toBe("2 bottle");
    expect(formatShoppingQuantity("2 bottle", "ar")).toBe("2 bottle");
  });
});

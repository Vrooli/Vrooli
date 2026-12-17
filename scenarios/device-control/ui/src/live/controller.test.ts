import { describe, expect, it } from "vitest";
import { axisValues, formatController, bindings, directions, limitButtons } from "./controller";

describe("controller profile mapping", () => {
  it("describes recorded holds using profile button IDs and signed axis values", () => {
    expect(
      formatController({ buttons: ["DPAD_LEFT", "A"], axes: [{ name: "x", value: -0.4 }], duration_ms: 250 }),
    ).toBe("← + A · x -0.4 · 250 ms");
  });
  it("uses native names and aliases before the directional remote defaults", () => {
    const buttons = [
      { name: "confirm", aliases: ["BUTTON_A"] },
      { name: "DPAD_CENTER" },
      { name: "cancel", aliases: ["BACK"] },
      { name: "UP" },
    ];
    const result = bindings(
      buttons,
      buttons.map((item) => item.name),
    );
    expect(result[0]).toBe("confirm");
    expect(result[1]).toBe("cancel");
    expect(result[12]).toBe("UP");
    expect(result[15]).toBeUndefined();
  });

  it("maps a stick to standard directional buttons on digital controllers", () => {
    expect(directions([-0.7, 0.8])).toEqual([14, 13]);
    expect(directions([0.2, 0.1])).toEqual([]);
    expect(directions([1, -1])).toEqual([15, 12]);
  });

  it("deduplicates input and enforces the current profile limit", () => {
    const buttons = ["LEFT", "LEFT", "UP", "A"];
    expect(limitButtons({ simultaneous_buttons: false }, buttons)).toEqual(["LEFT"]);
    expect(limitButtons({ simultaneous_buttons: true, max_simultaneous_buttons: 2 }, buttons)).toEqual([
      "LEFT",
      "UP",
    ]);
    expect(limitButtons({ simultaneous_buttons: true, max_simultaneous_buttons: 0 }, buttons)).toEqual([
      "LEFT",
      "UP",
      "A",
    ]);
  });

  it("keeps normalized analog input inside the range the device published", () => {
    const axes = [
      { name: "x", minimum: -1, maximum: 1 },
      { name: "y", minimum: -0.5, maximum: 0.5 },
    ];
    expect(axisValues({ simultaneous_buttons: true, axes }, [2, -0.8])).toEqual([
      { name: "x", value: 1 },
      { name: "y", value: -0.4 },
    ]);
    expect(axisValues({ simultaneous_buttons: true, axes }, [0, NaN])).toEqual([]);
    expect(axisValues({ simultaneous_buttons: true }, [1, 1])).toEqual([]);
  });
});
